package apub

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// handleMedia proxies remote ActivityPub media attachments so clients do not
// contact remote hosts directly (avoiding IP disclosure). It only fetches
// publicly routable hosts, does not follow redirects, and caps size and type.
func (s *Service) handleMedia(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimSpace(r.URL.Query().Get("url"))
	if raw == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "url parameter is required")
		return
	}
	target, err := url.Parse(raw)
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Hostname() == "" {
		writeError(w, http.StatusBadRequest, "invalid_url", "only http(s) URLs are supported")
		return
	}
	s.mu.Lock()
	allowLocal := s.allowLocalMedia
	s.mu.Unlock()
	if !allowLocal && !isPublicHost(r.Context(), target.Hostname()) {
		writeError(w, http.StatusForbidden, "blocked_host", "media host is not publicly routable")
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target.String(), nil)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_url", "invalid media URL")
		return
	}
	req.Header.Set("User-Agent", "KNOTIA/0.3")
	req.Header.Set("Accept", "image/*, video/*, audio/*")
	resp, err := s.mediaClient.Do(req)
	if err != nil {
		writeError(w, http.StatusBadGateway, "media_fetch_failed", "could not fetch remote media")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		writeError(w, http.StatusBadGateway, "media_fetch_failed", "remote media returned an error")
		return
	}
	ct := strings.ToLower(strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0]))
	if !strings.HasPrefix(ct, "image/") && !strings.HasPrefix(ct, "video/") && !strings.HasPrefix(ct, "audio/") {
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "only image, video and audio media are proxied")
		return
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxMediaBytes+1))
	if err != nil {
		writeError(w, http.StatusBadGateway, "media_fetch_failed", "could not read remote media")
		return
	}
	if len(data) > maxMediaBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "media_too_large", "remote media exceeds the size limit")
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func isPublicHost(ctx context.Context, host string) bool {
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return false
	}
	for _, ip := range ips {
		if isBlockedIP(ip) {
			return false
		}
	}
	return true
}

func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsInterfaceLocalMulticast() {
		return true
	}
	return false
}
