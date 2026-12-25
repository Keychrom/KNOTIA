package api_test

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/knotia-project/knotia/server/store"
)

func TestProfileLinks(t *testing.T) {
	h, st, _ := newTestServer(t)
	_, aliceToken, _ := registerAccount(t, h, "alice")
	bobID, bobToken, _ := registerAccount(t, h, "bob")

	// Trimmed labelled links are saved and returned on account views.
	rec, out := doJSON(t, h, http.MethodPatch, "/api/v1/accounts/me", map[string]any{
		"display_name": "Bob Links",
		"links": []map[string]any{
			{"label": " Website ", "url": " https://example.com "},
			{"label": "Blog", "url": "http://blog.example.org/path?x=1"},
			{"label": "", "url": ""},
		},
	}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("update profile links: %d %s", rec.Code, rec.Body.String())
	}
	links, _ := out["links"].([]any)
	if len(links) != 2 {
		t.Fatalf("links = %v", links)
	}
	first := links[0].(map[string]any)
	second := links[1].(map[string]any)
	if first["label"] != "Website" || first["url"] != "https://example.com" ||
		second["label"] != "Blog" || second["url"] != "http://blog.example.org/path?x=1" {
		t.Fatalf("normalized links = %v", links)
	}
	if out["display_name"] != "Bob Links" {
		t.Fatalf("display_name = %v", out["display_name"])
	}

	// Account views expose the links.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/accounts/"+bobID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get account: %d %s", rec.Code, rec.Body.String())
	}
	if got, _ := out["links"].([]any); len(got) != 2 {
		t.Fatalf("account links = %v", out["links"])
	}

	// Omitting links keeps existing links.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/accounts/me", map[string]any{"bio": "kept links"}, bobToken)
	if rec.Code != http.StatusOK || len(out["links"].([]any)) != 2 || out["bio"] != "kept links" {
		t.Fatalf("patch without links: %d %s", rec.Code, rec.Body.String())
	}

	// Invalid requests are rejected before any profile field is applied.
	invalidCases := []map[string]any{
		{"links": []map[string]any{{"label": "", "url": "https://x.example"}}},
		{"links": []map[string]any{{"label": "X", "url": ""}}},
		{"links": []map[string]any{{"label": "X", "url": "javascript:alert(1)"}}},
		{"links": []map[string]any{{"label": "X", "url": "ftp://example.com"}}},
		{"links": []map[string]any{{"label": "X", "url": "https://x.example"}, {"label": "Y", "url": "HTTPS://X.EXAMPLE"}}},
		{"links": []map[string]any{{"label": strings.Repeat("あ", 31), "url": "https://x.example"}}},
		{"links": []map[string]any{{"label": "X", "url": "https://x.example/" + strings.Repeat("a", 500)}}},
		{"links": []map[string]any{
			{"label": "1", "url": "https://one.example"}, {"label": "2", "url": "https://two.example"},
			{"label": "3", "url": "https://three.example"}, {"label": "4", "url": "https://four.example"},
			{"label": "5", "url": "https://five.example"}, {"label": "6", "url": "https://six.example"},
		}},
	}
	for i, body := range invalidCases {
		body["display_name"] = "Should Not Apply"
		rec, out := doJSON(t, h, http.MethodPatch, "/api/v1/accounts/me", body, bobToken)
		if rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
			t.Fatalf("invalid links case %d: %d %s", i, rec.Code, rec.Body.String())
		}
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/accounts/"+bobID, nil)
	if rec.Code != http.StatusOK || out["display_name"] != "Bob Links" || len(out["links"].([]any)) != 2 {
		t.Fatalf("profile changed after invalid update: %d %s", rec.Code, rec.Body.String())
	}

	// Export includes links and import restores them for another account.
	rec = doRaw(t, h, http.MethodGet, "/api/v1/accounts/me/export", "", nil, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("export: %d %s", rec.Code, rec.Body.String())
	}
	var exported struct {
		Account struct {
			Links []map[string]any `json:"links"`
		} `json:"account"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &exported); err != nil {
		t.Fatalf("decode export: %v", err)
	}
	if len(exported.Account.Links) != 2 {
		t.Fatalf("exported links = %v", exported.Account.Links)
	}
	_, carolToken, _ := registerAccount(t, h, "carol")
	rec = doRaw(t, h, http.MethodPost, "/api/v1/accounts/me/import", "application/json", rec.Body.Bytes(), carolToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("import: %d %s", rec.Code, rec.Body.String())
	}
	var imported struct {
		Account  map[string]any `json:"account"`
		Imported map[string]any `json:"imported"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &imported); err != nil {
		t.Fatalf("decode import: %v", err)
	}
	if got, _ := imported.Account["links"].([]any); len(got) != 2 || imported.Imported["profile"] != true {
		t.Fatalf("imported account links = %v imported=%v", imported.Account["links"], imported.Imported)
	}

	// Snapshot round-trip preserves links.
	path := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(path); err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded := store.NewMemory()
	if err := loaded.LoadFromFile(path); err != nil {
		t.Fatalf("load: %v", err)
	}
	reloaded, err := loaded.GetAccount(bobID)
	if err != nil || len(reloaded.Links) != 2 || reloaded.Links[0].Label != "Website" {
		t.Fatalf("reloaded links = %+v err=%v", reloaded, err)
	}

	// Clearing links works and anonymization removes them.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/accounts/me", map[string]any{"links": []map[string]any{}}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear links: %d %s", rec.Code, rec.Body.String())
	}
	if raw, ok := out["links"].([]any); ok && len(raw) != 0 {
		t.Fatalf("links after clear = %v", raw)
	}
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/accounts/me", map[string]any{"links": []map[string]any{{"label": "X", "url": "https://x.example"}}}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("re-add link: %d %s", rec.Code, rec.Body.String())
	}
	// Alice (admin, but not the last admin) anonymizes Bob directly via store.
	if _, err := st.AnonymizeAccount(bobID, reloaded.CreatedAt); err != nil {
		t.Fatalf("anonymize: %v", err)
	}
	cleared, err := st.GetAccount(bobID)
	if err != nil || len(cleared.Links) != 0 {
		t.Fatalf("anonymized account links = %+v err=%v", cleared, err)
	}
	_ = aliceToken
}
