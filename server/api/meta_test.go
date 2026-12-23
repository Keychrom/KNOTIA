package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestAPIMetaDocsAndOpenAPI(t *testing.T) {
	h, _ := newTestHandler(t)

	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/meta", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("meta status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["name"] != "KNOTIA" || out["api_version"] != "v1" || out["version"] == "" {
		t.Errorf("meta = %v", out)
	}
	links, _ := out["links"].(map[string]any)
	if links["docs"] != "/api/docs" || links["openapi"] != "/api/openapi.json" {
		t.Errorf("meta links = %v", links)
	}
	protocols := out["protocols"].([]any)
	if len(protocols) < 6 {
		t.Errorf("protocols = %v", protocols)
	}

	rec = doRaw(t, h, http.MethodGet, "/api/docs", "", nil, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("docs status=%d content-type=%q", rec.Code, rec.Header().Get("Content-Type"))
	}
	body := rec.Body.String()
	if !strings.Contains(body, "KNOTIA API Reference") || !strings.Contains(body, "/api/v1/posts/{id}/crossposts") || !strings.Contains(body, "Authorization: Bearer") {
		t.Errorf("docs body missing expected content")
	}

	rec = doRaw(t, h, http.MethodGet, "/api/openapi.json", "", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("openapi status=%d body=%s", rec.Code, rec.Body.String())
	}
	var spec struct {
		OpenAPI string                    `json:"openapi"`
		Info    map[string]any            `json:"info"`
		Paths   map[string]map[string]any `json:"paths"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &spec); err != nil {
		t.Fatalf("decode openapi: %v", err)
	}
	if spec.OpenAPI != "3.1.0" || spec.Info["title"] != "KNOTIA API" {
		t.Errorf("openapi header = %+v %+v", spec.OpenAPI, spec.Info)
	}
	if len(spec.Paths) < 40 {
		t.Errorf("openapi paths = %d, want >= 40", len(spec.Paths))
	}
	if _, ok := spec.Paths["/api/v1/posts/{id}/crossposts"]["post"]; !ok {
		t.Errorf("missing crossposts POST operation in openapi")
	}
	if _, ok := spec.Paths["/api/v1/timeline"]["get"]; !ok {
		t.Errorf("missing timeline GET operation in openapi")
	}
}
