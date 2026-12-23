package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const handoverFetchTimeout = 90 * time.Second

func handoverAllowPrivate() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("KNOTIA_HANDOVER_ALLOW_PRIVATE")))
	return v == "1" || v == "true" || v == "yes"
}

func handoverBlockedIP(ip net.IP) bool {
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
	// Carrier-grade NAT 100.64.0.0/10 is not covered by IsPrivate on all Go versions.
	if v4 := ip.To4(); v4 != nil && v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
		return true
	}
	return false
}

func resolveHandoverHost(ctx context.Context, host string) ([]net.IP, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return nil, errors.New("empty host")
	}
	if ip := net.ParseIP(host); ip != nil {
		if !handoverAllowPrivate() && handoverBlockedIP(ip) {
			return nil, fmt.Errorf("refusing to connect to private or local address %s", ip.String())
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
		if !handoverAllowPrivate() && handoverBlockedIP(addr.IP) {
			return nil, fmt.Errorf("refusing to connect to private or local address for %s", host)
		}
		out = append(out, addr.IP)
	}
	return out, nil
}

func handoverDialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := resolveHandoverHost(ctx, host)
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

// normalizeHandoverSource accepts the base URL of the old KNOTIA instance (or
// its /api/v1/accounts/me/export endpoint) and returns the base URL.
func normalizeHandoverSource(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, newInvalidInput("source_url is required")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, newInvalidInput("source_url must be an http(s) URL")
	}
	if u.User != nil {
		return nil, newInvalidInput("source_url must not include credentials")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return nil, newInvalidInput("source_url must not include a query or fragment")
	}
	trimmed := strings.TrimRight(u.Path, "/")
	if strings.HasSuffix(trimmed, "/api/v1/accounts/me/export") {
		trimmed = strings.TrimSuffix(trimmed, "/api/v1/accounts/me/export")
	}
	u.Path = strings.TrimRight(trimmed, "/")
	u.RawPath = ""
	return u, nil
}

// handleRemoteImportAccount fetches an account archive from another KNOTIA
// instance using the user's API token there and imports it into the current
// account. The token is used only for this single request and never stored.
func (s *Server) handleRemoteImportAccount(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var req struct {
		SourceURL string `json:"source_url"`
		Token     string `json:"token"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	token := strings.TrimSpace(req.Token)
	if token == "" {
		s.writeError(w, newInvalidInput("token is required (an API token created on the source KNOTIA account)"))
		return
	}
	base, err := normalizeHandoverSource(req.SourceURL)
	if err != nil {
		s.writeError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), handoverFetchTimeout)
	defer cancel()
	if _, err := resolveHandoverHost(ctx, base.Hostname()); err != nil {
		s.writeError(w, newInvalidInput(err.Error()))
		return
	}
	exportURL := strings.TrimRight(base.String(), "/") + "/api/v1/accounts/me/export"
	transport := &http.Transport{
		DialContext:           handoverDialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		IdleConnTimeout:       30 * time.Second,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Timeout:   handoverFetchTimeout,
		Transport: transport,
		CheckRedirect: func(next *http.Request, via []*http.Request) error {
			if len(via) >= 4 {
				return errors.New("too many redirects")
			}
			if next.URL.Scheme != "http" && next.URL.Scheme != "https" {
				return errors.New("redirect to unsupported scheme")
			}
			if next.URL.User != nil {
				return errors.New("redirect with credentials is not allowed")
			}
			if len(via) > 0 && !strings.EqualFold(next.URL.Hostname(), via[0].URL.Hostname()) {
				return errors.New("redirect to a different host is not allowed")
			}
			return nil
		},
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, exportURL, nil)
	if err != nil {
		s.writeError(w, newInvalidInput("invalid source_url"))
		return
	}
	httpReq.Header.Set("Authorization", "Bearer "+token)
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", "KNOTIA/handover")
	resp, err := client.Do(httpReq)
	if err != nil {
		s.writeError(w, newAPIError(http.StatusBadGateway, "handover_fetch_failed", "could not fetch archive from source instance: "+err.Error()))
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		s.writeError(w, newAPIError(http.StatusBadRequest, "source_auth_failed", "the source instance rejected the API token; create an API token on the old account and try again"))
		return
	}
	if resp.StatusCode != http.StatusOK {
		s.writeError(w, newAPIError(http.StatusBadGateway, "handover_fetch_failed", fmt.Sprintf("source instance returned status %d for the account export", resp.StatusCode)))
		return
	}
	if resp.ContentLength > maxAccountImportBytes {
		s.writeError(w, newInvalidInput("source archive is too large (max 96 MiB)"))
		return
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAccountImportBytes+1))
	if err != nil {
		s.writeError(w, newAPIError(http.StatusBadGateway, "handover_fetch_failed", "could not read archive from source instance"))
		return
	}
	if len(raw) > maxAccountImportBytes {
		s.writeError(w, newInvalidInput("source archive is too large (max 96 MiB)"))
		return
	}
	doc, perr := parseAccountArchive(raw)
	if perr != nil {
		s.writeError(w, newAPIError(http.StatusBadRequest, "invalid_source_archive", "source instance did not return a valid KNOTIA account archive: "+perr.Error()))
		return
	}
	result, ierr := s.importAccountDocument(ctx, current, doc)
	if ierr != nil {
		s.writeError(w, ierr)
		return
	}
	result.SourceURL = strings.TrimRight(base.String(), "/")
	writeJSON(w, http.StatusOK, result)
}
