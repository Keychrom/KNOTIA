package atproto

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
)

// ATProtoOAuthScope grants the PDS record access needed for posting, replying,
// liking, reposting and following through the standard app.bsky lexicons.
const ATProtoOAuthScope = "atproto transition:generic"

const (
	oauthFlowTTL     = 10 * time.Minute
	oauthHTTPTimeout = 15 * time.Second
	oauthMaxAttempts = 3
)

type oauthFlow struct {
	AccountID     string
	DID           string
	Handle        string
	PDS           string
	ClientID      string
	RedirectURI   string
	CodeVerifier  string
	DPoPKey       *ecdsa.PrivateKey
	TokenEndpoint string
	Authorization string
	Issuer        string
	ExpiresAt     time.Time
}

type oauthProtectedResource struct {
	AuthorizationServers []string `json:"authorization_servers"`
}

type oauthServerMetadata struct {
	Issuer                             string `json:"issuer"`
	AuthorizationEndpoint              string `json:"authorization_endpoint"`
	TokenEndpoint                      string `json:"token_endpoint"`
	PushedAuthorizationRequestEndpoint string `json:"pushed_authorization_request_endpoint"`
}

type oauthTokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	Scope        string `json:"scope"`
	Sub          string `json:"sub"`
	ExpiresIn    int64  `json:"expires_in"`
}

// StartOAuth begins the AT Protocol OAuth (public client, DPoP + PKCE + PAR)
// flow for a handle or DID. It returns the authorization URL to open in the
// user's browser and the one-time state bound to accountID.
func (a *Adapter) StartOAuth(ctx context.Context, accountID, identifier, clientID, redirectURI string) (authorizeURL, state string, err error) {
	accountID = strings.TrimSpace(accountID)
	identifier = strings.TrimPrefix(strings.TrimSpace(identifier), "@")
	clientID = strings.TrimSpace(clientID)
	redirectURI = strings.TrimSpace(redirectURI)
	if accountID == "" || identifier == "" || clientID == "" || redirectURI == "" {
		return "", "", fmt.Errorf("%w: account, identifier, client_id and redirect_uri are required", adapter.ErrInvalidInput)
	}
	did, handle, pds, err := a.resolveIdentity(ctx, identifier)
	if err != nil {
		return "", "", err
	}
	meta, err := a.fetchOAuthServerMetadata(ctx, pds)
	if err != nil {
		return "", "", err
	}
	state, err = randomURLToken(32)
	if err != nil {
		return "", "", err
	}
	verifier, err := randomURLToken(64)
	if err != nil {
		return "", "", err
	}
	challenge := pkceChallenge(verifier)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", fmt.Errorf("atproto: generate DPoP key: %w", err)
	}
	loginHint := handle
	if loginHint == "" {
		loginHint = did
	}
	parForm := url.Values{
		"client_id":             {clientID},
		"response_type":         {"code"},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"state":                 {state},
		"redirect_uri":          {redirectURI},
		"scope":                 {ATProtoOAuthScope},
		"login_hint":            {loginHint},
	}
	status, body, _, err := a.dpopPostForm(ctx, meta.PushedAuthorizationRequestEndpoint, parForm, key)
	if err != nil {
		return "", "", err
	}
	if status < 200 || status >= 300 {
		return "", "", oauthResponseError("par", status, body)
	}
	var par oauthPushedAuthorizationResponse
	if err := json.Unmarshal(body, &par); err != nil {
		return "", "", fmt.Errorf("atproto: decode PAR response: %w", err)
	}
	if strings.TrimSpace(par.RequestURI) == "" {
		return "", "", fmt.Errorf("atproto: PAR response did not include request_uri")
	}
	authURL, err := url.Parse(meta.AuthorizationEndpoint)
	if err != nil || authURL.Host == "" {
		return "", "", fmt.Errorf("atproto: invalid authorization endpoint %q", meta.AuthorizationEndpoint)
	}
	q := authURL.Query()
	q.Set("client_id", clientID)
	q.Set("request_uri", par.RequestURI)
	authURL.RawQuery = q.Encode()

	flow := &oauthFlow{
		AccountID:     accountID,
		DID:           did,
		Handle:        handle,
		PDS:           pds,
		ClientID:      clientID,
		RedirectURI:   redirectURI,
		CodeVerifier:  verifier,
		DPoPKey:       key,
		TokenEndpoint: meta.TokenEndpoint,
		Authorization: meta.AuthorizationEndpoint,
		Issuer:        meta.Issuer,
		ExpiresAt:     time.Now().Add(oauthFlowTTL),
	}
	a.oauthMu.Lock()
	if a.oauthFlows == nil {
		a.oauthFlows = make(map[string]*oauthFlow)
	}
	now := time.Now()
	for k, f := range a.oauthFlows {
		if f == nil || now.After(f.ExpiresAt) {
			delete(a.oauthFlows, k)
		}
	}
	a.oauthFlows[state] = flow
	a.oauthMu.Unlock()
	return authURL.String(), state, nil
}

type oauthPushedAuthorizationResponse struct {
	RequestURI string `json:"request_uri"`
	ExpiresIn  int64  `json:"expires_in"`
}

// FinishOAuth completes the one-time authorization code flow. The returned
// accountID identifies the KNOTIA account that started the flow.
func (a *Adapter) FinishOAuth(ctx context.Context, state, code, iss string) (accountID, did, handle, pds string, err error) {
	state = strings.TrimSpace(state)
	code = strings.TrimSpace(code)
	a.oauthMu.Lock()
	flow := a.oauthFlows[state]
	delete(a.oauthFlows, state)
	a.oauthMu.Unlock()
	if flow == nil || time.Now().After(flow.ExpiresAt) {
		return "", "", "", "", fmt.Errorf("%w: OAuth state is invalid or expired", adapter.ErrInvalidInput)
	}
	if code == "" {
		return "", "", "", "", fmt.Errorf("%w: authorization code is required", adapter.ErrInvalidInput)
	}
	if iss != "" && flow.Issuer != "" && !sameIssuer(iss, flow.Issuer) {
		return "", "", "", "", fmt.Errorf("%w: authorization server issuer mismatch", adapter.ErrUnauthorized)
	}
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {flow.RedirectURI},
		"client_id":     {flow.ClientID},
		"code_verifier": {flow.CodeVerifier},
	}
	status, body, _, err := a.dpopPostForm(ctx, flow.TokenEndpoint, form, flow.DPoPKey)
	if err != nil {
		return "", "", "", "", err
	}
	if status < 200 || status >= 300 {
		return "", "", "", "", oauthResponseError("token exchange", status, body)
	}
	var tok oauthTokenResponse
	if err := json.Unmarshal(body, &tok); err != nil {
		return "", "", "", "", fmt.Errorf("atproto: decode token response: %w", err)
	}
	if tok.AccessToken == "" {
		return "", "", "", "", fmt.Errorf("atproto: token response did not include access_token")
	}
	if tok.TokenType != "" && !strings.EqualFold(tok.TokenType, "DPoP") {
		return "", "", "", "", fmt.Errorf("atproto: unexpected token_type %q", tok.TokenType)
	}
	if !strings.EqualFold(tok.Sub, flow.DID) {
		return "", "", "", "", fmt.Errorf("%w: token subject does not match resolved DID", adapter.ErrUnauthorized)
	}
	if !scopeHas(tok.Scope, "atproto") {
		return "", "", "", "", fmt.Errorf("%w: token response is missing the atproto scope", adapter.ErrUnauthorized)
	}
	expiresAt := time.Time{}
	if tok.ExpiresIn > 0 {
		expiresAt = time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second)
	}
	sess := &pdsSession{
		AccountID:     flow.AccountID,
		DID:           flow.DID,
		Handle:        flow.Handle,
		PDS:           flow.PDS,
		AccessJWT:     tok.AccessToken,
		RefreshJWT:    tok.RefreshToken,
		AuthMethod:    "oauth",
		OAuth:         true,
		DPoPKey:       flow.DPoPKey,
		TokenExpiry:   expiresAt,
		TokenEndpoint: flow.TokenEndpoint,
		OAuthClientID: flow.ClientID,
	}
	a.mu.Lock()
	a.sessions[flow.AccountID] = sess
	a.mu.Unlock()
	a.persistSession(sess)
	return flow.AccountID, flow.DID, flow.Handle, flow.PDS, nil
}

func (a *Adapter) fetchOAuthServerMetadata(ctx context.Context, pds string) (*oauthServerMetadata, error) {
	pds = strings.TrimRight(strings.TrimSpace(pds), "/")
	if pds == "" {
		return nil, fmt.Errorf("%w: missing PDS endpoint", adapter.ErrInvalidInput)
	}
	authServer := ""
	status, data, err := a.doJSON(ctx, http.MethodGet, pds+"/.well-known/oauth-protected-resource", nil, "")
	if err == nil && status >= 200 && status < 300 {
		var pr oauthProtectedResource
		if json.Unmarshal(data, &pr) == nil && len(pr.AuthorizationServers) > 0 {
			authServer = strings.TrimRight(strings.TrimSpace(pr.AuthorizationServers[0]), "/")
		}
	}
	if authServer == "" {
		authServer = pds
	}
	status, data, err = a.doJSON(ctx, http.MethodGet, authServer+"/.well-known/oauth-authorization-server", nil, "")
	if err != nil {
		return nil, fmt.Errorf("atproto: fetch OAuth server metadata: %w", err)
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("atproto: OAuth server metadata status %d: %s", status, strings.TrimSpace(string(data)))
	}
	var meta oauthServerMetadata
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil, fmt.Errorf("atproto: decode OAuth server metadata: %w", err)
	}
	if err := validateOAuthEndpoint(meta.AuthorizationEndpoint, "authorization_endpoint"); err != nil {
		return nil, err
	}
	if err := validateOAuthEndpoint(meta.TokenEndpoint, "token_endpoint"); err != nil {
		return nil, err
	}
	if err := validateOAuthEndpoint(meta.PushedAuthorizationRequestEndpoint, "pushed_authorization_request_endpoint"); err != nil {
		return nil, err
	}
	if meta.Issuer == "" {
		meta.Issuer = authServer
	}
	return &meta, nil
}

func validateOAuthEndpoint(raw, name string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return fmt.Errorf("atproto: invalid OAuth %s %q", name, raw)
	}
	return nil
}

func randomURLToken(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("atproto: random token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func scopeHas(raw, want string) bool {
	for _, field := range strings.Fields(raw) {
		if field == want {
			return true
		}
	}
	return false
}

func sameIssuer(a, b string) bool {
	return strings.EqualFold(strings.TrimRight(strings.TrimSpace(a), "/"), strings.TrimRight(strings.TrimSpace(b), "/"))
}

func oauthResponseError(label string, status int, body []byte) error {
	var e struct {
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
		Message          string `json:"message"`
	}
	_ = json.Unmarshal(body, &e)
	msg := strings.TrimSpace(e.ErrorDescription)
	if msg == "" {
		msg = strings.TrimSpace(e.Message)
	}
	if msg == "" {
		msg = strings.TrimSpace(e.Error)
	}
	if msg == "" {
		msg = strings.TrimSpace(string(body))
	}
	if e.Error != "" && e.Error != msg {
		msg = e.Error + ": " + msg
	}
	return fmt.Errorf("atproto: %s failed (status %d): %s", label, status, msg)
}

// dpopPostForm sends a form-encoded POST with a DPoP proof, retrying once or
// twice when the authorization server requires a fresh DPoP nonce.
func (a *Adapter) dpopPostForm(ctx context.Context, endpoint string, form url.Values, key *ecdsa.PrivateKey) (int, []byte, http.Header, error) {
	nonce := ""
	var lastStatus int
	var lastBody []byte
	var lastHeader http.Header
	for attempt := 0; attempt < oauthMaxAttempts; attempt++ {
		proof, err := signDPoP(key, http.MethodPost, endpoint, nonce)
		if err != nil {
			return 0, nil, nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
		if err != nil {
			return 0, nil, nil, err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("User-Agent", a.userAgent)
		req.Header.Set("DPoP", proof)
		resp, err := a.client.Do(req)
		if err != nil {
			return 0, nil, nil, fmt.Errorf("atproto: POST %s: %w", endpoint, err)
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
		resp.Body.Close()
		if readErr != nil {
			return 0, nil, nil, fmt.Errorf("atproto: read response: %w", readErr)
		}
		lastStatus, lastBody, lastHeader = resp.StatusCode, data, resp.Header
		if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnauthorized {
			if next := strings.TrimSpace(resp.Header.Get("DPoP-Nonce")); next != "" && next != nonce {
				nonce = next
				continue
			}
		}
		return lastStatus, lastBody, lastHeader, nil
	}
	return lastStatus, lastBody, lastHeader, nil
}

func signDPoP(key *ecdsa.PrivateKey, method, endpoint, nonce string) (string, error) {
	if key == nil {
		return "", fmt.Errorf("atproto: missing DPoP key")
	}
	pub := key.PublicKey
	x := base64.RawURLEncoding.EncodeToString(pub.X.FillBytes(make([]byte, 32)))
	y := base64.RawURLEncoding.EncodeToString(pub.Y.FillBytes(make([]byte, 32)))
	header := map[string]any{
		"typ": "dpop+jwt",
		"alg": "ES256",
		"jwk": map[string]any{
			"kty": "EC",
			"crv": "P-256",
			"x":   x,
			"y":   y,
		},
	}
	jti, err := randomURLToken(16)
	if err != nil {
		return "", err
	}
	claims := map[string]any{
		"jti": jti,
		"htm": strings.ToUpper(method),
		"htu": dpopHTU(endpoint),
		"iat": time.Now().Unix(),
	}
	if nonce != "" {
		claims["nonce"] = nonce
	}
	headerJSON, err := json.Marshal(header)
	if err != nil {
		return "", err
	}
	claimsJSON, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	signingInput := base64.RawURLEncoding.EncodeToString(headerJSON) + "." + base64.RawURLEncoding.EncodeToString(claimsJSON)
	digest := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, key, digest[:])
	if err != nil {
		return "", fmt.Errorf("atproto: sign DPoP proof: %w", err)
	}
	order := key.Curve.Params().N
	half := new(big.Int).Rsh(order, 1)
	if s.Cmp(half) > 0 {
		s = new(big.Int).Sub(order, s)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func dpopHTU(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err != nil {
		return endpoint
	}
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

func (a *Adapter) doJSONDPoP(ctx context.Context, method, endpoint string, body any, accessToken string, key *ecdsa.PrivateKey, nonce string) (int, []byte, http.Header, error) {
	var reader io.Reader
	contentType := "application/json"
	if body != nil {
		if raw, ok := body.(rawHTTPBody); ok {
			reader = bytes.NewReader(raw.Data)
			contentType = raw.ContentType
		} else {
			raw, err := json.Marshal(body)
			if err != nil {
				return 0, nil, nil, err
			}
			reader = bytes.NewReader(raw)
		}
	}
	proof, err := signDPoP(key, method, endpoint, nonce)
	if err != nil {
		return 0, nil, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return 0, nil, nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", a.userAgent)
	if body != nil {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Authorization", "DPoP "+accessToken)
	req.Header.Set("DPoP", proof)
	resp, err := a.client.Do(req)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("atproto: %s %s: %w", method, endpoint, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return resp.StatusCode, nil, resp.Header, fmt.Errorf("atproto: read response: %w", err)
	}
	return resp.StatusCode, data, resp.Header, nil
}

func (a *Adapter) refreshOAuthSession(ctx context.Context, sess *pdsSession) error {
	a.mu.RLock()
	key := sess.DPoPKey
	endpoint := sess.TokenEndpoint
	refresh := sess.RefreshJWT
	clientID := sess.OAuthClientID
	a.mu.RUnlock()
	if key == nil || endpoint == "" || refresh == "" {
		return fmt.Errorf("%w: OAuth session has no refresh token", adapter.ErrUnauthorized)
	}
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refresh},
		"client_id":     {clientID},
	}
	status, body, _, err := a.dpopPostForm(ctx, endpoint, form, key)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("%w: %v", adapter.ErrUnauthorized, oauthResponseError("token refresh", status, body))
	}
	var tok oauthTokenResponse
	if err := json.Unmarshal(body, &tok); err != nil {
		return fmt.Errorf("atproto: decode refresh response: %w", err)
	}
	if tok.AccessToken == "" {
		return fmt.Errorf("%w: token refresh returned no access token", adapter.ErrUnauthorized)
	}
	a.mu.Lock()
	sess.AccessJWT = tok.AccessToken
	if tok.RefreshToken != "" {
		sess.RefreshJWT = tok.RefreshToken
	}
	if tok.ExpiresIn > 0 {
		sess.TokenExpiry = time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second)
	}
	a.mu.Unlock()
	a.persistSession(sess)
	return nil
}

func (a *Adapter) pdsRequestOAuth(ctx context.Context, sess *pdsSession, method, path string, body any) ([]byte, error) {
	a.mu.RLock()
	pds := sess.PDS
	a.mu.RUnlock()
	endpoint := pds + path
	refreshed := false
	nonce := ""
	for attempt := 0; attempt < 5; attempt++ {
		a.mu.RLock()
		access := sess.AccessJWT
		key := sess.DPoPKey
		if nonce == "" {
			nonce = sess.DPoPNonce
		}
		a.mu.RUnlock()
		if key == nil || access == "" {
			return nil, fmt.Errorf("%w: OAuth session is incomplete", adapter.ErrUnauthorized)
		}
		status, data, header, err := a.doJSONDPoP(ctx, method, endpoint, body, access, key, nonce)
		if err != nil {
			return nil, err
		}
		if next := strings.TrimSpace(header.Get("DPoP-Nonce")); next != "" && next != nonce {
			nonce = next
			a.mu.Lock()
			sess.DPoPNonce = next
			a.mu.Unlock()
			if status == http.StatusBadRequest || status == http.StatusUnauthorized {
				continue
			}
		}
		if status == http.StatusUnauthorized {
			if !refreshed {
				refreshed = true
				nonce = ""
				if rerr := a.refreshOAuthSession(ctx, sess); rerr != nil {
					if errors.Is(rerr, adapter.ErrUnauthorized) {
						a.DeleteSession(sess.AccountID)
					}
					return nil, fmt.Errorf("%w: %v", adapter.ErrUnauthorized, rerr)
				}
				continue
			}
			return nil, fmt.Errorf("%w: PDS rejected the session", adapter.ErrUnauthorized)
		}
		if status < 200 || status >= 300 {
			return nil, fmt.Errorf("atproto: %s %s: status %d: %s", method, path, status, strings.TrimSpace(string(data)))
		}
		return data, nil
	}
	return nil, fmt.Errorf("%w: PDS request failed after DPoP retries", adapter.ErrUnauthorized)
}
