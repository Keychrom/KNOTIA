package atproto_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/knotia-project/knotia/adapters/atproto"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
)

type mockOAuthATProto struct {
	server *httptest.Server

	mu             sync.Mutex
	parCalls       int
	tokenCalls     int
	refreshCalls   int
	createCalls    int
	uploadCalls    int
	lastRecordText string
	lastRecord     map[string]any
	uploadedTypes  []string
	uploadedSizes  []int
	expireNext     bool
	challenge      string
	redirectURI    string
	clientID       string
}

func newMockOAuthATProto(t *testing.T) *mockOAuthATProto {
	t.Helper()
	m := &mockOAuthATProto{}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		writeJSON := func(status int, v any) {
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(v)
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/xrpc/com.atproto.identity.resolveHandle":
			if r.URL.Query().Get("handle") == "alice.example" {
				writeJSON(http.StatusOK, map[string]any{"did": "did:plc:alice"})
				return
			}
			writeJSON(http.StatusBadRequest, map[string]any{"error": "InvalidRequest"})
		case r.Method == http.MethodGet && r.URL.Path == "/did:plc:alice":
			writeJSON(http.StatusOK, map[string]any{
				"id":          "did:plc:alice",
				"alsoKnownAs": []string{"at://alice.example"},
				"service": []map[string]string{{
					"id": "#atproto_pds", "type": "AtprotoPersonalDataServer", "serviceEndpoint": srv.URL,
				}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/.well-known/oauth-protected-resource":
			writeJSON(http.StatusOK, map[string]any{"authorization_servers": []string{srv.URL}})
		case r.Method == http.MethodGet && r.URL.Path == "/.well-known/oauth-authorization-server":
			writeJSON(http.StatusOK, map[string]any{
				"issuer":                                srv.URL,
				"authorization_endpoint":                srv.URL + "/oauth/authorize",
				"token_endpoint":                        srv.URL + "/oauth/token",
				"pushed_authorization_request_endpoint": srv.URL + "/oauth/par",
				"require_pushed_authorization_requests": true,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/oauth/par":
			m.mu.Lock()
			m.parCalls++
			m.mu.Unlock()
			if err := verifyDPoPRequest(r, srv.URL+"/oauth/par", "nonce-1"); err != nil {
				if err.Error() == "missing nonce" {
					w.Header().Set("DPoP-Nonce", "nonce-1")
					writeJSON(http.StatusBadRequest, map[string]any{"error": "use_dpop_nonce", "error_description": "nonce required"})
					return
				}
				writeJSON(http.StatusBadRequest, map[string]any{"error": "invalid_dpop_proof", "error_description": err.Error()})
				return
			}
			if err := r.ParseForm(); err != nil {
				writeJSON(http.StatusBadRequest, map[string]any{"error": "invalid_request"})
				return
			}
			form := r.PostForm
			if form.Get("client_id") == "" || form.Get("response_type") != "code" || form.Get("code_challenge_method") != "S256" || form.Get("state") == "" || !strings.Contains(form.Get("scope"), "atproto") || form.Get("login_hint") != "alice.example" {
				writeJSON(http.StatusBadRequest, map[string]any{"error": "invalid_request", "error_description": "bad PAR form"})
				return
			}
			m.mu.Lock()
			m.challenge = form.Get("code_challenge")
			m.redirectURI = form.Get("redirect_uri")
			m.clientID = form.Get("client_id")
			m.mu.Unlock()
			w.Header().Set("DPoP-Nonce", "nonce-1")
			writeJSON(http.StatusCreated, map[string]any{"request_uri": "urn:ietf:params:oauth:request_uri:par-1", "expires_in": 300})
		case r.Method == http.MethodPost && r.URL.Path == "/oauth/token":
			m.mu.Lock()
			m.tokenCalls++
			m.mu.Unlock()
			if err := verifyDPoPRequest(r, srv.URL+"/oauth/token", "nonce-1"); err != nil {
				if err.Error() == "missing nonce" {
					w.Header().Set("DPoP-Nonce", "nonce-1")
					writeJSON(http.StatusBadRequest, map[string]any{"error": "use_dpop_nonce"})
					return
				}
				writeJSON(http.StatusBadRequest, map[string]any{"error": "invalid_dpop_proof", "error_description": err.Error()})
				return
			}
			_ = r.ParseForm()
			form := r.PostForm
			m.mu.Lock()
			challenge, redirectURI, clientID := m.challenge, m.redirectURI, m.clientID
			m.mu.Unlock()
			switch form.Get("grant_type") {
			case "authorization_code":
				sum := sha256.Sum256([]byte(form.Get("code_verifier")))
				if form.Get("code") != "auth-code" || base64.RawURLEncoding.EncodeToString(sum[:]) != challenge || form.Get("redirect_uri") != redirectURI || form.Get("client_id") != clientID {
					writeJSON(http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "bad code or verifier"})
					return
				}
				writeJSON(http.StatusOK, map[string]any{
					"access_token": "access-oauth-1", "refresh_token": "refresh-oauth-1",
					"token_type": "DPoP", "scope": "atproto transition:generic", "sub": "did:plc:alice", "expires_in": 600,
				})
			case "refresh_token":
				m.mu.Lock()
				m.refreshCalls++
				m.mu.Unlock()
				if form.Get("refresh_token") != "refresh-oauth-1" || form.Get("client_id") != clientID {
					writeJSON(http.StatusBadRequest, map[string]any{"error": "invalid_grant"})
					return
				}
				writeJSON(http.StatusOK, map[string]any{
					"access_token": "access-oauth-2", "refresh_token": "refresh-oauth-2",
					"token_type": "DPoP", "scope": "atproto transition:generic", "sub": "did:plc:alice", "expires_in": 600,
				})
			default:
				writeJSON(http.StatusBadRequest, map[string]any{"error": "unsupported_grant_type"})
			}
		case r.Method == http.MethodPost && r.URL.Path == "/xrpc/com.atproto.server.createSession":
			var req struct {
				Identifier string `json:"identifier"`
				Password   string `json:"password"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if (req.Identifier == "alice.example" || req.Identifier == "did:plc:alice") && req.Password == "app-password" {
				writeJSON(http.StatusOK, map[string]any{"accessJwt": "password-access-1", "refreshJwt": "password-refresh-1", "handle": "alice.example", "did": "did:plc:alice"})
				return
			}
			writeJSON(http.StatusUnauthorized, map[string]any{"error": "AuthenticationRequired"})
		case r.Method == http.MethodGet && r.URL.Path == "/xrpc/app.bsky.feed.getPosts":
			uri := r.URL.Query().Get("uris")
			writeJSON(http.StatusOK, map[string]any{"posts": []map[string]any{{
				"uri": uri, "cid": "cid-quote", "record": map[string]any{"$type": "app.bsky.feed.post"},
			}}})
		case r.Method == http.MethodPost && r.URL.Path == "/xrpc/com.atproto.repo.uploadBlob":
			auth := r.Header.Get("Authorization")
			if auth != "Bearer password-access-1" {
				if err := verifyDPoPRequest(r, srv.URL+"/xrpc/com.atproto.repo.uploadBlob", "pds-nonce-1"); err != nil {
					if err.Error() == "missing nonce" {
						w.Header().Set("DPoP-Nonce", "pds-nonce-1")
						writeJSON(http.StatusUnauthorized, map[string]any{"error": "use_dpop_nonce"})
						return
					}
					writeJSON(http.StatusBadRequest, map[string]any{"error": "invalid_dpop_proof", "error_description": err.Error()})
					return
				}
			}
			if auth != "DPoP access-oauth-1" && auth != "DPoP access-oauth-2" && auth != "Bearer password-access-1" {
				writeJSON(http.StatusUnauthorized, map[string]any{"error": "bad token"})
				return
			}
			data, _ := io.ReadAll(r.Body)
			ct := r.Header.Get("Content-Type")
			m.mu.Lock()
			m.uploadCalls++
			idx := m.uploadCalls
			m.uploadedTypes = append(m.uploadedTypes, ct)
			m.uploadedSizes = append(m.uploadedSizes, len(data))
			m.mu.Unlock()
			writeJSON(http.StatusOK, map[string]any{"blob": map[string]any{
				"$type": "blob", "ref": map[string]any{"$link": fmt.Sprintf("bafyfake%d", idx)},
				"mimeType": ct, "size": len(data),
			}})
		case r.Method == http.MethodPost && r.URL.Path == "/xrpc/com.atproto.repo.createRecord":
			auth := r.Header.Get("Authorization")
			if auth != "Bearer password-access-1" {
				if err := verifyDPoPRequest(r, srv.URL+"/xrpc/com.atproto.repo.createRecord", "pds-nonce-1"); err != nil {
					if err.Error() == "missing nonce" {
						w.Header().Set("DPoP-Nonce", "pds-nonce-1")
						writeJSON(http.StatusUnauthorized, map[string]any{"error": "use_dpop_nonce"})
						return
					}
					writeJSON(http.StatusBadRequest, map[string]any{"error": "invalid_dpop_proof", "error_description": err.Error()})
					return
				}
			}
			m.mu.Lock()
			expire := m.expireNext
			if expire && auth == "DPoP access-oauth-1" {
				m.expireNext = false
				m.mu.Unlock()
				writeJSON(http.StatusUnauthorized, map[string]any{"error": "expired token"})
				return
			}
			m.mu.Unlock()
			if auth != "DPoP access-oauth-1" && auth != "DPoP access-oauth-2" && auth != "Bearer password-access-1" {
				writeJSON(http.StatusUnauthorized, map[string]any{"error": "bad token"})
				return
			}
			var req struct {
				Repo       string         `json:"repo"`
				Collection string         `json:"collection"`
				Record     map[string]any `json:"record"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			m.mu.Lock()
			m.createCalls++
			m.lastRecord = req.Record
			if text, ok := req.Record["text"].(string); ok {
				m.lastRecordText = text
			}
			m.mu.Unlock()
			writeJSON(http.StatusOK, map[string]any{"uri": "at://did:plc:alice/app.bsky.feed.post/rkey1", "cid": "cid1"})
		default:
			http.NotFound(w, r)
		}
	}))
	m.server = srv
	t.Cleanup(srv.Close)
	return m
}

// verifyDPoPRequest validates the DPoP JWT signature, method, URL and nonce.
func verifyDPoPRequest(r *http.Request, expectedHTU, expectedNonce string) error {
	proof := r.Header.Get("DPoP")
	if proof == "" {
		return errors.New("missing DPoP header")
	}
	parts := strings.Split(proof, ".")
	if len(parts) != 3 {
		return errors.New("malformed DPoP proof")
	}
	headerJSON, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return err
	}
	claimsJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return err
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(sig) != 64 {
		return errors.New("bad DPoP signature encoding")
	}
	var header struct {
		Typ string `json:"typ"`
		Alg string `json:"alg"`
		JWK struct {
			Kty string `json:"kty"`
			Crv string `json:"crv"`
			X   string `json:"x"`
			Y   string `json:"y"`
		} `json:"jwk"`
	}
	if err := json.Unmarshal(headerJSON, &header); err != nil {
		return err
	}
	if header.Typ != "dpop+jwt" || header.Alg != "ES256" || header.JWK.Kty != "EC" || header.JWK.Crv != "P-256" {
		return errors.New("bad DPoP header")
	}
	xBytes, err := base64.RawURLEncoding.DecodeString(header.JWK.X)
	if err != nil {
		return err
	}
	yBytes, err := base64.RawURLEncoding.DecodeString(header.JWK.Y)
	if err != nil {
		return err
	}
	pub := &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(xBytes), Y: new(big.Int).SetBytes(yBytes)}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	rInt := new(big.Int).SetBytes(sig[:32])
	sInt := new(big.Int).SetBytes(sig[32:])
	if !ecdsa.Verify(pub, digest[:], rInt, sInt) {
		return errors.New("invalid DPoP signature")
	}
	var claims map[string]any
	if err := json.Unmarshal(claimsJSON, &claims); err != nil {
		return err
	}
	if claims["htm"] != strings.ToUpper(r.Method) {
		return errors.New("DPoP htm mismatch")
	}
	if claims["htu"] != expectedHTU {
		return errors.New("DPoP htu mismatch")
	}
	if claims["jti"] == "" || claims["iat"] == nil {
		return errors.New("DPoP missing jti/iat")
	}
	nonce, _ := claims["nonce"].(string)
	if nonce == "" {
		return errors.New("missing nonce")
	}
	if nonce != expectedNonce {
		return errors.New("unexpected nonce")
	}
	return nil
}

func TestATProtoOAuthLoginAndWrites(t *testing.T) {
	mock := newMockOAuthATProto(t)
	a := atproto.NewWithOptions(mock.server.Client(), mock.server.URL)
	a.SetDirectoryURL(mock.server.URL)
	ctx := context.Background()
	const accountID = "urn:knotia:user:alice"
	const clientID = "https://knotia.example/api/v1/atproto/oauth/client-metadata.json"
	const redirectURI = "https://knotia.example/api/v1/atproto/oauth/callback"

	authURL, state, err := a.StartOAuth(ctx, accountID, "alice.example", clientID, redirectURI)
	if err != nil {
		t.Fatalf("StartOAuth: %v", err)
	}
	parsed, err := url.Parse(authURL)
	if err != nil {
		t.Fatalf("parse authorize URL: %v", err)
	}
	if parsed.Query().Get("client_id") != clientID || parsed.Query().Get("request_uri") != "urn:ietf:params:oauth:request_uri:par-1" {
		t.Errorf("authorize URL = %s", authURL)
	}
	if state == "" {
		t.Errorf("empty OAuth state")
	}
	if mock.parCalls < 2 {
		t.Errorf("PAR calls = %d, want nonce retry (>=2)", mock.parCalls)
	}

	// State is one-time and completes with DPoP + PKCE token exchange.
	gotAccount, did, handle, pds, err := a.FinishOAuth(ctx, state, "auth-code", mock.server.URL)
	if err != nil {
		t.Fatalf("FinishOAuth: %v", err)
	}
	if gotAccount != accountID || did != "did:plc:alice" || handle != "alice.example" || pds != mock.server.URL {
		t.Errorf("FinishOAuth = %q %q %q %q", gotAccount, did, handle, pds)
	}
	if mock.tokenCalls < 2 {
		t.Errorf("token calls = %d, want nonce retry (>=2)", mock.tokenCalls)
	}
	if _, _, _, _, err := a.FinishOAuth(ctx, state, "auth-code", mock.server.URL); !errors.Is(err, adapter.ErrInvalidInput) {
		t.Errorf("reused state err = %v, want ErrInvalidInput", err)
	}
	if sdid, shandle, spds, ok := a.SessionInfo(accountID); !ok || sdid != "did:plc:alice" || shandle != "alice.example" || spds != mock.server.URL {
		t.Errorf("SessionInfo = %q %q %q %v", sdid, shandle, spds, ok)
	}
	if method := a.SessionAuthMethod(accountID); method != "oauth" {
		t.Errorf("SessionAuthMethod = %q, want oauth", method)
	}

	actor := model.Author{Protocol: model.ProtocolKnotia, ID: accountID, LocalAccountID: accountID}
	if _, err := a.Publish(ctx, adapter.PublishRequest{Actor: actor, Content: "Hello OAuth", Visibility: model.VisibilityPublic}); err != nil {
		t.Fatalf("Publish with OAuth session: %v", err)
	}
	if mock.lastRecordText != "Hello OAuth" {
		t.Errorf("record text = %q", mock.lastRecordText)
	}

	// Expire the access token: the adapter refreshes with the rotating refresh
	// token and retries the DPoP-bound PDS request.
	mock.mu.Lock()
	mock.expireNext = true
	mock.mu.Unlock()
	if _, err := a.Publish(ctx, adapter.PublishRequest{Actor: actor, Content: "Hello again", Visibility: model.VisibilityPublic}); err != nil {
		t.Fatalf("Publish after access expiry: %v", err)
	}
	if mock.refreshCalls != 1 {
		t.Errorf("refresh calls = %d, want 1", mock.refreshCalls)
	}
	if mock.lastRecordText != "Hello again" {
		t.Errorf("record text after refresh = %q", mock.lastRecordText)
	}

	a.DeleteSession(accountID)
	if _, _, _, ok := a.SessionInfo(accountID); ok {
		t.Errorf("session still present after DeleteSession")
	}
	if method := a.SessionAuthMethod(accountID); method != "" {
		t.Errorf("SessionAuthMethod after delete = %q, want empty", method)
	}
}
