// Package plugin implements external protocol adapters that speak a small
// JSON/HTTP contract. Third-party protocols can be added without recompiling
// KNOTIA by listing them in a plugin configuration file (KNOTIA_ADAPTER_PLUGINS).
package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
)

const (
	defaultTimeout     = 15 * time.Second
	maxResponseSize    = 2 << 20
	capabilityTTL      = 5 * time.Minute
	defaultMaxRPM      = 120
	maxAllowedRPM      = 6000
	failureThreshold   = 5
	suspendDuration    = 30 * time.Second
	maxPluginRedirects = 3
)

var protocolPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,31}$`)

// Config is one external adapter plugin entry.
type Config struct {
	Protocol       string `json:"protocol"`
	DisplayName    string `json:"display_name,omitempty"`
	BaseURL        string `json:"base_url"`
	Token          string `json:"token,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
	// AllowPrivateNetwork permits loopback/private/link-local destinations
	// (needed only for local development plugins). Disabled by default.
	AllowPrivateNetwork bool `json:"allow_private_network,omitempty"`
	// AllowedCapabilities optionally restricts which capabilities the plugin
	// may expose. Empty means all capabilities declared by the plugin.
	AllowedCapabilities []string `json:"allowed_capabilities,omitempty"`
	// MaxRequestsPerMinute caps outbound requests to the plugin (default 120,
	// max 6000). 0 uses the default.
	MaxRequestsPerMinute int `json:"max_requests_per_minute,omitempty"`
}

// ErrorRecord is one entry in a plugin's recent error history.
type ErrorRecord struct {
	At      time.Time `json:"at"`
	Op      string    `json:"op,omitempty"`
	Message string    `json:"message"`
}

// Status is a snapshot of a plugin adapter's sandbox/health state.
type Status struct {
	Protocol             string        `json:"protocol"`
	State                string        `json:"state"` // healthy | degraded | suspended
	Requests             int64         `json:"requests"`
	Failures             int64         `json:"failures"`
	ConsecutiveFailures  int           `json:"consecutive_failures"`
	LastError            string        `json:"last_error,omitempty"`
	LastLatencyMS        int64         `json:"last_latency_ms"`
	LastSuccessAt        *time.Time    `json:"last_success_at,omitempty"`
	LastFailureAt        *time.Time    `json:"last_failure_at,omitempty"`
	SuspendedUntil       *time.Time    `json:"suspended_until,omitempty"`
	RecentErrors         []ErrorRecord `json:"recent_errors,omitempty"`
	AllowedCapabilities  []string      `json:"allowed_capabilities,omitempty"`
	AllowPrivateNetwork  bool          `json:"allow_private_network,omitempty"`
	MaxRequestsPerMinute int           `json:"max_requests_per_minute"`
}

// TestOutcome is the flattened per-plugin result returned by Manager.TestAll.
type TestOutcome struct {
	Protocol     string   `json:"protocol"`
	DisplayName  string   `json:"display_name,omitempty"`
	OK           bool     `json:"ok"`
	LatencyMS    int64    `json:"latency_ms"`
	Capabilities []string `json:"capabilities,omitempty"`
	Error        string   `json:"error,omitempty"`
	Status       Status   `json:"status"`
}

// TestResult is the outcome of an operator-triggered connectivity check
// against a plugin's /capabilities endpoint.
type TestResult struct {
	OK           bool       `json:"ok"`
	LatencyMS    int64      `json:"latency_ms"`
	DisplayName  string     `json:"display_name,omitempty"`
	Capabilities []string   `json:"capabilities,omitempty"`
	CheckedAt    time.Time  `json:"checked_at"`
	Error        string     `json:"error,omitempty"`
	Status       Status     `json:"status"`
}

// ConfigFile is the JSON shape of KNOTIA_ADAPTER_PLUGINS.
type ConfigFile struct {
	Plugins []Config `json:"plugins"`
}

// Adapter proxies adapter operations to an external HTTP plugin.
type Adapter struct {
	cfg          Config
	protocol     model.Protocol
	displayName  string
	baseURL      string
	baseHost     string
	token        string
	client       *http.Client
	allowPrivate bool
	allowedCaps  map[adapter.Capability]bool
	allowedList  []string
	maxRPM       int
	now          func() time.Time

	mu     sync.Mutex
	caps   *adapter.CapabilitySet
	capsAt time.Time

	rateMu     sync.Mutex
	rateTokens float64
	rateLast   time.Time

	stateMu             sync.Mutex
	requests            int64
	failures            int64
	consecutiveFailures int
	lastError           string
	lastLatencyMS       int64
	lastSuccessAt       *time.Time
	lastFailureAt       *time.Time
	suspendedUntil      *time.Time
	recentErrors        []ErrorRecord
}

// New validates cfg and creates a plugin adapter.
func New(cfg Config) (*Adapter, error) {
	proto := strings.ToLower(strings.TrimSpace(cfg.Protocol))
	if !protocolPattern.MatchString(proto) {
		return nil, fmt.Errorf("plugin: invalid protocol %q (lowercase letters, digits, _ and - only)", cfg.Protocol)
	}
	if proto == string(model.ProtocolKnotia) {
		return nil, fmt.Errorf("plugin: protocol %q is reserved for native KNOTIA", proto)
	}
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		return nil, fmt.Errorf("plugin %s: base_url is required", proto)
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("plugin %s: base_url must be an http(s) URL", proto)
	}
	timeout := defaultTimeout
	if cfg.TimeoutSeconds > 0 {
		if cfg.TimeoutSeconds > 120 {
			return nil, fmt.Errorf("plugin %s: timeout_seconds must be at most 120", proto)
		}
		timeout = time.Duration(cfg.TimeoutSeconds) * time.Second
	}
	display := strings.TrimSpace(cfg.DisplayName)
	if display == "" {
		display = proto
	}
	allowed := make(map[adapter.Capability]bool)
	allowedList := make([]string, 0, len(cfg.AllowedCapabilities))
	seenCaps := make(map[string]bool)
	for _, raw := range cfg.AllowedCapabilities {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" || seenCaps[name] {
			continue
		}
		found := false
		for _, c := range adapter.AllCapabilities {
			if string(c) == name {
				found = true
				allowed[c] = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("plugin %s: unknown capability %q in allowed_capabilities", proto, raw)
		}
		seenCaps[name] = true
		allowedList = append(allowedList, name)
	}
	maxRPM := cfg.MaxRequestsPerMinute
	if maxRPM < 0 || maxRPM > maxAllowedRPM {
		return nil, fmt.Errorf("plugin %s: max_requests_per_minute must be between 1 and %d", proto, maxAllowedRPM)
	}
	if maxRPM == 0 {
		maxRPM = defaultMaxRPM
	}
	allowPrivate := cfg.AllowPrivateNetwork
	host := strings.ToLower(u.Hostname())
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           pluginDialContext(allowPrivate),
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: timeout,
		IdleConnTimeout:       30 * time.Second,
	}
	client := &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(next *http.Request, via []*http.Request) error {
			if len(via) >= maxPluginRedirects {
				return errors.New("plugin redirect limit exceeded")
			}
			if next.URL.Scheme != "http" && next.URL.Scheme != "https" {
				return errors.New("plugin redirect to unsupported scheme")
			}
			if next.URL.User != nil {
				return errors.New("plugin redirect with credentials is not allowed")
			}
			if !strings.EqualFold(next.URL.Hostname(), host) {
				return errors.New("plugin redirect to a different host is not allowed")
			}
			return nil
		},
	}
	cfg.AllowedCapabilities = allowedList
	return &Adapter{
		cfg:          cfg,
		protocol:     model.Protocol(proto),
		displayName:  display,
		baseURL:      base,
		baseHost:     host,
		token:        strings.TrimSpace(cfg.Token),
		client:       client,
		allowPrivate: allowPrivate,
		allowedCaps:  allowed,
		allowedList:  allowedList,
		maxRPM:       maxRPM,
		now:          time.Now,
	}, nil
}

// Build validates plugin configs and creates one adapter per plugin,
// rejecting duplicate protocol names.
func Build(configs []Config) ([]adapter.Adapter, error) {
	out := make([]adapter.Adapter, 0, len(configs))
	seen := make(map[string]bool, len(configs))
	for _, cfg := range configs {
		a, err := New(cfg)
		if err != nil {
			return nil, err
		}
		key := string(a.protocol)
		if seen[key] {
			return nil, fmt.Errorf("plugin: duplicate protocol %q", key)
		}
		seen[key] = true
		out = append(out, a)
	}
	return out, nil
}

// LoadFile reads a plugin configuration file and returns one adapter per
// configured plugin.
func LoadFile(path string) ([]adapter.Adapter, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("plugin: read config %s: %w", path, err)
	}
	var file ConfigFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("plugin: decode config %s: %w", path, err)
	}
	return Build(file.Plugins)
}

func (a *Adapter) Protocol() model.Protocol { return a.protocol }

func (a *Adapter) newRequest(ctx context.Context, method, op string, body []byte) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, a.baseURL+"/"+op, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "KNOTIA/plugin")
	if a.token != "" {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	return req, nil
}

func (a *Adapter) readResponse(resp *http.Response) ([]byte, error) {
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxResponseSize {
		return nil, errors.New("plugin response exceeds 2 MiB limit")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(data))
		if len(msg) > 300 {
			msg = msg[:300] + "…"
		}
		return nil, fmt.Errorf("plugin %s returned HTTP %d: %s", a.protocol, resp.StatusCode, msg)
	}
	return data, nil
}

func pluginAllowPrivateNetwork(configured bool) bool {
	if configured {
		return true
	}
	v := strings.ToLower(strings.TrimSpace(os.Getenv("KNOTIA_PLUGIN_ALLOW_PRIVATE")))
	return v == "1" || v == "true" || v == "yes"
}

func pluginBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return true
	}
	if v4 := ip.To4(); v4 != nil && v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
		return true
	}
	return false
}

func pluginResolveHost(ctx context.Context, host string, allowPrivate bool) ([]net.IP, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return nil, errors.New("empty host")
	}
	if ip := net.ParseIP(host); ip != nil {
		if !pluginAllowPrivateNetwork(allowPrivate) && pluginBlockedIP(ip) {
			return nil, fmt.Errorf("refusing private or local address %s (enable allow_private_network for local plugins)", ip.String())
		}
		return []net.IP{ip}, nil
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", host, err)
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("resolve %s: no addresses", host)
	}
	out := make([]net.IP, 0, len(addrs))
	for _, addr := range addrs {
		if !pluginAllowPrivateNetwork(allowPrivate) && pluginBlockedIP(addr.IP) {
			return nil, fmt.Errorf("refusing private or local address for %s (enable allow_private_network for local plugins)", host)
		}
		out = append(out, addr.IP)
	}
	return out, nil
}

func pluginDialContext(allowPrivate bool) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		ips, err := pluginResolveHost(ctx, host, allowPrivate)
		if err != nil {
			return nil, err
		}
		dialer := &net.Dialer{Timeout: 15 * time.Second}
		var lastErr error
		for _, ip := range ips {
			conn, derr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if derr == nil {
				return conn, nil
			}
			lastErr = derr
		}
		if lastErr == nil {
			lastErr = errors.New("no address to dial")
		}
		return nil, lastErr
	}
}

func (a *Adapter) acquireRequest(now time.Time) error {
	a.stateMu.Lock()
	if a.suspendedUntil != nil {
		if now.Before(*a.suspendedUntil) {
			until := *a.suspendedUntil
			a.stateMu.Unlock()
			return fmt.Errorf("suspended after repeated failures (retry after %s)", until.UTC().Format(time.RFC3339))
		}
		a.suspendedUntil = nil
	}
	a.stateMu.Unlock()

	a.rateMu.Lock()
	defer a.rateMu.Unlock()
	if a.rateLast.IsZero() {
		a.rateTokens = float64(a.maxRPM)
	} else {
		a.rateTokens += now.Sub(a.rateLast).Minutes() * float64(a.maxRPM)
		if a.rateTokens > float64(a.maxRPM) {
			a.rateTokens = float64(a.maxRPM)
		}
	}
	a.rateLast = now
	if a.rateTokens < 1 {
		return fmt.Errorf("rate limit exceeded (max %d requests/min)", a.maxRPM)
	}
	a.rateTokens--
	a.stateMu.Lock()
	a.requests++
	a.stateMu.Unlock()
	return nil
}

const maxRecentErrors = 5

func (a *Adapter) recordSuccess(now time.Time, latencyMS int64) {
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	a.consecutiveFailures = 0
	a.lastError = ""
	a.lastLatencyMS = latencyMS
	t := now
	a.lastSuccessAt = &t
	a.suspendedUntil = nil
}

func (a *Adapter) recordFailure(now time.Time, op string, err error) {
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	a.failures++
	a.consecutiveFailures++
	message := ""
	if err != nil {
		message = err.Error()
		a.lastError = message
	}
	t := now
	a.lastFailureAt = &t
	if message != "" {
		entry := ErrorRecord{At: t.UTC(), Op: op, Message: message}
		next := make([]ErrorRecord, 0, maxRecentErrors)
		next = append(next, entry)
		next = append(next, a.recentErrors...)
		if len(next) > maxRecentErrors {
			next = next[:maxRecentErrors]
		}
		a.recentErrors = next
	}
	if a.consecutiveFailures >= failureThreshold {
		until := now.Add(suspendDuration)
		a.suspendedUntil = &until
	}
}

func (a *Adapter) doRequest(ctx context.Context, method, op string, body []byte) ([]byte, error) {
	now := a.now()
	if err := a.acquireRequest(now); err != nil {
		return nil, fmt.Errorf("plugin %s: %w", a.protocol, err)
	}
	req, err := a.newRequest(ctx, method, op, body)
	if err != nil {
		return nil, fmt.Errorf("plugin %s: build %s request: %w", a.protocol, op, err)
	}
	started := time.Now()
	resp, err := a.client.Do(req)
	if err != nil {
		wrapped := fmt.Errorf("plugin %s: %s request failed: %w", a.protocol, op, err)
		a.recordFailure(now, op, wrapped)
		return nil, wrapped
	}
	data, err := a.readResponse(resp)
	if err != nil {
		wrapped := fmt.Errorf("%w", err)
		a.recordFailure(now, op, wrapped)
		return nil, wrapped
	}
	a.recordSuccess(now, time.Since(started).Milliseconds())
	return data, nil
}

// SandboxStatus returns a snapshot of the adapter's sandbox/health state.
func (a *Adapter) SandboxStatus() Status {
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	state := "healthy"
	if a.consecutiveFailures > 0 {
		state = "degraded"
	}
	if a.suspendedUntil != nil && a.now().Before(*a.suspendedUntil) {
		state = "suspended"
	}
	status := Status{
		Protocol:             string(a.protocol),
		State:                state,
		Requests:             a.requests,
		Failures:             a.failures,
		ConsecutiveFailures:  a.consecutiveFailures,
		LastError:            a.lastError,
		LastLatencyMS:        a.lastLatencyMS,
		AllowedCapabilities:  append([]string(nil), a.allowedList...),
		AllowPrivateNetwork:  a.allowPrivate,
		MaxRequestsPerMinute: a.maxRPM,
	}
	if len(a.recentErrors) > 0 {
		status.RecentErrors = append([]ErrorRecord(nil), a.recentErrors...)
	}
	if a.lastSuccessAt != nil {
		t := *a.lastSuccessAt
		status.LastSuccessAt = &t
	}
	if a.lastFailureAt != nil {
		t := *a.lastFailureAt
		status.LastFailureAt = &t
	}
	if a.suspendedUntil != nil {
		t := *a.suspendedUntil
		status.SuspendedUntil = &t
	}
	return status
}

// ResetSandbox clears the circuit breaker, failure counters, rate-limit bucket
// and cached capabilities. Used by an administrator after fixing a plugin.
func (a *Adapter) ResetSandbox() {
	a.stateMu.Lock()
	a.consecutiveFailures = 0
	a.lastError = ""
	a.lastLatencyMS = 0
	a.suspendedUntil = nil
	a.recentErrors = nil
	a.stateMu.Unlock()

	a.rateMu.Lock()
	a.rateLast = time.Time{}
	a.rateTokens = 0
	a.rateMu.Unlock()

	a.mu.Lock()
	a.caps = nil
	a.capsAt = time.Time{}
	a.mu.Unlock()
}

func (a *Adapter) post(ctx context.Context, op string, in any, out any) error {
	var body []byte
	if in != nil {
		var err error
		body, err = json.Marshal(in)
		if err != nil {
			return fmt.Errorf("plugin %s: encode %s request: %w", a.protocol, op, err)
		}
	}
	data, err := a.doRequest(ctx, http.MethodPost, op, body)
	if err != nil {
		return err
	}
	if out != nil && len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			a.recordFailure(a.now(), op, err)
			return fmt.Errorf("plugin %s: decode %s response: %w", a.protocol, op, err)
		}
	}
	return nil
}

// TestConnection performs a live connectivity check by requesting the
// plugin's capability document, bypassing the capability cache. It records
// success/failure in the sandbox health counters like any other request.
func (a *Adapter) TestConnection(ctx context.Context) TestResult {
	start := time.Now()
	checkedAt := a.now().UTC()
	data, err := a.doRequest(ctx, http.MethodGet, "capabilities", nil)
	result := TestResult{LatencyMS: time.Since(start).Milliseconds(), CheckedAt: checkedAt}
	if err != nil {
		result.Error = err.Error()
		result.Status = a.SandboxStatus()
		return result
	}
	var set adapter.CapabilitySet
	if err := json.Unmarshal(data, &set); err != nil {
		result.Error = fmt.Sprintf("plugin %s: decode capabilities: %v", a.protocol, err)
		result.Status = a.SandboxStatus()
		return result
	}
	set.Protocol = a.protocol
	if set.DisplayName == "" {
		set.DisplayName = a.displayName
	}
	if len(a.allowedCaps) > 0 {
		if set.Supports == nil {
			set.Supports = make(map[adapter.Capability]adapter.SupportLevel)
		}
		for capability := range set.Supports {
			if a.allowedCaps[capability] {
				continue
			}
			set.Supports[capability] = adapter.SupportUnsupported
			if set.Notes == nil {
				set.Notes = make(map[adapter.Capability]string)
			}
			set.Notes[capability] = "disabled by plugin sandbox allowlist"
		}
	}
	caps := make([]string, 0, len(set.Supports))
	for _, c := range adapter.AllCapabilities {
		if level := set.Level(c); level != adapter.SupportUnsupported && level != "" {
			caps = append(caps, string(c)+":"+string(level))
		}
	}
	result.OK = true
	result.DisplayName = set.DisplayName
	result.Capabilities = caps
	result.Status = a.SandboxStatus()
	a.mu.Lock()
	cp := set
	a.caps = &cp
	a.capsAt = a.now()
	a.mu.Unlock()
	return result
}

// Capabilities fetches the plugin's capability declaration (cached for 5
// minutes) and pins its protocol/display name to the configuration.
func (a *Adapter) Capabilities(ctx context.Context) (adapter.CapabilitySet, error) {
	a.mu.Lock()
	if a.caps != nil && time.Since(a.capsAt) < capabilityTTL {
		set := *a.caps
		a.mu.Unlock()
		return set, nil
	}
	a.mu.Unlock()

	data, err := a.doRequest(ctx, http.MethodGet, "capabilities", nil)
	if err != nil {
		return adapter.CapabilitySet{}, err
	}
	var set adapter.CapabilitySet
	if err := json.Unmarshal(data, &set); err != nil {
		return adapter.CapabilitySet{}, fmt.Errorf("plugin %s: decode capabilities: %w", a.protocol, err)
	}
	set.Protocol = a.protocol
	if set.DisplayName == "" {
		set.DisplayName = a.displayName
	}
	if len(a.allowedCaps) > 0 {
		if set.Supports == nil {
			set.Supports = make(map[adapter.Capability]adapter.SupportLevel)
		}
		for capability := range set.Supports {
			if a.allowedCaps[capability] {
				continue
			}
			set.Supports[capability] = adapter.SupportUnsupported
			if set.Notes == nil {
				set.Notes = make(map[adapter.Capability]string)
			}
			set.Notes[capability] = "disabled by plugin sandbox allowlist"
		}
	}
	a.mu.Lock()
	cp := set
	a.caps = &cp
	a.capsAt = time.Now()
	a.mu.Unlock()
	return set, nil
}

func (a *Adapter) FetchProfile(ctx context.Context, identifier string) (*adapter.RemoteProfile, error) {
	var out adapter.RemoteProfile
	if err := a.post(ctx, "fetch_profile", map[string]string{"identifier": identifier}, &out); err != nil {
		return nil, err
	}
	out.Protocol = a.protocol
	if out.ID == "" {
		out.ID = identifier
	}
	if out.Instance == "" {
		if u, err := url.Parse(a.baseURL); err == nil {
			out.Instance = u.Host
		}
	}
	return &out, nil
}

func (a *Adapter) FetchPost(ctx context.Context, objectID string) (*adapter.RemotePost, error) {
	var out adapter.RemotePost
	if err := a.post(ctx, "fetch_post", map[string]string{"object_id": objectID}, &out); err != nil {
		return nil, err
	}
	out.Protocol = a.protocol
	if out.ObjectID == "" {
		out.ObjectID = objectID
	}
	if out.Author.Protocol == "" {
		out.Author.Protocol = a.protocol
	}
	if out.Author.Instance == "" {
		if u, err := url.Parse(a.baseURL); err == nil {
			out.Author.Instance = u.Host
		}
	}
	if out.Visibility == "" {
		out.Visibility = model.VisibilityPublic
	}
	return &out, nil
}

func (a *Adapter) writeResult(ctx context.Context, op string, in any) (*adapter.DeliveryResult, error) {
	var out adapter.DeliveryResult
	if err := a.post(ctx, op, in, &out); err != nil {
		return nil, err
	}
	out.Protocol = a.protocol
	return &out, nil
}

func (a *Adapter) Publish(ctx context.Context, req adapter.PublishRequest) (*adapter.DeliveryResult, error) {
	return a.writeResult(ctx, "publish", req)
}

func (a *Adapter) Follow(ctx context.Context, req adapter.FollowRequest) (*adapter.DeliveryResult, error) {
	return a.writeResult(ctx, "follow", req)
}

func (a *Adapter) Like(ctx context.Context, req adapter.LikeRequest) (*adapter.DeliveryResult, error) {
	return a.writeResult(ctx, "like", req)
}

func (a *Adapter) React(ctx context.Context, req adapter.ReactRequest) (*adapter.DeliveryResult, error) {
	return a.writeResult(ctx, "react", req)
}

func (a *Adapter) Repost(ctx context.Context, req adapter.RepostRequest) (*adapter.DeliveryResult, error) {
	return a.writeResult(ctx, "repost", req)
}

func (a *Adapter) Delete(ctx context.Context, req adapter.DeleteRequest) (*adapter.DeliveryResult, error) {
	return a.writeResult(ctx, "delete", req)
}

// VerifyOwnership implements adapter.ProofVerifier by delegating ownership
// proof checks to the plugin's POST /verify_proof endpoint.
func (a *Adapter) VerifyOwnership(ctx context.Context, identifier string, proof model.Proof) error {
	var out struct {
		Verified bool   `json:"verified"`
		Error    string `json:"error,omitempty"`
	}
	if err := a.post(ctx, "verify_proof", map[string]any{"identifier": identifier, "proof": proof}, &out); err != nil {
		return err
	}
	if !out.Verified {
		if out.Error != "" {
			return errors.New(out.Error)
		}
		return errors.New("ownership proof rejected by plugin")
	}
	return nil
}
