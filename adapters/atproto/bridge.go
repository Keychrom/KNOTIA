package atproto

import (
	"context"
	"fmt"
	"strings"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
	"github.com/rivo/uniseg"
)

const (
	// AT Protocol standard post limits (Bluesky lexicon): 300 graphemes and 3000 UTF-8 bytes.
	maxPostGraphemes = 300
	maxPostBytes     = 3000
	bridgeAccountID  = "urn:knotia:bridge:atproto"
)

// SetBridgeCredentials configures the optional instance-level AT Protocol
// bridge account (operator-provided identifier + app password). Users do not
// need their own PDS session to post when this bridge is configured; the
// password is held only in server memory from settings/env.
func (a *Adapter) SetBridgeCredentials(identifier, appPassword string) {
	id := strings.TrimPrefix(strings.TrimSpace(identifier), "@")
	pass := strings.TrimSpace(appPassword)
	a.bridgeCredMu.Lock()
	changed := a.bridgeIdentifier != id || a.bridgeAppPassword != pass
	a.bridgeIdentifier, a.bridgeAppPassword = id, pass
	a.bridgeCredMu.Unlock()
	if changed {
		a.DeleteSession(bridgeAccountID)
	}
}

// SetBridgePDS sets an optional explicit PDS base URL for the bridge account.
// Empty uses the #atproto_pds service endpoint discovered from the DID
// document, so any standards-compliant AT Protocol PDS (including Blacksky or
// self-hosted PDS instances) works without this override.
func (a *Adapter) SetBridgePDS(pds string) {
	pds = strings.TrimRight(strings.TrimSpace(pds), "/")
	a.bridgeCredMu.Lock()
	changed := a.bridgePDS != pds
	a.bridgePDS = pds
	a.bridgeCredMu.Unlock()
	if changed {
		a.DeleteSession(bridgeAccountID)
	}
}

// BridgePDS returns the PDS base URL used by the bridge session, or the
// configured override before login.
func (a *Adapter) BridgePDS() string {
	a.mu.RLock()
	sess := a.sessions[bridgeAccountID]
	a.mu.RUnlock()
	if sess != nil && sess.PDS != "" {
		return sess.PDS
	}
	a.bridgeCredMu.RLock()
	defer a.bridgeCredMu.RUnlock()
	return a.bridgePDS
}

// BridgeConfigured reports whether instance bridge credentials are present.
func (a *Adapter) BridgeConfigured() bool {
	a.bridgeCredMu.RLock()
	defer a.bridgeCredMu.RUnlock()
	return a.bridgeIdentifier != "" && a.bridgeAppPassword != ""
}

// BridgeIdentifier returns the configured bridge identifier (handle or DID).
func (a *Adapter) BridgeIdentifier() string {
	a.bridgeCredMu.RLock()
	defer a.bridgeCredMu.RUnlock()
	return a.bridgeIdentifier
}

// BridgeHandle returns the logged-in bridge handle, or the configured
// identifier before the first login.
func (a *Adapter) BridgeHandle() string {
	a.mu.RLock()
	sess := a.sessions[bridgeAccountID]
	a.mu.RUnlock()
	if sess != nil && sess.Handle != "" {
		return sess.Handle
	}
	return a.BridgeIdentifier()
}

// EnsureBridgeSession lazily logs the instance bridge account into its PDS.
func (a *Adapter) EnsureBridgeSession(ctx context.Context) error {
	a.bridgeLoginMu.Lock()
	defer a.bridgeLoginMu.Unlock()
	a.mu.RLock()
	existing := a.sessions[bridgeAccountID]
	a.mu.RUnlock()
	if existing != nil {
		return nil
	}
	a.bridgeCredMu.RLock()
	id, pass, pds := a.bridgeIdentifier, a.bridgeAppPassword, a.bridgePDS
	a.bridgeCredMu.RUnlock()
	if id == "" || pass == "" {
		return fmt.Errorf("%w: AT Protocol bridge credentials are not configured", adapter.ErrUnauthorized)
	}
	_, _, _, err := a.createSession(ctx, bridgeAccountID, id, pass, pds)
	return err
}

func graphemeCount(s string) int {
	return uniseg.GraphemeClusterCount(s)
}

func truncateGraphemes(s string, maxGraphemes, maxBytes int) string {
	if maxGraphemes <= 0 || maxBytes <= 0 {
		return ""
	}
	var b strings.Builder
	count := 0
	g := uniseg.NewGraphemes(s)
	for g.Next() {
		cluster := g.Str()
		if count+1 > maxGraphemes || b.Len()+len(cluster) > maxBytes {
			break
		}
		b.WriteString(cluster)
		count++
	}
	return b.String()
}

func validatePostText(text string) error {
	if graphemeCount(text) > maxPostGraphemes {
		return fmt.Errorf("atproto: post text exceeds the 300-grapheme AT Protocol limit")
	}
	if len(text) > maxPostBytes {
		return fmt.Errorf("atproto: post text exceeds the 3000-byte AT Protocol limit")
	}
	return nil
}

// buildBridgeText appends provenance attribution and truncates the content if
// needed so the final text always fits AT Protocol's 300 grapheme / 3000 byte
// limits. It returns the final text and whether truncation occurred.
func buildBridgeText(content, attribution string) (string, bool, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return "", false, fmt.Errorf("%w: AT Protocol bridge post content is empty", adapter.ErrInvalidInput)
	}
	attr := strings.TrimSpace(attribution)
	suffix := "\n\n— via KNOTIA"
	if attr != "" {
		suffix = "\n\n— " + attr + " via KNOTIA"
	}
	if graphemeCount(suffix) >= maxPostGraphemes || len(suffix) >= maxPostBytes {
		suffix = "\n\n— via KNOTIA"
	}
	if graphemeCount(content+suffix) <= maxPostGraphemes && len(content)+len(suffix) <= maxPostBytes {
		return content + suffix, false, nil
	}
	budgetG := maxPostGraphemes - graphemeCount(suffix) - 1
	budgetB := maxPostBytes - len(suffix) - len("…")
	if budgetG <= 0 || budgetB <= 0 {
		return "", false, fmt.Errorf("%w: AT Protocol attribution suffix leaves no room for post text", adapter.ErrInvalidInput)
	}
	truncated := truncateGraphemes(content, budgetG, budgetB)
	text := strings.TrimRight(truncated, " \t\r\n") + "…" + suffix
	if err := validatePostText(text); err != nil {
		return "", false, err
	}
	return text, true, nil
}

func newPostRecord(text string, now string) map[string]any {
	record := map[string]any{
		"$type":     "app.bsky.feed.post",
		"text":      text,
		"createdAt": now,
	}
	if facets := buildFacets(text); len(facets) > 0 {
		record["facets"] = facets
	}
	return record
}

// PublishBridge publishes a text post from the instance bridge account. It
// obeys AT Protocol's text limits (truncating with attribution when needed)
// and returns a delivery result note when truncation happened.
func (a *Adapter) PublishBridge(ctx context.Context, content, attribution string) (*adapter.DeliveryResult, error) {
	if err := a.EnsureBridgeSession(ctx); err != nil {
		return nil, err
	}
	text, truncated, err := buildBridgeText(content, attribution)
	if err != nil {
		return nil, err
	}
	sess, err := a.sessionFor(bridgeAccountID)
	if err != nil {
		return nil, err
	}
	record := newPostRecord(text, a.now().UTC().Format("2006-01-02T15:04:05.000Z"))
	uri, _, err := a.createRecord(ctx, sess, "app.bsky.feed.post", record)
	if err != nil {
		return nil, err
	}
	res := &adapter.DeliveryResult{Protocol: model.ProtocolATProto, ObjectID: uri, Delivered: true}
	if truncated {
		res.Note = "AT Protocol の上限（300 graphemes / 3000 bytes）に合わせて末尾を省略しました（via KNOTIA 表記付き）"
	}
	return res, nil
}
