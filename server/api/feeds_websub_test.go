package api_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	feedsadapter "github.com/knotia-project/knotia/adapters/feeds"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	feedssvc "github.com/knotia-project/knotia/server/feeds"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/store"
)

func TestWebSubSubscriptionAndPush(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	st := store.NewMemory()
	reg := adapter.NewRegistry(feedsadapter.NewRSS(), feedsadapter.NewAtom())
	caps := interop.NewCapabilityManager(reg)
	resolver := interop.NewIdentityResolver(reg, "knotia.test")
	mapper := interop.NewObjectMapper(clock)
	router := interop.NewRouter(st, reg, caps, resolver, mapper, "knotia.test", clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	apiSrv := api.New(st, router, caps, resolver, "knotia.test", "*", logger, clock)
	feedSvc := feedssvc.NewService(st, clock, logger)
	feedSvc.SetAllowPrivate(true)
	apiSrv.SetFeeds(feedSvc)
	apiSrv.SetInstanceURL("https://knotia.test")
	h := apiSrv.Handler()
	web := httptest.NewServer(h)
	defer web.Close()
	feedSvc.SetInstanceURL(web.URL)

	_, aliceToken, _ := registerAccount(t, h, "alice")

	// Mock WebSub hub: on subscribe it performs the synchronous verification
	// callback against our server, then records the request.
	var mu sync.Mutex
	var subscribeForm url.Values
	var unsubscribeForm url.Values
	var hubURL string
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mode := r.Form.Get("hub.mode")
		mu.Lock()
		if mode == "unsubscribe" {
			unsubscribeForm = r.PostForm
			mu.Unlock()
			w.WriteHeader(http.StatusAccepted)
			return
		}
		subscribeForm = r.PostForm
		hubURL = "http://" + r.Host
		mu.Unlock()
		callback := r.Form.Get("hub.callback")
		topic := r.Form.Get("hub.topic")
		challenge := "verify-challenge-123"
		q := url.Values{
			"hub.mode":      {"subscribe"},
			"hub.topic":     {topic},
			"hub.challenge": {challenge},
		}
		resp, err := http.Get(callback + "?" + q.Encode())
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || string(body) != challenge {
			http.Error(w, "verification failed: "+string(body), http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer hub.Close()

	// Mock feed server with WebSub discovery links.
	feedServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = io.WriteString(w, `<?xml version="1.0"?>
<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom"><channel>
<title>Hub Feed</title><link>https://feed.example/</link>
<atom:link rel="self" href="http://`+r.Host+`/feed.xml" type="application/rss+xml" />
<atom:link rel="hub" href="`+hub.URL+`" />
<item><guid>hub-1</guid><title>First</title><description>first entry</description></item>
</channel></rss>`)
	}))
	defer feedServer.Close()

	// Add feed -> hub discovery -> subscribe -> synchronous verification.
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/feeds", map[string]any{"url": feedServer.URL + "/feed.xml"}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add feed: status=%d body=%s", rec.Code, rec.Body.String())
	}
	feed := out["feed"].(map[string]any)
	feedID := feed["id"].(string)
	if feed["websub_active"] != true || feed["hub_url"] != hub.URL {
		t.Errorf("feed websub fields = hub:%v active:%v", feed["hub_url"], feed["websub_active"])
	}
	mu.Lock()
	form := subscribeForm
	mu.Unlock()
	if form.Get("hub.mode") != "subscribe" || form.Get("hub.topic") != feedServer.URL+"/feed.xml" {
		t.Errorf("hub subscribe form = %v", form)
	}
	if !strings.HasPrefix(form.Get("hub.callback"), web.URL+"/api/v1/feeds/websub/callback/") || form.Get("hub.verify") != "sync" || form.Get("hub.secret") == "" {
		t.Errorf("hub subscribe params = %v", form)
	}
	sub := st.GetWebSubSubscription(feedID)
	if sub == nil || !sub.Verified || sub.Secret == "" || sub.CallbackToken == "" {
		t.Fatalf("stored subscription = %+v", sub)
	}

	// Direct verification errors.
	rec = doRaw(t, h, http.MethodGet, "/api/v1/feeds/websub/callback/unknown?hub.mode=subscribe&hub.topic=x&hub.challenge=c", "", nil, "")
	if rec.Code != http.StatusNotFound {
		t.Errorf("unknown token verify status=%d, want 404", rec.Code)
	}
	rec = doRaw(t, h, http.MethodGet, "/api/v1/feeds/websub/callback/"+sub.CallbackToken+"?hub.mode=subscribe&hub.topic=wrong&hub.challenge=c", "", nil, "")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("topic mismatch verify status=%d, want 400", rec.Code)
	}
	rec = doRaw(t, h, http.MethodGet, "/api/v1/feeds/websub/callback/"+sub.CallbackToken+"?hub.mode=bogus&hub.topic="+url.QueryEscape(sub.Topic)+"&hub.challenge=c", "", nil, "")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("bad mode verify status=%d, want 400", rec.Code)
	}
	// Valid verification echoes the challenge.
	rec = doRaw(t, h, http.MethodGet, "/api/v1/feeds/websub/callback/"+sub.CallbackToken+"?hub.mode=subscribe&hub.topic="+url.QueryEscape(sub.Topic)+"&hub.challenge=hello", "", nil, "")
	if rec.Code != http.StatusOK || rec.Body.String() != "hello" {
		t.Errorf("valid verify status=%d body=%q", rec.Code, rec.Body.String())
	}

	// Signed push notification ingests the new item without a GET.
	pushed := `<?xml version="1.0"?><rss version="2.0"><channel><title>Hub Feed</title><link>https://feed.example/</link>
<item><guid>hub-2</guid><title>Pushed</title><description>pushed entry</description></item></channel></rss>`
	sign := func(secret, body string) string {
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write([]byte(body))
		return "sha256=" + hex.EncodeToString(mac.Sum(nil))
	}
	// Bad signature is rejected.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/feeds/websub/callback/"+sub.CallbackToken, strings.NewReader(pushed))
	req.Header.Set("Content-Type", "application/rss+xml")
	req.Header.Set("X-Hub-Signature", "sha256=deadbeef")
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, req)
	if badRec.Code != http.StatusUnauthorized {
		t.Errorf("bad signature status=%d, want 401", badRec.Code)
	}
	// Correct signature succeeds and ingests the pushed item.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/feeds/websub/callback/"+sub.CallbackToken, strings.NewReader(pushed))
	req.Header.Set("Content-Type", "application/rss+xml")
	req.Header.Set("X-Hub-Signature", sign(sub.Secret, pushed))
	pushRec := httptest.NewRecorder()
	h.ServeHTTP(pushRec, req)
	if pushRec.Code != http.StatusNoContent {
		t.Fatalf("valid push status=%d body=%s", pushRec.Code, pushRec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/feeds/items", nil)
	if !containsAny(mustJSON(out["posts"]), "pushed entry") {
		t.Errorf("pushed item not ingested: %s", rec.Body.String())
	}
	subAfter := st.GetWebSubSubscription(feedID)
	if subAfter == nil || subAfter.LastPushAt == nil || !subAfter.Verified {
		t.Errorf("subscription after push = %+v", subAfter)
	}
	if updatedFeed, err := st.GetFeed(feedID); err != nil || !updatedFeed.WebSubActive {
		t.Errorf("feed websub_active after push = %+v err=%v", updatedFeed, err)
	}
	// Unknown callback token push is 404.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/feeds/websub/callback/nope", strings.NewReader(pushed))
	req.Header.Set("X-Hub-Signature", sign(sub.Secret, pushed))
	unknownRec := httptest.NewRecorder()
	h.ServeHTTP(unknownRec, req)
	if unknownRec.Code != http.StatusNotFound {
		t.Errorf("unknown push token status=%d, want 404", unknownRec.Code)
	}

	// Deleting the feed sends unsubscribe and removes the subscription.
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/feeds/"+feedID, nil, aliceToken)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete feed status=%d body=%s", rec.Code, rec.Body.String())
	}
	mu.Lock()
	unsub := unsubscribeForm
	mu.Unlock()
	if unsub.Get("hub.mode") != "unsubscribe" || unsub.Get("hub.topic") != feedServer.URL+"/feed.xml" {
		t.Errorf("hub unsubscribe form = %v", unsub)
	}
	if st.GetWebSubSubscription(feedID) != nil {
		t.Errorf("subscription still stored after feed delete")
	}
	_ = hubURL
}
