package api_test

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func TestPasskeyEndpoints(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	st := store.NewMemory()
	reg := adapter.NewRegistry()
	caps := interop.NewCapabilityManager(reg)
	resolver := interop.NewIdentityResolver(reg, "localhost")
	mapper := interop.NewObjectMapper(clock)
	router := interop.NewRouter(st, reg, caps, resolver, mapper, "localhost", clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := api.New(st, router, caps, resolver, "localhost", "*", logger, clock)
	if err := srv.EnablePasskeys("localhost", "KNOTIA", []string{"http://localhost"}); err != nil {
		t.Fatalf("EnablePasskeys: %v", err)
	}
	h := srv.Handler()

	aliceID, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	// Listing requires authentication.
	rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/auth/passkeys", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated list status=%d", rec.Code)
	}
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/auth/passkeys", nil, aliceToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 0 || out["enabled"] != true {
		t.Fatalf("list passkeys: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Registration begin returns WebAuthn options and a state token.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/passkeys/register/begin", map[string]any{}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("register begin: status=%d body=%s", rec.Code, rec.Body.String())
	}
	state, _ := out["state"].(string)
	options, _ := out["options"].(map[string]any)
	publicKey, _ := options["publicKey"].(map[string]any)
	rp, _ := publicKey["rp"].(map[string]any)
	if state == "" || publicKey == nil || publicKey["challenge"] == "" || rp["id"] != "localhost" {
		t.Fatalf("register begin response = %v", out)
	}

	// Malformed credential is rejected and the state is consumed.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/passkeys/register/finish", map[string]any{
		"state": state, "name": "My key", "credential": map[string]any{"id": "x"},
	}, aliceToken)
	if rec.Code != http.StatusBadRequest || errorCode(t, out) != "passkey_registration_failed" {
		t.Errorf("bad credential finish: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/passkeys/register/finish", map[string]any{
		"state": state, "credential": map[string]any{"id": "x"},
	}, aliceToken)
	if rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_passkey_state" {
		t.Errorf("reused state: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Login without passkeys fails generically.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/passkeys/login/begin", map[string]any{"username": "alice"})
	if rec.Code != http.StatusUnauthorized || errorCode(t, out) != "invalid_credentials" {
		t.Errorf("login begin without passkeys: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Inject a stored passkey, then login begin should return options.
	cred := webauthn.Credential{ID: []byte{1, 2, 3, 4}, PublicKey: []byte{4, 5, 6}, AttestationType: "none"}
	raw, _ := json.Marshal(cred)
	credID := base64.RawURLEncoding.EncodeToString(cred.ID)
	if err := st.AddPasskey(&model.Passkey{ID: credID, AccountID: aliceID, Name: "Test Key", Credential: raw, CreatedAt: now}); err != nil {
		t.Fatalf("AddPasskey: %v", err)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/auth/passkeys", nil, aliceToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Fatalf("list after add: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/passkeys/login/begin", map[string]any{"username": "alice"})
	if rec.Code != http.StatusOK {
		t.Fatalf("login begin: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if state, _ := out["state"].(string); state == "" || out["options"] == nil {
		t.Errorf("login begin response = %v", out)
	}

	// Deleting someone else's passkey fails; the owner can delete it.
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/auth/passkeys/"+credID, nil, bobToken)
	if rec.Code != http.StatusNotFound {
		t.Errorf("delete other's passkey status=%d, want 404", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/auth/passkeys/"+credID, nil, aliceToken)
	if rec.Code != http.StatusNoContent {
		t.Errorf("delete own passkey status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/auth/passkeys", nil, aliceToken)
	if out["count"].(float64) != 0 {
		t.Errorf("passkeys after delete = %v", out["count"])
	}
}
