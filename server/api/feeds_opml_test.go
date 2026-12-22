package api_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFeedsOPMLExportImport(t *testing.T) {
	h, st := newFeedsTestHandler(t)
	_, aliceToken, _ := registerAccount(t, h, "alice")
	bobID, bobToken, _ := registerAccount(t, h, "bob")

	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		title := "Feed A"
		if strings.HasSuffix(r.URL.Path, "b.xml") {
			title = "Feed B"
		}
		_, _ = io.WriteString(w, `<?xml version="1.0"?><rss version="2.0"><channel><title>`+title+`</title><link>https://remote.example/</link><item><guid>`+r.URL.Path+`</guid><title>Item</title><description>entry</description></item></channel></rss>`)
	}))
	defer remote.Close()
	feedA := remote.URL + "/a.xml"
	feedB := remote.URL + "/b.xml"

	// alice subscribes to A; bob subscribes to B.
	rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/feeds", map[string]any{"url": feedA}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("alice add feed: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/feeds", map[string]any{"url": feedB}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("bob add feed: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// alice's OPML contains only her own feed.
	rec = doRaw(t, h, http.MethodGet, "/api/v1/feeds/opml", "", nil, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("export OPML: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "opml") {
		t.Errorf("OPML content-type = %q", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "knotia-feeds.opml") {
		t.Errorf("OPML content-disposition = %q", cd)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `<opml version="2.0">`) || !strings.Contains(body, `xmlUrl="`+feedA+`"`) || !strings.Contains(body, `text="Feed A"`) {
		t.Errorf("OPML body unexpected: %s", body)
	}
	if strings.Contains(body, feedB) {
		t.Errorf("OPML leaked another account's feed: %s", body)
	}
	if rec := doRaw(t, h, http.MethodGet, "/api/v1/feeds/opml", "", nil, ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated export status=%d, want 401", rec.Code)
	}

	// bob imports an OPML containing A (new) and B (already subscribed) plus a
	// nested folder outline; raw XML body.
	opml := `<?xml version="1.0" encoding="UTF-8"?>
<opml version="2.0"><head><title>Subscriptions</title></head><body>
  <outline text="Tech">
    <outline text="Feed A" type="rss" xmlUrl="` + feedA + `" />
    <outline text="Feed B" type="rss" xmlUrl="` + feedB + `" />
  </outline>
</body></opml>`
	rec = doRaw(t, h, http.MethodPost, "/api/v1/feeds/opml", "text/x-opml", []byte(opml), bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("import OPML: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"imported":1`) || !strings.Contains(rec.Body.String(), `"skipped":1`) {
		t.Errorf("import OPML response = %s", rec.Body.String())
	}
	bobFeeds := 0
	for _, f := range st.ListFeeds() {
		if f.AccountID == bobID {
			bobFeeds++
		}
	}
	if bobFeeds != 2 {
		t.Errorf("bob feeds after import = %d, want 2", bobFeeds)
	}

	// JSON-wrapped OPML body is accepted too; invalid XML and empty bodies are 400.
	wrapped := `{"opml":"<opml version=\"2.0\"><body><outline xmlUrl=\"` + feedA + `\"/></body></opml>"}`
	rec = doRaw(t, h, http.MethodPost, "/api/v1/feeds/opml", "application/json", []byte(wrapped), aliceToken)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"skipped":1`) {
		t.Errorf("JSON wrapped OPML import: status=%d body=%s", rec.Code, rec.Body.String())
	}
	for _, bad := range []string{"", "<not-opml", "<opml><body><outline xmlUrl=\"\"/></body></opml>"} {
		rec = doRaw(t, h, http.MethodPost, "/api/v1/feeds/opml", "application/xml", []byte(bad), aliceToken)
		if bad == "<opml><body><outline xmlUrl=\"\"/></body></opml>" {
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"imported":0`) {
				t.Errorf("empty outline import: status=%d body=%s", rec.Code, rec.Body.String())
			}
			continue
		}
		if rec.Code != http.StatusBadRequest {
			t.Errorf("bad OPML %q status=%d, want 400", bad, rec.Code)
		}
	}
	rec = doRaw(t, h, http.MethodPost, "/api/v1/feeds/opml", "application/xml", []byte(opml), "")
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated import status=%d, want 401", rec.Code)
	}
}
