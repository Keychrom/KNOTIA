package api_test

import (
	"net/http"
	"testing"

	"github.com/knotia-project/knotia/server/release"
)

func TestUpdatesAPI(t *testing.T) {
	h, _ := newTestHandler(t)

	// Public endpoint: no authentication required.
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/updates", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/updates status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["version"] != release.CurrentVersion {
		t.Errorf("version = %v, want %s", out["version"], release.CurrentVersion)
	}
	updates, ok := out["updates"].([]any)
	if !ok || len(updates) == 0 {
		t.Fatalf("updates missing or empty: %v", out["updates"])
	}
	if out["count"].(float64) != float64(len(updates)) {
		t.Errorf("count = %v, want %d", out["count"], len(updates))
	}
	first := updates[0].(map[string]any)
	if first["version"] != release.CurrentVersion {
		t.Errorf("first update version = %v, want %s", first["version"], release.CurrentVersion)
	}
	latest, ok := out["latest"].(map[string]any)
	if !ok || latest["version"] != release.CurrentVersion {
		t.Errorf("latest = %v, want version %s", out["latest"], release.CurrentVersion)
	}
	sections, ok := first["sections"].([]any)
	if !ok || len(sections) == 0 {
		t.Errorf("first update has no sections: %v", first)
	}

	// Dedicated release page endpoint.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/updates/"+release.CurrentVersion, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/updates/%s status=%d body=%s", release.CurrentVersion, rec.Code, rec.Body.String())
	}
	if out["version"] != release.CurrentVersion || out["title"] == "" {
		t.Errorf("release detail = %v", out)
	}
	if _, ok := out["sections"].([]any); !ok {
		t.Errorf("release detail missing sections: %v", out)
	}

	// Unknown version returns a JSON 404.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/updates/99.99.99", nil)
	if rec.Code != http.StatusNotFound || errorCode(t, out) != "not_found" {
		t.Errorf("unknown release: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Health and capability responses advertise the running version.
	_, health := doJSON(t, h, http.MethodGet, "/healthz", nil)
	if health["version"] != release.CurrentVersion {
		t.Errorf("health version = %v, want %s", health["version"], release.CurrentVersion)
	}
	_, caps := doJSON(t, h, http.MethodGet, "/api/v1/capabilities", nil)
	if caps["version"] != release.CurrentVersion {
		t.Errorf("capabilities version = %v, want %s", caps["version"], release.CurrentVersion)
	}
}
