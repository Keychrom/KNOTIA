package apub_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/knotia-project/knotia/server/apub"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
)

func TestActivityPubContentWarningSummary(t *testing.T) {
	local := newLocalEnv(t)
	remote := newRemoteAP(t, local.now)

	status, out := callJSON(t, local.handler, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"username": "bob", "display_name": "Bob", "password": "bob-password1",
	}, "")
	if status != http.StatusCreated {
		t.Fatalf("register: status=%d body=%v", status, out)
	}
	localToken := out["token"].(string)

	// Outbound: content_warning becomes the ActivityPub Note summary.
	status, out = callJSON(t, local.handler, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "hidden body", "content_warning": "スポイラー注意", "visibility": "public",
	}, localToken)
	if status != http.StatusCreated {
		t.Fatalf("create CW post: status=%d body=%v", status, out)
	}
	postID := out["post"].(map[string]any)["id"].(string)
	resp, err := http.Get(local.url + "/ap/objects/" + postID)
	if err != nil {
		t.Fatalf("GET object: %v", err)
	}
	defer resp.Body.Close()
	var note apub.Note
	if err := json.NewDecoder(resp.Body).Decode(&note); err != nil {
		t.Fatalf("decode note: %v", err)
	}
	if note.Summary != "スポイラー注意" {
		t.Errorf("outbound Note summary = %q, want スポイラー注意", note.Summary)
	}

	// Inbound: a remote Note summary is preserved as ContentWarning.
	remoteNoteID := remote.server.URL + "/notes/cw-1"
	noteIn := apub.Note{
		ID: remoteNoteID, Type: "Note", AttributedTo: remote.actorID,
		Content: "<p>remote hidden body</p>", Summary: "リモートCW",
		Published: "2026-12-22T10:00:00Z", To: []string{apub.PublicCollection},
	}
	activity := apub.Activity{
		Context: []any{apub.ASContext, apub.SecurityContext},
		ID:      remote.server.URL + "/activities/cw-1",
		Type:    "Create", Actor: remote.actorID, Object: rawJSON(t, noteIn), To: []string{apub.PublicCollection},
	}
	if code := remote.postActivity(t, local.url+"/users/bob/inbox", activity); code != http.StatusAccepted {
		t.Fatalf("inbound Create status = %d", code)
	}
	remotePostID := interop.CanonicalRemoteID(model.ProtocolActivityPub, remoteNoteID)
	remotePost, err := local.store.GetPost(remotePostID)
	if err != nil {
		t.Fatalf("inbound note not stored: %v", err)
	}
	if remotePost.ContentWarning != "リモートCW" {
		t.Errorf("inbound ContentWarning = %q, want リモートCW", remotePost.ContentWarning)
	}
}
