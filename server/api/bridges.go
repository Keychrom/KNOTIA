package api

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"

	nostradapter "github.com/knotia-project/knotia/adapters/nostr"
)

const maxNostrBridgeContentBytes = 32 << 10

var bridgeHashtagPattern = regexp.MustCompile(`#([\p{L}\p{N}_]{1,64})`)

// NostrBridge exposes the instance-level Nostr bridge identity used when a
// user has not configured their own Nostr signing key.
type NostrBridge interface {
	BridgeInfo() (configured bool, pubkey, npub string)
	PublishBridgeNote(ctx context.Context, content string, tags [][]string) (*nostradapter.PublishReport, error)
}

// ATProtoBridge exposes the instance-level AT Protocol bridge configuration
// (an operator-provided PDS account) used when a user has not linked their own.
type ATProtoBridge interface {
	BridgeConfigured() bool
	BridgeIdentifier() string
	BridgeHandle() string
	BridgePDS() string
}

// handleBridges reports non-secret status of the instance posting bridges.
func (s *Server) handleBridges(w http.ResponseWriter, r *http.Request) {
	nostr := map[string]any{"configured": false}
	if s.nostrBridge != nil {
		configured, pubkey, npub := s.nostrBridge.BridgeInfo()
		nostr["configured"] = configured
		if configured {
			nostr["pubkey"] = pubkey
			nostr["npub"] = npub
		}
	}
	atproto := map[string]any{"configured": false}
	if s.atprotoBridge != nil {
		configured := s.atprotoBridge.BridgeConfigured()
		atproto["configured"] = configured
		if configured {
			atproto["identifier"] = s.atprotoBridge.BridgeIdentifier()
			atproto["handle"] = s.atprotoBridge.BridgeHandle()
			if pds := s.atprotoBridge.BridgePDS(); pds != "" {
				atproto["pds"] = pds
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"nostr": nostr, "atproto": atproto})
}

// handleNostrBridgePost signs a kind 1 note with the instance Nostr bridge key
// and broadcasts it to the configured relays. Used only when the current
// account has no personal Nostr signing key configured in the browser.
func (s *Server) handleNostrBridgePost(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if s.rejectMovedAccount(w, current) {
		return
	}
	if s.nostrBridge == nil {
		s.writeError(w, newAPIError(http.StatusServiceUnavailable, "nostr_bridge_unavailable", "Nostr bridge is not configured"))
		return
	}
	configured, pubkey, npub := s.nostrBridge.BridgeInfo()
	if !configured {
		s.writeError(w, newAPIError(http.StatusServiceUnavailable, "nostr_bridge_unavailable", "Nostr bridge key is not configured"))
		return
	}
	var req struct {
		Content string `json:"content"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	content := strings.TrimSpace(req.Content)
	if content == "" {
		s.writeError(w, newInvalidInput("content is required"))
		return
	}
	if len(content) > maxNostrBridgeContentBytes {
		s.writeError(w, newInvalidInput("content is too long for a Nostr relay note (max 32 KiB)"))
		return
	}
	display := strings.TrimSpace(current.DisplayName)
	if display == "" {
		display = current.Username
	}
	handle := strings.TrimSpace(current.Handle)
	label := display
	if handle != "" {
		if display != "" && display != handle {
			label = display + " (" + handle + ")"
		} else {
			label = handle
		}
	}
	attribution := "\n\n— " + label + " via KNOTIA"
	if len(content)+len(attribution) > maxNostrBridgeContentBytes {
		s.writeError(w, newInvalidInput("content plus attribution exceeds the 32 KiB Nostr relay note limit"))
		return
	}
	note := content + attribution
	tags := [][]string{
		{"client", "knotia"},
	}
	if handle != "" {
		tags = append(tags, []string{"knotia", handle})
	}
	seenTags := make(map[string]bool)
	for _, match := range bridgeHashtagPattern.FindAllStringSubmatch(content, -1) {
		if len(match) < 2 {
			continue
		}
		tag := strings.ToLower(match[1])
		if seenTags[tag] {
			continue
		}
		seenTags[tag] = true
		tags = append(tags, []string{"t", tag})
		if len(tags) >= 12 {
			break
		}
	}
	pubCtx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	report, err := s.nostrBridge.PublishBridgeNote(pubCtx, note, tags)
	if err != nil {
		if report != nil && len(report.AcceptedRelays) > 0 {
			// Partial relay acceptance is reported below.
		} else {
			s.writeError(w, newAPIError(http.StatusBadGateway, "relay_publish_failed", err.Error()))
			return
		}
	}
	accepted := 0
	total := 0
	eventID := ""
	if report != nil {
		eventID = report.EventID
		accepted = len(report.AcceptedRelays)
		total = len(report.AcceptedRelays) + len(report.RejectedRelays)
	}
	s.hub.publish("refresh", map[string]any{"topic": "nostr", "account_id": current.ID})
	writeJSON(w, http.StatusAccepted, map[string]any{
		"event_id":        eventID,
		"pubkey":          pubkey,
		"npub":            npub,
		"accepted_relays": accepted,
		"total_relays":    total,
	})
}
