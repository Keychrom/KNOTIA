package atproto

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
)

type pdsSession struct {
	AccountID  string
	DID        string
	Handle     string
	PDS        string
	AccessJWT  string
	RefreshJWT string

	AuthMethod    string // "password" or "oauth"
	OAuth         bool
	DPoPKey       *ecdsa.PrivateKey
	TokenExpiry   time.Time
	TokenEndpoint string
	OAuthClientID string
	DPoPNonce     string
	Persisted     bool
}

type didDocument struct {
	ID          string   `json:"id"`
	AlsoKnownAs []string `json:"alsoKnownAs"`
	Service     []struct {
		ID              string `json:"id"`
		Type            string `json:"type"`
		ServiceEndpoint string `json:"serviceEndpoint"`
	} `json:"service"`
}

// rawHTTPBody sends raw bytes with an explicit content type instead of JSON.
type rawHTTPBody struct {
	Data        []byte
	ContentType string
}

func (a *Adapter) doJSON(ctx context.Context, method, endpoint string, body any, bearer string) (int, []byte, error) {
	var reader io.Reader
	contentType := "application/json"
	if body != nil {
		if raw, ok := body.(rawHTTPBody); ok {
			reader = bytes.NewReader(raw.Data)
			contentType = raw.ContentType
		} else {
			raw, err := json.Marshal(body)
			if err != nil {
				return 0, nil, err
			}
			reader = bytes.NewReader(raw)
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", a.userAgent)
	if body != nil {
		req.Header.Set("Content-Type", contentType)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("atproto: %s %s: %w", method, endpoint, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("atproto: read response: %w", err)
	}
	return resp.StatusCode, data, nil
}

func (a *Adapter) resolveHandle(ctx context.Context, handle string) (string, error) {
	path := "/xrpc/com.atproto.identity.resolveHandle?handle=" + url.QueryEscape(handle)
	status, data, err := a.doJSONAnyBase(ctx, http.MethodGet, path, nil, "")
	if err != nil {
		return "", err
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound {
		return "", fmt.Errorf("%w: handle %q not found", adapter.ErrNotFound, handle)
	}
	if status < 200 || status >= 300 {
		return "", fmt.Errorf("atproto: resolveHandle status %d", status)
	}
	var out struct {
		DID string `json:"did"`
	}
	if err := json.Unmarshal(data, &out); err != nil || !strings.HasPrefix(out.DID, "did:") {
		return "", fmt.Errorf("%w: invalid resolveHandle response for %q", adapter.ErrNotFound, handle)
	}
	return out.DID, nil
}

func (a *Adapter) fetchDIDDoc(ctx context.Context, did string) (*didDocument, error) {
	var endpoint string
	switch {
	case strings.HasPrefix(did, "did:plc:"):
		endpoint = a.directoryURL + "/" + did
	case strings.HasPrefix(did, "did:web:"):
		rest := strings.TrimPrefix(did, "did:web:")
		parts := strings.Split(rest, ":")
		host := parts[0]
		scheme := "https"
		if strings.HasPrefix(host, "127.0.0.1") || strings.HasPrefix(host, "localhost") {
			scheme = "http"
		}
		endpoint = scheme + "://" + host
		if len(parts) > 1 {
			endpoint += "/" + strings.Join(parts[1:], "/")
		}
		endpoint += "/did.json"
	default:
		return nil, fmt.Errorf("atproto: unsupported DID method %q", did)
	}
	status, data, err := a.doJSON(ctx, http.MethodGet, endpoint, nil, "")
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound || status == http.StatusBadRequest {
		return nil, fmt.Errorf("%w: DID %s not found", adapter.ErrNotFound, did)
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("atproto: fetch DID document status %d", status)
	}
	var doc didDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("atproto: decode DID document: %w", err)
	}
	if doc.ID == "" {
		doc.ID = did
	}
	return &doc, nil
}

func didDocHandle(doc *didDocument) string {
	for _, aka := range doc.AlsoKnownAs {
		lower := strings.ToLower(strings.TrimSpace(aka))
		if strings.HasPrefix(lower, "at://") {
			h := strings.TrimSuffix(strings.TrimPrefix(lower, "at://"), "/")
			if h != "" {
				return h
			}
		}
	}
	return ""
}

func didDocHasHandle(doc *didDocument, handle string) bool {
	for _, aka := range doc.AlsoKnownAs {
		lower := strings.ToLower(strings.TrimSpace(aka))
		if strings.HasPrefix(lower, "at://") && strings.EqualFold(strings.TrimSuffix(strings.TrimPrefix(lower, "at://"), "/"), handle) {
			return true
		}
	}
	return false
}

func didDocPDS(doc *didDocument) string {
	for _, svc := range doc.Service {
		if svc.ID == "#atproto_pds" || svc.Type == "AtprotoPersonalDataServer" {
			return strings.TrimRight(svc.ServiceEndpoint, "/")
		}
	}
	return ""
}

// VerifyOwnership implements atproto-did proofs: the identifier (handle or
// DID) must resolve to a DID whose DID document lists the handle in
// alsoKnownAs, and the handle must resolve back to the same DID.
func (a *Adapter) VerifyOwnership(ctx context.Context, identifier string, proof model.Proof) error {
	if proof.Method != "atproto-did" {
		return fmt.Errorf("atproto: unsupported proof method %q", proof.Method)
	}
	id := strings.TrimPrefix(strings.TrimSpace(identifier), "@")
	if id == "" {
		return fmt.Errorf("atproto: empty identifier")
	}
	if strings.HasPrefix(id, "did:") {
		doc, err := a.fetchDIDDoc(ctx, id)
		if err != nil {
			return fmt.Errorf("atproto: resolve DID: %w", err)
		}
		handle := didDocHandle(doc)
		if handle == "" {
			return fmt.Errorf("atproto: DID document has no at:// handle")
		}
		resolved, err := a.resolveHandle(ctx, handle)
		if err != nil {
			return fmt.Errorf("atproto: resolve handle %q: %w", handle, err)
		}
		if !strings.EqualFold(resolved, id) {
			return fmt.Errorf("atproto: handle %q resolves to a different DID", handle)
		}
		return nil
	}
	handle := strings.ToLower(id)
	did, err := a.resolveHandle(ctx, handle)
	if err != nil {
		return fmt.Errorf("atproto: resolve handle %q: %w", handle, err)
	}
	doc, err := a.fetchDIDDoc(ctx, did)
	if err != nil {
		return fmt.Errorf("atproto: resolve DID: %w", err)
	}
	if !didDocHasHandle(doc, handle) {
		return fmt.Errorf("atproto: DID document for %s does not list handle %q", did, handle)
	}
	return nil
}

// resolveIdentity resolves a handle or DID to its DID, canonical handle and
// PDS endpoint.
func (a *Adapter) resolveIdentity(ctx context.Context, identifier string) (did, handle, pds string, err error) {
	id := strings.TrimPrefix(strings.TrimSpace(identifier), "@")
	if strings.HasPrefix(id, "did:") {
		did = id
		doc, err := a.fetchDIDDoc(ctx, did)
		if err != nil {
			return "", "", "", err
		}
		handle = didDocHandle(doc)
		pds = didDocPDS(doc)
		if pds == "" {
			return "", "", "", fmt.Errorf("atproto: DID document %s has no atproto_pds service", did)
		}
		return did, handle, pds, nil
	}
	handle = strings.ToLower(id)
	did, err = a.resolveHandle(ctx, handle)
	if err != nil {
		return "", "", "", err
	}
	doc, err := a.fetchDIDDoc(ctx, did)
	if err != nil {
		return "", "", "", err
	}
	if docHandle := didDocHandle(doc); docHandle != "" && !strings.EqualFold(docHandle, handle) {
		return "", "", "", fmt.Errorf("atproto: DID document handle %q does not match %q", docHandle, handle)
	}
	pds = didDocPDS(doc)
	if pds == "" {
		return "", "", "", fmt.Errorf("atproto: DID document %s has no atproto_pds service", did)
	}
	return did, handle, pds, nil
}

// CreateSession logs in to the account's PDS with an app password, keeps the
// tokens in memory (never in the state snapshot) and returns the DID, handle
// and PDS endpoint.
func (a *Adapter) CreateSession(ctx context.Context, accountID, identifier, appPassword string) (did, handle, pds string, err error) {
	return a.createSession(ctx, accountID, identifier, appPassword, "")
}

// createSession creates a PDS session, optionally using an explicit PDS base
// URL instead of the #atproto_pds service in the account's DID document
// (useful for non-Bluesky / self-hosted AT Protocol PDS deployments).
func (a *Adapter) createSession(ctx context.Context, accountID, identifier, appPassword, pdsOverride string) (did, handle, pds string, err error) {
	id := strings.TrimPrefix(strings.TrimSpace(identifier), "@")
	if accountID == "" || id == "" || appPassword == "" {
		return "", "", "", fmt.Errorf("%w: account id, identifier and app password are required", adapter.ErrNotFound)
	}
	var resolvedDID, resolvedHandle, pdsURL string
	pdsOverride = strings.TrimRight(strings.TrimSpace(pdsOverride), "/")
	if pdsOverride != "" {
		parsed, parseErr := url.Parse(pdsOverride)
		if parseErr != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return "", "", "", fmt.Errorf("%w: invalid AT Protocol PDS URL %q", adapter.ErrNotFound, pdsOverride)
		}
		pdsURL = pdsOverride
		if strings.HasPrefix(id, "did:") {
			resolvedDID = id
		} else {
			resolvedHandle = strings.ToLower(id)
			resolvedDID, err = a.resolveHandle(ctx, resolvedHandle)
			if err != nil {
				// Some self-hosted PDS deployments also expose handle resolution.
				status, data, rerr := a.doJSON(ctx, http.MethodGet, pdsURL+"/xrpc/com.atproto.identity.resolveHandle?handle="+url.QueryEscape(resolvedHandle), nil, "")
				if rerr == nil && status >= 200 && status < 300 {
					var out struct {
						DID string `json:"did"`
					}
					if json.Unmarshal(data, &out) == nil && strings.HasPrefix(out.DID, "did:") {
						resolvedDID = out.DID
						err = nil
					}
				}
				if err != nil {
					return "", "", "", err
				}
			}
		}
	} else {
		resolvedDID, resolvedHandle, pdsURL, err = a.resolveIdentity(ctx, id)
		if err != nil {
			return "", "", "", err
		}
	}
	status, data, err := a.doJSON(ctx, http.MethodPost, pdsURL+"/xrpc/com.atproto.server.createSession",
		map[string]string{"identifier": id, "password": appPassword}, "")
	if err != nil {
		return "", "", "", err
	}
	if status == http.StatusUnauthorized || status == http.StatusBadRequest {
		return "", "", "", fmt.Errorf("%w: PDS rejected credentials", adapter.ErrUnauthorized)
	}
	if status < 200 || status >= 300 {
		return "", "", "", fmt.Errorf("atproto: createSession status %d: %s", status, strings.TrimSpace(string(data)))
	}
	var out struct {
		AccessJWT  string `json:"accessJwt"`
		RefreshJWT string `json:"refreshJwt"`
		Handle     string `json:"handle"`
		DID        string `json:"did"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", "", "", fmt.Errorf("atproto: decode session: %w", err)
	}
	if out.AccessJWT == "" || out.DID == "" {
		return "", "", "", fmt.Errorf("atproto: PDS returned an incomplete session")
	}
	if out.DID != resolvedDID {
		return "", "", "", fmt.Errorf("atproto: session DID %s does not match resolved DID %s", out.DID, resolvedDID)
	}
	if out.Handle == "" {
		out.Handle = resolvedHandle
	}
	sess := &pdsSession{
		AccountID: accountID, DID: out.DID, Handle: out.Handle, PDS: pdsURL,
		AccessJWT: out.AccessJWT, RefreshJWT: out.RefreshJWT, AuthMethod: "password",
	}
	a.mu.Lock()
	a.sessions[accountID] = sess
	a.mu.Unlock()
	a.deletePersistedRecord(accountID)
	return out.DID, out.Handle, pdsURL, nil
}

// DeleteSession removes an in-memory PDS session for an account.
func (a *Adapter) DeleteSession(accountID string) {
	a.mu.Lock()
	delete(a.sessions, accountID)
	a.mu.Unlock()
	a.oauthMu.Lock()
	for state, flow := range a.oauthFlows {
		if flow != nil && flow.AccountID == accountID {
			delete(a.oauthFlows, state)
		}
	}
	a.oauthMu.Unlock()
	a.deletePersistedRecord(accountID)
}

// SessionAuthMethod reports how an account's PDS session was created
// ("oauth" or "password"). It returns an empty string when no session exists.
func (a *Adapter) SessionAuthMethod(accountID string) string {
	if accountID == "" {
		return ""
	}
	a.mu.RLock()
	sess := a.sessions[accountID]
	a.mu.RUnlock()
	if sess == nil {
		return ""
	}
	if sess.OAuth {
		return "oauth"
	}
	if sess.AuthMethod != "" {
		return sess.AuthMethod
	}
	return "password"
}

// SessionInfo reports the in-memory PDS session for a local account, if any.
// It never returns tokens.
func (a *Adapter) SessionInfo(accountID string) (did, handle, pds string, ok bool) {
	if accountID == "" {
		return "", "", "", false
	}
	a.mu.RLock()
	sess := a.sessions[accountID]
	a.mu.RUnlock()
	if sess == nil {
		return "", "", "", false
	}
	return sess.DID, sess.Handle, sess.PDS, true
}

func (a *Adapter) sessionFor(accountID string) (*pdsSession, error) {
	if accountID == "" {
		return nil, fmt.Errorf("%w: AT Protocol writes need a local account context", adapter.ErrUnauthorized)
	}
	a.mu.RLock()
	sess := a.sessions[accountID]
	a.mu.RUnlock()
	if sess == nil {
		return nil, fmt.Errorf("%w: no AT Protocol PDS session for this account; create one via POST /api/v1/atproto/session", adapter.ErrUnauthorized)
	}
	return sess, nil
}

func (a *Adapter) refreshSession(ctx context.Context, sess *pdsSession) error {
	a.mu.RLock()
	isOAuth := sess.OAuth
	pds, refresh := sess.PDS, sess.RefreshJWT
	a.mu.RUnlock()
	if isOAuth {
		return a.refreshOAuthSession(ctx, sess)
	}
	if refresh == "" {
		return fmt.Errorf("%w: no refresh token", adapter.ErrUnauthorized)
	}
	status, data, err := a.doJSON(ctx, http.MethodPost, pds+"/xrpc/com.atproto.server.refreshSession", nil, refresh)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("%w: refreshSession status %d", adapter.ErrUnauthorized, status)
	}
	var out struct {
		AccessJWT  string `json:"accessJwt"`
		RefreshJWT string `json:"refreshJwt"`
		Handle     string `json:"handle"`
		DID        string `json:"did"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return fmt.Errorf("atproto: decode refreshSession: %w", err)
	}
	if out.AccessJWT == "" {
		return fmt.Errorf("%w: refreshSession returned no access token", adapter.ErrUnauthorized)
	}
	a.mu.Lock()
	sess.AccessJWT = out.AccessJWT
	if out.RefreshJWT != "" {
		sess.RefreshJWT = out.RefreshJWT
	}
	if out.Handle != "" {
		sess.Handle = out.Handle
	}
	if out.DID != "" {
		sess.DID = out.DID
	}
	a.mu.Unlock()
	return nil
}

func (a *Adapter) pdsRequest(ctx context.Context, sess *pdsSession, method, path string, body any) ([]byte, error) {
	a.mu.RLock()
	isOAuth := sess.OAuth
	pds, access := sess.PDS, sess.AccessJWT
	a.mu.RUnlock()
	if isOAuth {
		return a.pdsRequestOAuth(ctx, sess, method, path, body)
	}
	status, data, err := a.doJSON(ctx, method, pds+path, body, access)
	if err != nil {
		return nil, err
	}
	if status == http.StatusUnauthorized {
		if rerr := a.refreshSession(ctx, sess); rerr != nil {
			return nil, fmt.Errorf("%w: %v", adapter.ErrUnauthorized, rerr)
		}
		a.mu.RLock()
		access = sess.AccessJWT
		a.mu.RUnlock()
		status, data, err = a.doJSON(ctx, method, pds+path, body, access)
		if err != nil {
			return nil, err
		}
	}
	if status == http.StatusUnauthorized {
		return nil, fmt.Errorf("%w: PDS rejected the session", adapter.ErrUnauthorized)
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("atproto: %s %s: status %d: %s", method, path, status, strings.TrimSpace(string(data)))
	}
	return data, nil
}

func (a *Adapter) createRecord(ctx context.Context, sess *pdsSession, collection string, record map[string]any) (uri, cid string, err error) {
	a.mu.RLock()
	did := sess.DID
	a.mu.RUnlock()
	data, err := a.pdsRequest(ctx, sess, http.MethodPost, "/xrpc/com.atproto.repo.createRecord",
		map[string]any{"repo": did, "collection": collection, "record": record})
	if err != nil {
		return "", "", err
	}
	var out struct {
		URI string `json:"uri"`
		CID string `json:"cid"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", "", fmt.Errorf("atproto: decode createRecord: %w", err)
	}
	if out.URI == "" {
		return "", "", fmt.Errorf("atproto: createRecord returned no uri")
	}
	return out.URI, out.CID, nil
}

type postRef struct {
	URI    string `json:"uri"`
	CID    string `json:"cid"`
	Record struct {
		Reply *struct {
			Root   struct{ URI, CID string } `json:"root"`
			Parent struct{ URI, CID string } `json:"parent"`
		} `json:"reply"`
	} `json:"record"`
}

// resolvePostRef looks up a post's CID (and thread root) through the AppView.
func (a *Adapter) resolvePostRef(ctx context.Context, uri string) (cid, rootURI, rootCID string, err error) {
	path := "/xrpc/app.bsky.feed.getPosts?uris=" + url.QueryEscape(uri)
	status, data, err := a.doJSONAnyBase(ctx, http.MethodGet, path, nil, "")
	if err != nil {
		return "", "", "", err
	}
	if status < 200 || status >= 300 {
		return "", "", "", fmt.Errorf("atproto: getPosts status %d", status)
	}
	var doc struct {
		Posts []postRef `json:"posts"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return "", "", "", fmt.Errorf("atproto: decode getPosts: %w", err)
	}
	if len(doc.Posts) == 0 || doc.Posts[0].CID == "" {
		return "", "", "", fmt.Errorf("%w: AT Protocol post %s not found", adapter.ErrNotFound, uri)
	}
	p := doc.Posts[0]
	if p.Record.Reply != nil && p.Record.Reply.Root.URI != "" && p.Record.Reply.Root.CID != "" {
		return p.CID, p.Record.Reply.Root.URI, p.Record.Reply.Root.CID, nil
	}
	return p.CID, uri, p.CID, nil
}

var hashtagPattern = regexp.MustCompile(`#([\p{L}\p{N}_]+)`)

// buildFacets creates app.bsky.richtext.facet tag facets for hashtags.
func buildFacets(text string) []map[string]any {
	matches := hashtagPattern.FindAllStringIndex(text, -1)
	if len(matches) == 0 {
		return nil
	}
	facets := make([]map[string]any, 0, len(matches))
	for _, m := range matches {
		facets = append(facets, map[string]any{
			"index": map[string]int{"byteStart": m[0], "byteEnd": m[1]},
			"features": []map[string]any{{
				"$type": "app.bsky.richtext.facet#tag",
				"tag":   text[m[0]+1 : m[1]],
			}},
		})
	}
	return facets
}

func parseATURI(uri string) (collection, rkey string, err error) {
	rest := strings.TrimPrefix(uri, "at://")
	parts := strings.SplitN(rest, "/", 3)
	if len(parts) != 3 || parts[1] == "" || parts[2] == "" {
		return "", "", fmt.Errorf("atproto: invalid at:// URI %q", uri)
	}
	return parts[1], parts[2], nil
}

// Publish creates an app.bsky.feed.post record (optionally a reply or quote)
// in the actor's repository.
func (a *Adapter) Publish(ctx context.Context, req adapter.PublishRequest) (*adapter.DeliveryResult, error) {
	if req.Visibility != "" && req.Visibility != model.VisibilityPublic {
		return nil, &adapter.CapabilityError{
			Protocol: model.ProtocolATProto, Capability: adapter.CapPublish, Visibility: req.Visibility,
			Reason: "AT Protocol only represents public posts",
		}
	}
	sess, err := a.sessionFor(req.Actor.LocalAccountID)
	if err != nil {
		return nil, err
	}
	text := req.Content
	if err := validatePostText(text); err != nil {
		return nil, err
	}
	record := newPostRecord(text, a.now().UTC().Format(time.RFC3339))
	if req.InReplyTo != nil && req.InReplyTo.Identifier != "" {
		parent := req.InReplyTo.Identifier
		cid, rootURI, rootCID, err := a.resolvePostRef(ctx, parent)
		if err != nil {
			return nil, err
		}
		record["reply"] = map[string]any{
			"root":   map[string]string{"uri": rootURI, "cid": rootCID},
			"parent": map[string]string{"uri": parent, "cid": cid},
		}
	}
	var quote map[string]string
	if req.Quoted != nil && req.Quoted.Identifier != "" {
		cid, _, _, err := a.resolvePostRef(ctx, req.Quoted.Identifier)
		if err != nil {
			return nil, err
		}
		quote = map[string]string{"uri": req.Quoted.Identifier, "cid": cid}
	}
	images, err := a.uploadImages(ctx, sess, req.Attachments)
	if err != nil {
		return nil, err
	}
	if embed := buildPostEmbed(images, quote); embed != nil {
		record["embed"] = embed
	}
	uri, _, err := a.createRecord(ctx, sess, "app.bsky.feed.post", record)
	if err != nil {
		return nil, err
	}
	return &adapter.DeliveryResult{Protocol: model.ProtocolATProto, ObjectID: uri, Delivered: true}, nil
}

// Like creates an app.bsky.feed.like record for a remote post.
func (a *Adapter) Like(ctx context.Context, req adapter.LikeRequest) (*adapter.DeliveryResult, error) {
	sess, err := a.sessionFor(req.Actor.LocalAccountID)
	if err != nil {
		return nil, err
	}
	uri := req.Target.Identifier
	cid, _, _, err := a.resolvePostRef(ctx, uri)
	if err != nil {
		return nil, err
	}
	record := map[string]any{
		"$type":     "app.bsky.feed.like",
		"subject":   map[string]string{"uri": uri, "cid": cid},
		"createdAt": a.now().UTC().Format(time.RFC3339),
	}
	id, _, err := a.createRecord(ctx, sess, "app.bsky.feed.like", record)
	if err != nil {
		return nil, err
	}
	return &adapter.DeliveryResult{Protocol: model.ProtocolATProto, ObjectID: id, Delivered: true}, nil
}

// Repost creates an app.bsky.feed.repost record for a remote post.
func (a *Adapter) Repost(ctx context.Context, req adapter.RepostRequest) (*adapter.DeliveryResult, error) {
	sess, err := a.sessionFor(req.Actor.LocalAccountID)
	if err != nil {
		return nil, err
	}
	uri := req.Target.Identifier
	cid, _, _, err := a.resolvePostRef(ctx, uri)
	if err != nil {
		return nil, err
	}
	record := map[string]any{
		"$type":     "app.bsky.feed.repost",
		"subject":   map[string]string{"uri": uri, "cid": cid},
		"createdAt": a.now().UTC().Format(time.RFC3339),
	}
	id, _, err := a.createRecord(ctx, sess, "app.bsky.feed.repost", record)
	if err != nil {
		return nil, err
	}
	return &adapter.DeliveryResult{Protocol: model.ProtocolATProto, ObjectID: id, Delivered: true}, nil
}

// Follow creates an app.bsky.graph.follow record for a remote DID.
func (a *Adapter) Follow(ctx context.Context, req adapter.FollowRequest) (*adapter.DeliveryResult, error) {
	sess, err := a.sessionFor(req.Actor.LocalAccountID)
	if err != nil {
		return nil, err
	}
	subject := strings.TrimSpace(req.Target.Identifier)
	if !strings.HasPrefix(subject, "did:") {
		resolved, err := a.resolveHandle(ctx, strings.TrimPrefix(subject, "@"))
		if err != nil {
			return nil, err
		}
		subject = resolved
	}
	record := map[string]any{
		"$type":     "app.bsky.graph.follow",
		"subject":   subject,
		"createdAt": a.now().UTC().Format(time.RFC3339),
	}
	id, _, err := a.createRecord(ctx, sess, "app.bsky.graph.follow", record)
	if err != nil {
		return nil, err
	}
	return &adapter.DeliveryResult{Protocol: model.ProtocolATProto, ObjectID: id, Delivered: true}, nil
}

// React is unsupported: AT Protocol has no native emoji reactions.
func (a *Adapter) React(ctx context.Context, req adapter.ReactRequest) (*adapter.DeliveryResult, error) {
	return nil, &adapter.CapabilityError{
		Protocol: model.ProtocolATProto, Capability: adapter.CapEmojiReaction,
		Reason: "AT Protocol has no native emoji reactions",
	}
}

// Delete removes a record from the actor's repository via deleteRecord.
func (a *Adapter) Delete(ctx context.Context, req adapter.DeleteRequest) (*adapter.DeliveryResult, error) {
	sess, err := a.sessionFor(req.Actor.LocalAccountID)
	if err != nil {
		return nil, err
	}
	collection, rkey, err := parseATURI(req.Target.Identifier)
	if err != nil {
		return nil, err
	}
	a.mu.RLock()
	did := sess.DID
	a.mu.RUnlock()
	if _, err := a.pdsRequest(ctx, sess, http.MethodPost, "/xrpc/com.atproto.repo.deleteRecord",
		map[string]any{"repo": did, "collection": collection, "rkey": rkey}); err != nil {
		return nil, err
	}
	return &adapter.DeliveryResult{Protocol: model.ProtocolATProto, ObjectID: req.Target.Identifier, Delivered: true}, nil
}
