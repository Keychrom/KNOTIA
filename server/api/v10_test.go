package api_test

import (
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/knp"
	"github.com/knotia-project/knotia/server/store"
)

type fakeKeyRotator struct {
	grace time.Duration
	res   *knp.RotationResult
}

func (f *fakeKeyRotator) RotateKey(grace time.Duration) (*knp.RotationResult, error) {
	f.grace = grace
	return f.res, nil
}

func TestAdminKNPKeyRotationAndRemoteEndpoints(t *testing.T) {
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
	rot := &fakeKeyRotator{res: &knp.RotationResult{
		KeyID:        "https://localhost/knp/v1/keys/main",
		PublicKey:    "NEWPUBLICKEYBASE64",
		PreviousKeys: 1,
		GraceUntil:   now.Add(7 * 24 * time.Hour),
	}}
	srv.SetKNPKeyRotator(rot)
	h := srv.Handler()

	_, adminToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	// Rotation requires admin; non-admins get 403, unauthenticated 401.
	rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/admin/knp/rotate-key", map[string]any{})
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated rotate status=%d, want 401", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/admin/knp/rotate-key", map[string]any{}, bobToken)
	if rec.Code != http.StatusForbidden {
		t.Errorf("non-admin rotate status=%d, want 403", rec.Code)
	}
	reauth := adminReauth(t, h, adminToken)
	rec, out := doAdminReauthJSON(t, h, http.MethodPost, "/api/v1/admin/knp/rotate-key", map[string]any{}, adminToken, reauth)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin rotate: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rotation := out["rotation"].(map[string]any)
	if rotation["publicKey"] != "NEWPUBLICKEYBASE64" || rotation["previous_keys"].(float64) != 1 || rotation["keyId"] == "" {
		t.Errorf("rotation response = %v", rotation)
	}
	if rot.grace != 7*24*time.Hour {
		t.Errorf("default grace = %v, want 7 days", rot.grace)
	}
	rec, _ = doAdminReauthJSON(t, h, http.MethodPost, "/api/v1/admin/knp/rotate-key", map[string]any{"grace_seconds": 3600}, adminToken, reauth)
	if rec.Code != http.StatusOK || rot.grace != time.Hour {
		t.Errorf("grace rotation: status=%d grace=%v", rec.Code, rot.grace)
	}
	for _, bad := range []int{30, -1, 91 * 24 * 3600} {
		rec, _ = doAdminReauthJSON(t, h, http.MethodPost, "/api/v1/admin/knp/rotate-key", map[string]any{"grace_seconds": bad}, adminToken, reauth)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("grace_seconds=%d status=%d, want 400", bad, rec.Code)
		}
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/audit", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("audit status=%d", rec.Code)
	}
	foundAudit := false
	for _, raw := range out["entries"].([]any) {
		if raw.(map[string]any)["action"] == "knp.key.rotate" {
			foundAudit = true
		}
	}
	if !foundAudit {
		t.Errorf("audit log missing knp.key.rotate")
	}

	// Remote profile / post on-demand endpoints require auth and valid params.
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/remote/profile?identifier=%40alice%40example.com", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated remote profile status=%d, want 401", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/remote/profile", nil, adminToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("remote profile missing identifier status=%d, want 400", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/remote/post?protocol=nope&id=x", nil, adminToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("remote post bad protocol status=%d, want 400", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/remote/post?protocol=knotia&id=x", nil, adminToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("remote post missing domain status=%d, want 400", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/remote/post?protocol=matrix&id=x", nil, adminToken)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("remote post unregistered protocol status=%d, want 422", rec.Code)
	}
}
