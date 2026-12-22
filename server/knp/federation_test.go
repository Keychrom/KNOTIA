package knp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/knp"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

type testInstance struct {
	domain  string
	url     string
	handler http.Handler
	store   *store.Memory
	router  *interop.Router
	knp     *knp.Service
	now     time.Time
}

func newTestInstance(t *testing.T) *testInstance {
	t.Helper()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	var handler http.Handler
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if handler == nil {
			http.NotFound(w, r)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	srv.Start()
	t.Cleanup(srv.Close)

	domain := strings.TrimPrefix(srv.URL, "http://")
	st := store.NewMemory()
	reg := adapter.NewRegistry()
	caps := interop.NewCapabilityManager(reg)
	resolver := interop.NewIdentityResolver(reg, domain)
	mapper := interop.NewObjectMapper(clock)
	router := interop.NewRouter(st, reg, caps, resolver, mapper, domain, clock)

	key, err := knp.NewKey(srv.URL + "/knp/v1/keys/main")
	if err != nil {
		t.Fatalf("NewKey: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	service := knp.NewService(st, key, domain, srv.URL, clock, logger)
	router.SetNativeFederation(service)

	apiSrv := api.New(st, router, caps, resolver, domain, "*", logger, clock)
	apiSrv.SetKNP(service)
	apiSrv.SetKNPKeyRotator(service)
	apiSrv.SetKNPObjectFetcher(service)
	handler = apiSrv.Handler()

	return &testInstance{
		domain:  domain,
		url:     srv.URL,
		handler: handler,
		store:   st,
		router:  router,
		knp:     service,
		now:     now,
	}
}

func wireTestResolvers(instances ...*testInstance) {
	for _, i := range instances {
		table := make(map[string]string, len(instances))
		for _, j := range instances {
			table[strings.ToLower(j.domain)] = j.url
		}
		i.knp.SetResolver(func(domain string) (string, error) {
			if base, ok := table[strings.ToLower(domain)]; ok {
				return base, nil
			}
			return "", fmt.Errorf("unknown test instance %q", domain)
		})
	}
}

func callJSON(t *testing.T, h http.Handler, method, path string, body any, token ...string) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if len(token) > 0 && token[0] != "" {
		req.Header.Set("Authorization", "Bearer "+token[0])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	if rec.Body.Len() > 0 {
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
	}
	return rec.Code, out
}

func TestKNPDiscoveryAndInboxAuthentication(t *testing.T) {
	a := newTestInstance(t)

	resp, err := http.Get(a.url + "/.well-known/knotia")
	if err != nil {
		t.Fatalf("discovery GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("discovery status = %d", resp.StatusCode)
	}
	var disc knp.Discovery
	if err := json.NewDecoder(resp.Body).Decode(&disc); err != nil {
		t.Fatalf("decode discovery: %v", err)
	}
	if disc.Knotia != knp.ProtocolVersion {
		t.Errorf("knotia = %q, want %q", disc.Knotia, knp.ProtocolVersion)
	}
	if disc.Instance != a.url || disc.Domain != a.domain {
		t.Errorf("instance=%q domain=%q, want %q / %q", disc.Instance, disc.Domain, a.url, a.domain)
	}
	if disc.Inbox != a.url+"/knp/v1/inbox" {
		t.Errorf("inbox = %q", disc.Inbox)
	}
	if disc.PublicKey == "" || disc.KeyID == "" {
		t.Errorf("discovery missing key fields: %+v", disc)
	}
	if len(disc.Capabilities) == 0 {
		t.Errorf("discovery has no capabilities")
	}

	keyResp, err := http.Get(disc.KeyID)
	if err != nil {
		t.Fatalf("key GET: %v", err)
	}
	defer keyResp.Body.Close()
	var keyDoc knp.KeyDocument
	if err := json.NewDecoder(keyResp.Body).Decode(&keyDoc); err != nil {
		t.Fatalf("decode key: %v", err)
	}
	if keyDoc.PublicKey != disc.PublicKey || keyDoc.Algorithm != knp.SignatureAlgorithm {
		t.Errorf("key document = %+v, discovery public key = %q", keyDoc, disc.PublicKey)
	}

	// Unsigned inbox requests must be rejected.
	req, err := http.NewRequest(http.MethodPost, disc.Inbox, strings.NewReader(`{"id":"urn:knotia:activity:1","type":"Create","actor":"urn:knotia:user:x"}`))
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	unsignedResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("unsigned inbox POST: %v", err)
	}
	defer unsignedResp.Body.Close()
	if unsignedResp.StatusCode != http.StatusUnauthorized {
		t.Errorf("unsigned inbox status = %d, want 401", unsignedResp.StatusCode)
	}
}

func TestKNPFederationBetweenTwoInstances(t *testing.T) {
	a := newTestInstance(t)
	b := newTestInstance(t)
	wireTestResolvers(a, b)
	ctx := context.Background()

	// Accounts.
	status, alice := callJSON(t, a.handler, http.MethodPost, "/api/v1/accounts", map[string]any{
		"username": "alice", "display_name": "Alice", "password": "alice-password",
	})
	if status != http.StatusCreated {
		t.Fatalf("create alice: status=%d body=%v", status, alice)
	}
	aliceAccount := alice["account"].(map[string]any)
	aliceID := aliceAccount["id"].(string)
	aliceToken := alice["token"].(string)
	status, bob := callJSON(t, b.handler, http.MethodPost, "/api/v1/accounts", map[string]any{
		"username": "bob", "display_name": "Bob", "password": "bob-password1",
	})
	if status != http.StatusCreated {
		t.Fatalf("create bob: status=%d body=%v", status, bob)
	}
	bobAccount := bob["account"].(map[string]any)
	bobID := bobAccount["id"].(string)
	bobToken := bob["token"].(string)

	// Public objects are served over KNP; non-public posts are not.
	status, created := callJSON(t, a.handler, http.MethodPost, "/api/v1/posts", map[string]any{
		"account_id": aliceID, "content": "public hello", "visibility": "public",
	}, aliceToken)
	if status != http.StatusCreated {
		t.Fatalf("create public post: status=%d body=%v", status, created)
	}
	publicID := created["post"].(map[string]any)["id"].(string)
	objResp, err := http.Get(a.url + "/knp/v1/objects/" + publicID)
	if err != nil {
		t.Fatalf("GET object: %v", err)
	}
	objResp.Body.Close()
	if objResp.StatusCode != http.StatusOK {
		t.Errorf("public object status = %d, want 200", objResp.StatusCode)
	}

	status, hidden := callJSON(t, a.handler, http.MethodPost, "/api/v1/posts", map[string]any{
		"account_id": aliceID, "content": "followers secret", "visibility": "followers",
	}, aliceToken)
	if status != http.StatusCreated {
		t.Fatalf("create followers post: status=%d body=%v", status, hidden)
	}
	hiddenID := hidden["post"].(map[string]any)["id"].(string)
	hiddenResp, err := http.Get(a.url + "/knp/v1/objects/" + hiddenID)
	if err != nil {
		t.Fatalf("GET hidden object: %v", err)
	}
	hiddenResp.Body.Close()
	if hiddenResp.StatusCode != http.StatusNotFound {
		t.Errorf("followers-only object status = %d, want 404", hiddenResp.StatusCode)
	}

	// Bob follows Alice across instances. A stores the follow and sends Accept.
	status, followRes := callJSON(t, b.handler, http.MethodPost, "/api/v1/follows", map[string]any{
		"account_id": bobID,
		"target":     "knotia:@alice@" + a.domain,
	}, bobToken)
	if status != http.StatusCreated {
		t.Fatalf("follow: status=%d body=%v", status, followRes)
	}
	followObj := followRes["follow"].(map[string]any)
	if followObj["followee"].(map[string]any)["id"] != aliceID {
		t.Errorf("followee = %v, want %s", followObj["followee"], aliceID)
	}
	followers := a.store.ListFollowers(aliceID)
	if len(followers) != 1 {
		t.Fatalf("A followers of alice = %d, want 1", len(followers))
	}
	if followers[0].Follower.ID != bobID || followers[0].Follower.Instance != b.domain {
		t.Errorf("follower = %+v", followers[0].Follower)
	}
	if followers[0].Follower.DisplayName != "Bob" {
		t.Errorf("remote follower profile not resolved: %+v", followers[0].Follower)
	}
	notifs := a.store.ListNotifications(aliceID)
	if len(notifs) != 1 || notifs[0].Type != model.NotificationFollow || notifs[0].Actor.ID != bobID {
		t.Errorf("A notifications after follow = %+v", notifs)
	}

	// Alice posts; the Create activity is delivered to B's inbox.
	status, created = callJSON(t, a.handler, http.MethodPost, "/api/v1/posts", map[string]any{
		"account_id": aliceID, "content": "Hello from instance A", "visibility": "public",
	}, aliceToken)
	if status != http.StatusCreated {
		t.Fatalf("alice post: status=%d body=%v", status, created)
	}
	post := created["post"].(map[string]any)
	postID := post["id"].(string)
	postDeliveries, _ := created["deliveries"].([]any)
	if len(postDeliveries) != 1 {
		t.Fatalf("post deliveries = %v, want 1 KNP delivery", created["deliveries"])
	}
	pd := postDeliveries[0].(map[string]any)
	if pd["protocol"] != "knotia" || pd["status"] != "delivered" || pd["target"] != b.domain {
		t.Errorf("KNP delivery = %v", pd)
	}

	bPost, err := b.store.GetPost(postID)
	if err != nil {
		t.Fatalf("B did not receive post: %v", err)
	}
	if bPost.Content != "Hello from instance A" {
		t.Errorf("B post content = %q", bPost.Content)
	}
	if bPost.Source.Protocol != model.ProtocolKnotia || bPost.Source.SourceInstance != a.domain {
		t.Errorf("B post source = %+v", bPost.Source)
	}
	if bPost.Author.ID != aliceID || bPost.Author.Instance != a.domain || bPost.Author.LocalAccountID != "" {
		t.Errorf("B post author = %+v", bPost.Author)
	}
	if bPost.Author.DisplayName != "Alice" || bPost.Author.Handle != "@alice@"+a.domain {
		t.Errorf("B post author profile = %+v", bPost.Author)
	}

	// Bob replies to Alice's remote post; A receives the reply and a notification.
	status, replyRes := callJSON(t, b.handler, http.MethodPost, "/api/v1/posts/"+postID+"/reply", map[string]any{
		"account_id": bobID, "content": "Hello back from B",
	}, bobToken)
	if status != http.StatusCreated {
		t.Fatalf("bob reply: status=%d body=%v", status, replyRes)
	}
	replyPost := replyRes["post"].(map[string]any)
	replyID := replyPost["id"].(string)
	replyDeliveries, _ := replyRes["deliveries"].([]any)
	if len(replyDeliveries) != 1 || replyDeliveries[0].(map[string]any)["status"] != "delivered" {
		t.Fatalf("reply deliveries = %v", replyRes["deliveries"])
	}
	aReply, err := a.store.GetPost(replyID)
	if err != nil {
		t.Fatalf("A did not receive reply: %v", err)
	}
	if aReply.InReplyTo != postID || aReply.Author.ID != bobID || aReply.Source.SourceInstance != b.domain {
		t.Errorf("A reply = %+v", aReply)
	}
	if aReply.Author.DisplayName != "Bob" {
		t.Errorf("A reply author = %+v", aReply.Author)
	}

	// Bob likes, reacts to and reposts Alice's post.
	steps := []struct {
		name string
		path string
		body map[string]any
	}{
		{"like", "/api/v1/posts/" + postID + "/like", map[string]any{"account_id": bobID}},
		{"react", "/api/v1/posts/" + postID + "/react", map[string]any{"account_id": bobID, "emoji": "🔥"}},
		{"repost", "/api/v1/posts/" + postID + "/repost", map[string]any{"account_id": bobID}},
	}
	for _, step := range steps {
		status, res := callJSON(t, b.handler, http.MethodPost, step.path, step.body, bobToken)
		if status != http.StatusOK {
			t.Fatalf("%s: status=%d body=%v", step.name, status, res)
		}
		d, _ := res["delivery"].(map[string]any)
		if d == nil || d["status"] != "delivered" || d["protocol"] != "knotia" {
			t.Fatalf("%s: delivery = %v", step.name, res["delivery"])
		}
	}
	summary := a.store.SummarizeReactions(postID)
	if summary.Likes != 1 || summary.Reposts != 1 || summary.Emojis["🔥"] != 1 {
		t.Errorf("A reaction summary = %+v", summary)
	}
	notifs = a.store.ListNotifications(aliceID)
	if len(notifs) != 5 {
		t.Errorf("A notifications = %d, want 5 (follow, reply, like, reaction, repost)", len(notifs))
	}

	// Update propagates from A to B.
	updateObj := *bPost
	updateObj.Content = "Hello from instance A (edited)"
	act, err := knp.NewActivity(knp.ActivityUpdate, aliceID, updateObj, []string{bobID}, a.now)
	if err != nil {
		t.Fatalf("NewActivity update: %v", err)
	}
	if err := a.knp.Client().SendActivity(ctx, b.domain, act); err != nil {
		t.Fatalf("send update: %v", err)
	}
	bEdited, err := b.store.GetPost(postID)
	if err != nil {
		t.Fatalf("get edited post: %v", err)
	}
	if bEdited.Content != "Hello from instance A (edited)" || !bEdited.Edited {
		t.Errorf("B post after update = content %q edited=%v", bEdited.Content, bEdited.Edited)
	}

	// Delete propagates from A to B.
	status, delBody := callJSON(t, a.handler, http.MethodDelete, "/api/v1/posts/"+postID, map[string]any{"account_id": aliceID}, aliceToken)
	if status != http.StatusNoContent {
		t.Fatalf("delete: status=%d body=%v", status, delBody)
	}
	bDeleted, err := b.store.GetPost(postID)
	if err != nil {
		t.Fatalf("get deleted post: %v", err)
	}
	if !bDeleted.Deleted {
		t.Errorf("B copy was not marked deleted")
	}
	for _, p := range b.store.ListTimeline(50, "") {
		if p.ID == postID {
			t.Errorf("deleted post still present in B timeline")
		}
	}
}
