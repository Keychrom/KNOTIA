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
	defaultTimeout  = 15 * time.Second
	maxResponseSize = 2 << 20
	capabilityTTL   = 5 * time.Minute
)

var protocolPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,31}$`)

// Config is one external adapter plugin entry.
type Config struct {
	Protocol       string `json:"protocol"`
	DisplayName    string `json:"display_name,omitempty"`
	BaseURL        string `json:"base_url"`
	Token          string `json:"token,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
}

// ConfigFile is the JSON shape of KNOTIA_ADAPTER_PLUGINS.
type ConfigFile struct {
	Plugins []Config `json:"plugins"`
}

// Adapter proxies adapter operations to an external HTTP plugin.
type Adapter struct {
	cfg         Config
	protocol    model.Protocol
	displayName string
	baseURL     string
	token       string
	client      *http.Client

	mu     sync.Mutex
	caps   *adapter.CapabilitySet
	capsAt time.Time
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
	return &Adapter{
		cfg:         cfg,
		protocol:    model.Protocol(proto),
		displayName: display,
		baseURL:     base,
		token:       strings.TrimSpace(cfg.Token),
		client:      &http.Client{Timeout: timeout},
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

func (a *Adapter) post(ctx context.Context, op string, in any, out any) error {
	var body []byte
	if in != nil {
		var err error
		body, err = json.Marshal(in)
		if err != nil {
			return fmt.Errorf("plugin %s: encode %s request: %w", a.protocol, op, err)
		}
	}
	req, err := a.newRequest(ctx, http.MethodPost, op, body)
	if err != nil {
		return fmt.Errorf("plugin %s: build %s request: %w", a.protocol, op, err)
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return fmt.Errorf("plugin %s: %s request failed: %w", a.protocol, op, err)
	}
	data, err := a.readResponse(resp)
	if err != nil {
		return err
	}
	if out != nil && len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("plugin %s: decode %s response: %w", a.protocol, op, err)
		}
	}
	return nil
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

	req, err := a.newRequest(ctx, http.MethodGet, "capabilities", nil)
	if err != nil {
		return adapter.CapabilitySet{}, err
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return adapter.CapabilitySet{}, fmt.Errorf("plugin %s: capabilities request failed: %w", a.protocol, err)
	}
	data, err := a.readResponse(resp)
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
