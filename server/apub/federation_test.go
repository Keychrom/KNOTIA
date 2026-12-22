package apub_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/apub"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

type staticKeyResolver map[string]string

func (s staticKeyResolver) ResolvePublicKey(ctx context.Context, keyID string) (string, error) {
	if pem, ok := s[keyID]; ok {
		return pem, nil
	}
	return "", errors.New("unknown key")
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

func rawJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	return json.RawMessage(mustJSON(t, v))
}

type remoteDelivery struct {
	Method string
	Host   string
	Path   string
	Header http.Header
	Body   []byte
}

type remoteAP struct {
	t          *testing.T
	server     *httptest.Server
	actorID    string
	privPEM    string
	pubPEM     string
	now        time.Time
	mu         sync.Mutex
	deliveries []remoteDelivery
}

func newRemoteAP(t *testing.T, now time.Time) *remoteAP {
	t.Helper()
	priv, pub, err := apub.GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair: %v", err)
	}
	r := &remoteAP{t: t, privPEM: priv, pubPEM: pub, now: now}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch {
		case req.Method == http.MethodGet && req.URL.Path == "/users/alice":
			w.Header().Set("Content-Type", "application/activity+json")
			_ = json.NewEncoder(w).Encode(apub.Actor{
				Context:           []any{apub.ASContext, apub.SecurityContext},
				ID:                r.actorID,
				Type:              "Person",
				PreferredUsername: "alice",
				Name:              "Alice",
				Inbox:             r.actorID + "/inbox",
				PublicKey: &apub.PublicKey{
					ID:           r.actorID + "#main-key",
					Owner:        r.actorID,
					PublicKeyPEM: r.pubPEM,
				},
			})
		case req.Method == http.MethodPost && req.URL.Path == "/users/alice/inbox":
			body, _ := io.ReadAll(req.Body)
			r.mu.Lock()
			r.deliveries = append(r.deliveries, remoteDelivery{
				Method: req.Method, Host: req.Host, Path: req.RequestURI,
				Header: req.Header.Clone(), Body: body,
			})
			r.mu.Unlock()
			w.WriteHeader(http.StatusAccepted)
		default:
			http.NotFound(w, req)
		}
	}))
	srv.Start()
	t.Cleanup(srv.Close)
	r.server = srv
	r.actorID = srv.URL + "/users/alice"
	return r
}

func (r *remoteAP) signAndPost(targetURL string, body []byte) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodPost, targetURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/activity+json")
	if err := apub.SignRequest(req, body, r.actorID+"#main-key", r.privPEM, r.now); err != nil {
		return nil, err
	}
	return r.server.Client().Do(req)
}

func (r *remoteAP) postActivity(t *testing.T, targetURL string, act apub.Activity) int {
	t.Helper()
	resp, err := r.signAndPost(targetURL, mustJSON(t, act))
	if err != nil {
		t.Fatalf("post activity: %v", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

func (r *remoteAP) allDeliveries() []remoteDelivery {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]remoteDelivery(nil), r.deliveries...)
}

func (r *remoteAP) deliveryCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.deliveries)
}

func verifyRecorded(t *testing.T, d remoteDelivery, keyID, pubPEM string, now time.Time) {
	t.Helper()
	req := httptest.NewRequest(d.Method, "http://"+d.Host+d.Path, bytes.NewReader(d.Body))
	for k, vals := range d.Header {
		for _, v := range vals {
			req.Header.Add(k, v)
		}
	}
	if err := apub.VerifyRequest(context.Background(), req, d.Body, staticKeyResolver{keyID: pubPEM}, now); err != nil {
		t.Fatalf("recorded delivery signature invalid: %v", err)
	}
}

type localEnv struct {
	url     string
	domain  string
	handler http.Handler
	store   *store.Memory
	apub    *apub.Service
	now     time.Time
}

func newLocalEnv(t *testing.T) *localEnv {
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
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	apubSvc := apub.NewService(st, srv.URL, domain, clock, logger)
	router.SetActivityPubFederation(apubSvc)
	apiSrv := api.New(st, router, caps, resolver, domain, "*", logger, clock)
	apiSrv.AddRoutes(apubSvc)
	handler = apiSrv.Handler()
	return &localEnv{url: srv.URL, domain: domain, handler: handler, store: st, apub: apubSvc, now: now}
}

func callJSON(t *testing.T, h http.Handler, method, path string, body any, token string) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(mustJSON(t, body))
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	if rec.Body.Len() > 0 {
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
	}
	return rec.Code, out
}

func TestActivityPubFederationWithRemoteActor(t *testing.T) {
	local := newLocalEnv(t)
	remote := newRemoteAP(t, local.now)

	// Local account.
	status, out := callJSON(t, local.handler, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"username": "bob", "display_name": "Bob", "password": "bob-password1",
	}, "")
	if status != http.StatusCreated {
		t.Fatalf("register: status=%d body=%v", status, out)
	}
	localID := out["account"].(map[string]any)["id"].(string)
	localToken := out["token"].(string)
	localActorURL := local.url + "/users/bob"
	localInbox := localActorURL + "/inbox"

	// WebFinger and Actor document.
	wfResp, err := http.Get(local.url + "/.well-known/webfinger?resource=" + url.QueryEscape("acct:bob@"+local.domain))
	if err != nil {
		t.Fatalf("webfinger: %v", err)
	}
	var wf apub.WebFingerDocument
	if err := json.NewDecoder(wfResp.Body).Decode(&wf); err != nil {
		t.Fatalf("decode webfinger: %v", err)
	}
	wfResp.Body.Close()
	if wfResp.StatusCode != http.StatusOK || len(wf.Links) == 0 || wf.Links[0].Href != localActorURL || wf.Links[0].Type != "application/activity+json" {
		t.Fatalf("webfinger = %+v status=%d", wf, wfResp.StatusCode)
	}

	actorResp, err := http.Get(localActorURL)
	if err != nil {
		t.Fatalf("actor GET: %v", err)
	}
	var localActor apub.Actor
	if err := json.NewDecoder(actorResp.Body).Decode(&localActor); err != nil {
		t.Fatalf("decode actor: %v", err)
	}
	actorResp.Body.Close()
	if localActor.ID != localActorURL || localActor.Inbox != localInbox || localActor.PreferredUsername != "bob" {
		t.Errorf("actor doc = %+v", localActor)
	}
	if localActor.PublicKey == nil || localActor.PublicKey.PublicKeyPEM == "" || localActor.PublicKey.ID != localActorURL+"#main-key" {
		t.Fatalf("actor public key missing: %+v", localActor.PublicKey)
	}

	// Unsigned inbox request is rejected.
	unsignedResp, err := http.Post(localInbox, "application/activity+json", strings.NewReader(`{"id":"x","type":"Create","actor":"y"}`))
	if err != nil {
		t.Fatalf("unsigned inbox: %v", err)
	}
	unsignedResp.Body.Close()
	if unsignedResp.StatusCode != http.StatusUnauthorized {
		t.Errorf("unsigned inbox status = %d, want 401", unsignedResp.StatusCode)
	}

	// Remote actor follows Bob (signed inbox request).
	follow := apub.Activity{
		Context: []any{apub.ASContext, apub.SecurityContext},
		ID:      remote.actorID + "/activities/follow-1",
		Type:    "Follow",
		Actor:   remote.actorID,
		Object:  rawJSON(t, localActorURL),
	}
	if code := remote.postActivity(t, localInbox, follow); code != http.StatusAccepted {
		t.Fatalf("inbound Follow status = %d", code)
	}
	followers := local.store.ListFollowers(localID)
	if len(followers) != 1 || followers[0].Follower.ID != remote.actorID || followers[0].Protocol != model.ProtocolActivityPub {
		t.Fatalf("local followers = %+v", followers)
	}
	if followers[0].Follower.Instance != strings.TrimPrefix(remote.server.URL, "http://") {
		t.Errorf("follower instance = %q", followers[0].Follower.Instance)
	}
	if followers[0].Follower.Handle != "@alice@"+strings.TrimPrefix(remote.server.URL, "http://") {
		t.Errorf("follower handle = %q", followers[0].Follower.Handle)
	}
	if notifs := local.store.ListNotifications(localID); len(notifs) != 1 || notifs[0].Type != model.NotificationFollow {
		t.Errorf("notifications after follow = %+v", notifs)
	}
	if remote.deliveryCount() != 1 {
		t.Fatalf("remote deliveries after follow = %d, want Accept", remote.deliveryCount())
	}
	acceptDelivery := remote.allDeliveries()[0]
	verifyRecorded(t, acceptDelivery, localActorURL+"#main-key", localActor.PublicKey.PublicKeyPEM, local.now)
	var accept apub.Activity
	if err := json.Unmarshal(acceptDelivery.Body, &accept); err != nil {
		t.Fatalf("decode accept: %v", err)
	}
	if accept.Type != "Accept" || accept.Actor != localActorURL || apub.ObjectID(accept.Object) != follow.ID {
		t.Errorf("Accept activity = %+v object=%s", accept, string(accept.Object))
	}

	// Bob posts publicly: Create is delivered to the remote inbox.
	status, out = callJSON(t, local.handler, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "Hello fediverse",
	}, localToken)
	if status != http.StatusCreated {
		t.Fatalf("create post: status=%d body=%v", status, out)
	}
	postID := out["post"].(map[string]any)["id"].(string)
	if remote.deliveryCount() != 2 {
		t.Fatalf("remote deliveries after public post = %d, want 2", remote.deliveryCount())
	}
	createDelivery := remote.allDeliveries()[1]
	verifyRecorded(t, createDelivery, localActorURL+"#main-key", localActor.PublicKey.PublicKeyPEM, local.now)
	var create apub.Activity
	if err := json.Unmarshal(createDelivery.Body, &create); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	if create.Type != "Create" || create.Actor != localActorURL {
		t.Errorf("Create activity = %+v", create)
	}
	var note apub.Note
	if err := json.Unmarshal(create.Object, &note); err != nil {
		t.Fatalf("decode note: %v", err)
	}
	if note.ID != local.url+"/ap/objects/"+postID || note.AttributedTo != localActorURL || !strings.Contains(note.Content, "Hello fediverse") {
		t.Errorf("note = %+v", note)
	}
	if !contains(note.To, apub.PublicCollection) {
		t.Errorf("public note To = %v, want Public collection", note.To)
	}
	deliveries, _ := out["deliveries"].([]any)
	foundAP := false
	for _, raw := range deliveries {
		d := raw.(map[string]any)
		if d["protocol"] == "activitypub" && d["capability"] == "create" && d["status"] == "delivered" {
			foundAP = true
		}
	}
	if !foundAP {
		t.Errorf("activitypub create delivery missing from API response: %v", deliveries)
	}

	// Followers-only post: delivered without Public addressing.
	status, out = callJSON(t, local.handler, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "followers only", "visibility": "followers",
	}, localToken)
	if status != http.StatusCreated {
		t.Fatalf("create followers post: %v", out)
	}
	if remote.deliveryCount() != 3 {
		t.Fatalf("remote deliveries after followers post = %d, want 3", remote.deliveryCount())
	}
	var followersCreate apub.Activity
	_ = json.Unmarshal(remote.allDeliveries()[2].Body, &followersCreate)
	var followersNote apub.Note
	_ = json.Unmarshal(followersCreate.Object, &followersNote)
	if contains(followersNote.To, apub.PublicCollection) || contains(followersNote.CC, apub.PublicCollection) {
		t.Errorf("followers-only note leaked Public addressing: to=%v cc=%v", followersNote.To, followersNote.CC)
	}
	if !contains(followersNote.To, localActorURL+"/followers") {
		t.Errorf("followers-only note To = %v", followersNote.To)
	}

	// Private post is refused and never delivered.
	status, out = callJSON(t, local.handler, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "secret", "visibility": "private",
	}, localToken)
	if status != http.StatusCreated {
		t.Fatalf("create private post: %v", out)
	}
	if remote.deliveryCount() != 3 {
		t.Errorf("private post was delivered to ActivityPub (count=%d)", remote.deliveryCount())
	}

	// Inbound Create Note from the remote actor.
	remoteNoteID := remote.server.URL + "/notes/100"
	noteIn := apub.Note{
		ID: remoteNoteID, Type: "Note", AttributedTo: remote.actorID,
		Content: "<p>Hello from Mastodon</p>", Summary: "",
		Published: "2026-12-22T10:00:00Z", To: []string{apub.PublicCollection},
	}
	inboundCreate := apub.Activity{
		Context: []any{apub.ASContext, apub.SecurityContext},
		ID:      remote.server.URL + "/activities/create-100",
		Type:    "Create", Actor: remote.actorID, Object: rawJSON(t, noteIn), To: []string{apub.PublicCollection},
	}
	if code := remote.postActivity(t, localInbox, inboundCreate); code != http.StatusAccepted {
		t.Fatalf("inbound Create status = %d", code)
	}
	remotePostID := interop.CanonicalRemoteID(model.ProtocolActivityPub, remoteNoteID)
	remotePost, err := local.store.GetPost(remotePostID)
	if err != nil {
		t.Fatalf("inbound note not stored: %v", err)
	}
	if remotePost.Content != "Hello from Mastodon" || remotePost.Source.Protocol != model.ProtocolActivityPub {
		t.Errorf("inbound note = %+v", remotePost)
	}
	if remotePost.Source.SourceInstance != strings.TrimPrefix(remote.server.URL, "http://") || remotePost.Author.ID != remote.actorID {
		t.Errorf("inbound note provenance = %+v author=%+v", remotePost.Source, remotePost.Author)
	}

	// Inbound Like and Announce on Bob's local post.
	localObjectURL := local.url + "/ap/objects/" + postID
	like := apub.Activity{ID: remote.server.URL + "/activities/like-1", Type: "Like", Actor: remote.actorID, Object: rawJSON(t, localObjectURL)}
	if code := remote.postActivity(t, localInbox, like); code != http.StatusAccepted {
		t.Fatalf("inbound Like status = %d", code)
	}
	announce := apub.Activity{ID: remote.server.URL + "/activities/announce-1", Type: "Announce", Actor: remote.actorID, Object: rawJSON(t, localObjectURL)}
	if code := remote.postActivity(t, localInbox, announce); code != http.StatusAccepted {
		t.Fatalf("inbound Announce status = %d", code)
	}
	summary := local.store.SummarizeReactions(postID)
	if summary.Likes != 1 || summary.Reposts != 1 {
		t.Errorf("reaction summary = %+v", summary)
	}
	notifs := local.store.ListNotifications(localID)
	hasLike := false
	for _, n := range notifs {
		if n.Type == model.NotificationLike {
			hasLike = true
		}
	}
	if !hasLike {
		t.Errorf("like notification missing: %+v", notifs)
	}

	// Inbound Delete of the remote note.
	del := apub.Activity{ID: remote.server.URL + "/activities/delete-100", Type: "Delete", Actor: remote.actorID, Object: rawJSON(t, remoteNoteID)}
	if code := remote.postActivity(t, localInbox, del); code != http.StatusAccepted {
		t.Fatalf("inbound Delete status = %d", code)
	}
	deleted, _ := local.store.GetPost(remotePostID)
	if deleted == nil || !deleted.Deleted {
		t.Errorf("remote note was not marked deleted")
	}

	// Tampered body with a valid signature must be rejected.
	body := mustJSON(t, apub.Activity{ID: remote.server.URL + "/activities/like-2", Type: "Like", Actor: remote.actorID, Object: rawJSON(t, localObjectURL)})
	req, _ := http.NewRequest(http.MethodPost, localInbox, bytes.NewReader(append(body, ' ')))
	req.Header.Set("Content-Type", "application/activity+json")
	if err := apub.SignRequest(req, body, remote.actorID+"#main-key", remote.privPEM, local.now); err != nil {
		t.Fatalf("sign: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("tampered request: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("tampered request status = %d, want 401", resp.StatusCode)
	}
	_ = fmt.Sprintf("%d", remote.deliveryCount())
}

func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}
