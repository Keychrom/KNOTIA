package apub_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/apub"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
)

type apRemote struct {
	t          *testing.T
	server     *httptest.Server
	actorID    string
	privPEM    string
	pubPEM     string
	now        time.Time
	mu         sync.Mutex
	deliveries []remoteDelivery
}

func newAPRemote(t *testing.T, now time.Time) *apRemote {
	t.Helper()
	priv, pub, err := apub.GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair: %v", err)
	}
	r := &apRemote{t: t, privPEM: priv, pubPEM: pub, now: now}
	var handler http.Handler
	handler = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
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
				Endpoints:         &apub.ActorEndpoints{SharedInbox: r.server.URL + "/shared/inbox"},
				PublicKey: &apub.PublicKey{
					ID: r.actorID + "#main-key", Owner: r.actorID, PublicKeyPEM: r.pubPEM,
				},
			})
		case req.Method == http.MethodGet && req.URL.Path == "/.well-known/webfinger":
			host := strings.TrimPrefix(r.server.URL, "http://")
			w.Header().Set("Content-Type", "application/jrd+json")
			_ = json.NewEncoder(w).Encode(apub.WebFingerDocument{
				Subject: "acct:alice@" + host,
				Links: []apub.WebFingerLink{
					{Rel: "self", Type: "application/activity+json", Href: r.actorID},
				},
			})
		case req.Method == http.MethodPost && (req.URL.Path == "/shared/inbox" || req.URL.Path == "/users/alice/inbox"):
			body, _ := io.ReadAll(req.Body)
			r.mu.Lock()
			r.deliveries = append(r.deliveries, remoteDelivery{
				Method: req.Method, Host: req.Host, Path: req.URL.RequestURI(), Header: req.Header.Clone(), Body: body,
			})
			r.mu.Unlock()
			w.WriteHeader(http.StatusAccepted)
		default:
			http.NotFound(w, req)
		}
	})
	srv := httptest.NewUnstartedServer(handler)
	srv.Start()
	t.Cleanup(srv.Close)
	r.server = srv
	r.actorID = srv.URL + "/users/alice"
	return r
}

func (r *apRemote) signAndPost(t *testing.T, targetURL string, body []byte, keyID, privPEM string) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, targetURL, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Content-Type", "application/activity+json")
	if err := apub.SignRequest(req, body, keyID, privPEM, r.now); err != nil {
		t.Fatalf("SignRequest: %v", err)
	}
	resp, err := r.server.Client().Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", targetURL, err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

func (r *apRemote) allDeliveries() []remoteDelivery {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]remoteDelivery(nil), r.deliveries...)
}

func TestOutboundActivityPubFollowReplyLikeRepost(t *testing.T) {
	local := newLocalEnv(t)
	remote := newAPRemote(t, local.now)

	status, out := callJSON(t, local.handler, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"username": "bob", "display_name": "Bob", "password": "bob-password1",
	}, "")
	if status != http.StatusCreated {
		t.Fatalf("register: %d %v", status, out)
	}
	localID := out["account"].(map[string]any)["id"].(string)
	localToken := out["token"].(string)
	localActorURL := local.url + "/users/bob"
	localInbox := localActorURL + "/inbox"

	// Fetch the local actor document (and public key) for signature checks.
	actorResp, err := http.Get(localActorURL)
	if err != nil {
		t.Fatalf("local actor GET: %v", err)
	}
	var localActor apub.Actor
	if err := json.NewDecoder(actorResp.Body).Decode(&localActor); err != nil {
		t.Fatalf("decode local actor: %v", err)
	}
	actorResp.Body.Close()
	localKeyID := localActorURL + "#main-key"
	localPub := localActor.PublicKey.PublicKeyPEM

	// Follow the remote actor by handle (WebFinger -> actor -> shared inbox).
	remoteHost := strings.TrimPrefix(remote.server.URL, "http://")
	status, out = callJSON(t, local.handler, http.MethodPost, "/api/v1/follows", map[string]any{
		"target": "@alice@" + remoteHost,
	}, localToken)
	if status != http.StatusCreated {
		t.Fatalf("follow remote: status=%d body=%v", status, out)
	}
	followObj := out["follow"].(map[string]any)
	if followObj["followee"].(map[string]any)["id"] != remote.actorID {
		t.Errorf("followee = %v", followObj["followee"])
	}
	if d, _ := out["delivery"].(map[string]any); d == nil || d["status"] != "delivered" || d["protocol"] != "activitypub" {
		t.Errorf("follow delivery = %v", out["delivery"])
	}
	deliveries := remote.allDeliveries()
	if len(deliveries) != 1 {
		t.Fatalf("remote deliveries after follow = %d, want 1", len(deliveries))
	}
	if deliveries[0].Path != "/shared/inbox" {
		t.Errorf("follow delivered to %q, want shared inbox /shared/inbox", deliveries[0].Path)
	}
	verifyRecorded(t, deliveries[0], localKeyID, localPub, local.now)
	var followAct apub.Activity
	_ = json.Unmarshal(deliveries[0].Body, &followAct)
	if followAct.Type != "Follow" || followAct.Actor != localActorURL || apub.ObjectID(followAct.Object) != remote.actorID {
		t.Errorf("Follow activity = %+v object=%s", followAct, string(followAct.Object))
	}
	if following := local.store.ListFollowing(localID); len(following) != 1 || following[0].Followee.ID != remote.actorID {
		t.Errorf("local following = %+v", following)
	}

	// Remote actor publishes a note, delivered to Bob's inbox.
	remoteNoteID := remote.server.URL + "/notes/1"
	note := apub.Note{
		ID: remoteNoteID, Type: "Note", AttributedTo: remote.actorID,
		Content: "<p>Remote note</p>", Published: "2026-12-22T11:00:00Z", To: []string{apub.PublicCollection},
	}
	create := apub.Activity{
		Context: []any{apub.ASContext, apub.SecurityContext},
		ID:      remote.server.URL + "/activities/create-1",
		Type:    "Create", Actor: remote.actorID, Object: rawJSON(t, note),
	}
	if code := remote.signAndPost(t, localInbox, mustJSON(t, create), remote.actorID+"#main-key", remote.privPEM); code != http.StatusAccepted {
		t.Fatalf("inbound remote Create status = %d", code)
	}
	remotePostID := interop.CanonicalRemoteID(model.ProtocolActivityPub, remoteNoteID)
	if _, err := local.store.GetPost(remotePostID); err != nil {
		t.Fatalf("remote post not stored: %v", err)
	}

	// Reply to the remote post.
	status, out = callJSON(t, local.handler, http.MethodPost, "/api/v1/posts/"+remotePostID+"/reply", map[string]any{
		"content": "Nice note!",
	}, localToken)
	if status != http.StatusCreated {
		t.Fatalf("reply: status=%d body=%v", status, out)
	}
	deliveries = remote.allDeliveries()
	if len(deliveries) != 2 {
		t.Fatalf("remote deliveries after reply = %d, want 2", len(deliveries))
	}
	last := deliveries[1]
	if last.Path != "/shared/inbox" {
		t.Errorf("reply delivered to %q, want shared inbox", last.Path)
	}
	verifyRecorded(t, last, localKeyID, localPub, local.now)
	var replyCreate apub.Activity
	_ = json.Unmarshal(last.Body, &replyCreate)
	var replyNote apub.Note
	_ = json.Unmarshal(replyCreate.Object, &replyNote)
	if replyCreate.Type != "Create" || replyNote.InReplyTo != remoteNoteID || replyNote.AttributedTo != localActorURL || !strings.Contains(replyNote.Content, "Nice note!") {
		t.Errorf("reply Create = type %s note=%+v", replyCreate.Type, replyNote)
	}
	if rd, _ := out["deliveries"].([]any); len(rd) != 1 || rd[0].(map[string]any)["status"] != "delivered" {
		t.Errorf("reply API deliveries = %v", out["deliveries"])
	}

	// Like, emoji reaction and repost on the remote post.
	checkInteraction := func(name, path string, body map[string]any, wantType, wantContent string) {
		t.Helper()
		status, res := callJSON(t, local.handler, http.MethodPost, path, body, localToken)
		if status != http.StatusOK {
			t.Fatalf("%s: status=%d body=%v", name, status, res)
		}
		if d, _ := res["delivery"].(map[string]any); d == nil || d["status"] != "delivered" {
			t.Fatalf("%s: delivery = %v", name, res["delivery"])
		}
		all := remote.allDeliveries()
		d := all[len(all)-1]
		verifyRecorded(t, d, localKeyID, localPub, local.now)
		var act apub.Activity
		_ = json.Unmarshal(d.Body, &act)
		if act.Type != wantType || act.Actor != localActorURL || apub.ObjectID(act.Object) != remoteNoteID {
			t.Errorf("%s activity = %+v object=%s", name, act, string(act.Object))
		}
		if wantContent != "" && act.Content != wantContent {
			t.Errorf("%s content = %q, want %q", name, act.Content, wantContent)
		}
	}
	checkInteraction("like", "/api/v1/posts/"+remotePostID+"/like", nil, "Like", "")
	checkInteraction("react", "/api/v1/posts/"+remotePostID+"/react", map[string]any{"emoji": "🔥"}, "EmojiReact", "🔥")
	checkInteraction("repost", "/api/v1/posts/"+remotePostID+"/repost", nil, "Announce", "")

	summary := local.store.SummarizeReactions(remotePostID)
	if summary.Likes != 1 || summary.Reposts != 1 || summary.Emojis["🔥"] != 1 {
		t.Errorf("local reaction summary on remote post = %+v", summary)
	}

	// Pressing like again removes it locally and sends an Undo activity.
	status, res := callJSON(t, local.handler, http.MethodDelete, "/api/v1/posts/"+remotePostID+"/like", nil, localToken)
	if status != http.StatusOK || res["removed"] != true {
		t.Fatalf("unlike: status=%d body=%v", status, res)
	}
	if summary := local.store.SummarizeReactions(remotePostID); summary.Likes != 0 {
		t.Errorf("after unlike summary = %+v", summary)
	}
	all := remote.allDeliveries()
	undoDelivery := all[len(all)-1]
	verifyRecorded(t, undoDelivery, localKeyID, localPub, local.now)
	var undoAct apub.Activity
	_ = json.Unmarshal(undoDelivery.Body, &undoAct)
	if undoAct.Type != "Undo" || undoAct.Actor != localActorURL {
		t.Fatalf("undo activity = %+v", undoAct)
	}
	if innerType := apub.ObjectString(undoAct.Object, "type"); innerType != "Like" {
		t.Errorf("undo inner type = %q, want Like", innerType)
	}
	if innerObj := apub.ObjectString(undoAct.Object, "object"); innerObj != remoteNoteID {
		t.Errorf("undo inner object = %q, want %q", innerObj, remoteNoteID)
	}
}

func TestInboundMediaAttachmentAndProxy(t *testing.T) {
	local := newLocalEnv(t)
	remote := newRemoteAP(t, local.now)

	mediaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/img.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("PNGDATA"))
		case "/evil":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>nope</html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer mediaSrv.Close()

	status, out := callJSON(t, local.handler, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"username": "bob", "password": "bob-password1",
	}, "")
	if status != http.StatusCreated {
		t.Fatalf("register: %d %v", status, out)
	}
	localActorURL := local.url + "/users/bob"
	localInbox := localActorURL + "/inbox"

	noteID := remote.server.URL + "/notes/media-1"
	note := apub.Note{
		ID: noteID, Type: "Note", AttributedTo: remote.actorID,
		Content: "<p>Look at this</p>", Published: "2026-12-22T11:30:00Z", To: []string{apub.PublicCollection},
		Attachment: []apub.NoteAttachment{{
			Type: "Document", URL: apub.MediaURL(mediaSrv.URL + "/img.png"), MediaType: "image/png", Name: "alt text",
		}},
	}
	create := apub.Activity{
		ID: remote.server.URL + "/activities/create-media-1", Type: "Create",
		Actor: remote.actorID, Object: rawJSON(t, note),
	}
	body := mustJSON(t, create)
	req, _ := http.NewRequest(http.MethodPost, localInbox, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/activity+json")
	if err := apub.SignRequest(req, body, remote.actorID+"#main-key", remote.privPEM, local.now); err != nil {
		t.Fatalf("sign: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST inbox: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("inbound media note status = %d", resp.StatusCode)
	}

	post, err := local.store.GetPost(interop.CanonicalRemoteID(model.ProtocolActivityPub, noteID))
	if err != nil {
		t.Fatalf("stored media note: %v", err)
	}
	if len(post.Attachments) != 1 {
		t.Fatalf("attachments = %+v", post.Attachments)
	}
	att := post.Attachments[0]
	wantURL := local.url + "/ap/media?url=" + url.QueryEscape(mediaSrv.URL+"/img.png")
	if att.URL != wantURL || att.MediaType != "image/png" || att.Description != "alt text" {
		t.Errorf("attachment = %+v, want URL %s", att, wantURL)
	}

	// Proxy fetches allowed media with the right type and sniffing guard.
	local.apub.SetAllowLocalMedia(true)
	proxyResp, err := http.Get(att.URL)
	if err != nil {
		t.Fatalf("GET proxy media: %v", err)
	}
	proxyBody, _ := io.ReadAll(proxyResp.Body)
	proxyResp.Body.Close()
	if proxyResp.StatusCode != http.StatusOK || string(proxyBody) != "PNGDATA" || proxyResp.Header.Get("Content-Type") != "image/png" {
		t.Errorf("proxy response status=%d ct=%q body=%q", proxyResp.StatusCode, proxyResp.Header.Get("Content-Type"), proxyBody)
	}
	if proxyResp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("missing nosniff header")
	}

	// Non-media content types are rejected.
	evilResp, err := http.Get(local.url + "/ap/media?url=" + url.QueryEscape(mediaSrv.URL+"/evil"))
	if err != nil {
		t.Fatalf("GET evil: %v", err)
	}
	evilResp.Body.Close()
	if evilResp.StatusCode != http.StatusUnsupportedMediaType {
		t.Errorf("html proxy status = %d, want 415", evilResp.StatusCode)
	}

	// Private/loopback hosts are blocked when local media is not allowed.
	local.apub.SetAllowLocalMedia(false)
	blockedResp, err := http.Get(local.url + "/ap/media?url=" + url.QueryEscape(mediaSrv.URL+"/img.png"))
	if err != nil {
		t.Fatalf("GET blocked: %v", err)
	}
	blockedResp.Body.Close()
	if blockedResp.StatusCode != http.StatusForbidden {
		t.Errorf("loopback media status = %d, want 403", blockedResp.StatusCode)
	}
	metaResp, err := http.Get(local.url + "/ap/media?url=" + url.QueryEscape("http://169.254.169.254/latest/meta-data"))
	if err != nil {
		t.Fatalf("GET metadata: %v", err)
	}
	metaResp.Body.Close()
	if metaResp.StatusCode != http.StatusForbidden {
		t.Errorf("link-local metadata status = %d, want 403", metaResp.StatusCode)
	}
	badScheme, err := http.Get(local.url + "/ap/media?url=" + url.QueryEscape("file:///etc/passwd"))
	if err != nil {
		t.Fatalf("GET bad scheme: %v", err)
	}
	badScheme.Body.Close()
	if badScheme.StatusCode != http.StatusBadRequest {
		t.Errorf("file scheme proxy status = %d, want 400", badScheme.StatusCode)
	}
}
