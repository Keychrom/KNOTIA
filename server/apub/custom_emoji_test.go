package apub_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/apub"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
)

func TestActivityPubCustomEmojiTagsAndReactions(t *testing.T) {
	local := newLocalEnv(t)
	remote := newAPRemote(t, local.now)

	status, out := callJSON(t, local.handler, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"username": "bob", "display_name": "Bob", "password": "bob-password1",
	}, "")
	if status != http.StatusCreated {
		t.Fatalf("register: %d %v", status, out)
	}
	bobID := out["account"].(map[string]any)["id"].(string)
	bobToken := out["token"].(string)
	bobAcct, err := local.store.GetAccount(bobID)
	if err != nil {
		t.Fatalf("get bob: %v", err)
	}
	if err := local.store.CreateCustomEmoji(&model.CustomEmoji{
		Shortcode: "knotia", URL: "/media/emoji-1", Category: "brand", Enabled: true,
		CreatedAt: local.now, UpdatedAt: local.now,
	}); err != nil {
		t.Fatalf("create custom emoji: %v", err)
	}

	// Remote actor follows Bob so outbound Create is delivered to its inbox.
	if _, created := local.store.AddFollow(&model.Follow{
		ID: "follow-remote", Follower: model.Author{
			Protocol: model.ProtocolActivityPub, ID: remote.actorID, Handle: "@alice@remote", Instance: "remote",
		},
		Followee: model.AuthorFromAccount(bobAcct), Protocol: model.ProtocolActivityPub, CreatedAt: local.now,
	}); !created {
		t.Fatalf("add remote follow failed")
	}

	// Outbound Create Note includes an Emoji tag with the absolute catalog URL.
	status, out = callJSON(t, local.handler, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "Hello :knotia: world", "visibility": "public",
	}, bobToken)
	if status != http.StatusCreated {
		t.Fatalf("create post: %d %v", status, out)
	}
	var createAct apub.Activity
	foundCreate := false
	for _, d := range remote.allDeliveries() {
		var act apub.Activity
		if err := json.Unmarshal(d.Body, &act); err != nil {
			continue
		}
		if act.Type == "Create" {
			createAct = act
			foundCreate = true
		}
	}
	if !foundCreate {
		t.Fatalf("no outbound Create delivered: %+v", remote.allDeliveries())
	}
	var note apub.Note
	if err := json.Unmarshal(createAct.Object, &note); err != nil {
		t.Fatalf("decode note: %v", err)
	}
	wantIcon := local.url + "/media/emoji-1"
	if len(note.Tag) != 1 || note.Tag[0].Type != "Emoji" || note.Tag[0].Name != ":knotia:" ||
		note.Tag[0].Icon == nil || note.Tag[0].Icon.URL != wantIcon {
		t.Fatalf("note tags = %+v, want Emoji :knotia: icon %s", note.Tag, wantIcon)
	}

	// Create a remote post locally and react with the catalog emoji.
	remotePostObjID := remote.actorID + "/notes/1"
	remotePostID := interop.CanonicalRemoteID(model.ProtocolActivityPub, remotePostObjID)
	if err := local.store.CreatePost(&model.Post{
		ID: remotePostID,
		Author: model.Author{
			Protocol: model.ProtocolActivityPub, ID: remote.actorID, Handle: "@alice@remote", Instance: "remote",
		},
		Content: "remote note", Visibility: model.VisibilityPublic, CreatedAt: local.now,
		Source: model.Source{
			Protocol: model.ProtocolActivityPub, CanonicalObjectID: remotePostID, SourceObjectID: remotePostObjID,
			SourceAuthorID: remote.actorID, SourceInstance: "remote", OriginalTimestamp: local.now, ReceivedTimestamp: local.now,
		},
	}); err != nil {
		t.Fatalf("create remote post: %v", err)
	}
	before := len(remote.allDeliveries())
	status, out = callJSON(t, local.handler, http.MethodPost, "/api/v1/posts/"+remotePostID+"/react", map[string]any{
		"emoji": ":knotia:",
	}, bobToken)
	if status != http.StatusOK {
		t.Fatalf("react: %d %v", status, out)
	}
	deliveries := remote.allDeliveries()
	if len(deliveries) <= before {
		t.Fatalf("no outbound reaction delivered")
	}
	var reactAct apub.Activity
	if err := json.Unmarshal(deliveries[len(deliveries)-1].Body, &reactAct); err != nil {
		t.Fatalf("decode reaction activity: %v", err)
	}
	if reactAct.Type != "EmojiReact" || reactAct.Content != ":knotia:" {
		t.Fatalf("reaction activity = %+v", reactAct)
	}
	if len(reactAct.Tag) != 1 || reactAct.Tag[0].Name != ":knotia:" || reactAct.Tag[0].Icon == nil || reactAct.Tag[0].Icon.URL != wantIcon {
		t.Fatalf("reaction tags = %+v, want Emoji tag %s", reactAct.Tag, wantIcon)
	}
	summary := local.store.SummarizeReactions(remotePostID)
	if summary.EmojiURLs[":knotia:"] != "/media/emoji-1" {
		t.Fatalf("stored reaction emoji URL = %+v", summary.EmojiURLs)
	}

	// Inbound Create Note carries Emoji tags; URLs are stored via the media proxy.
	iconURL := "https://cdn.remote.example/emoji/remote.png"
	noteID := remote.actorID + "/notes/42"
	createPayload := map[string]any{
		"@context":  []any{apub.ASContext, apub.SecurityContext},
		"id":        remote.actorID + "/activities/create/42",
		"type":      "Create",
		"actor":     remote.actorID,
		"published": local.now.Format(time.RFC3339),
		"object": map[string]any{
			"id":           noteID,
			"type":         "Note",
			"attributedTo": remote.actorID,
			"content":      "<p>Hi :remote:</p>",
			"published":    local.now.Format(time.RFC3339),
			"to":           []string{apub.PublicCollection},
			"tag": []any{map[string]any{
				"type": "Emoji", "name": ":remote:", "icon": map[string]any{"url": iconURL},
			}},
		},
	}
	inbox := local.url + "/users/bob/inbox"
	if code := remote.signAndPost(t, inbox, mustJSON(t, createPayload), remote.actorID+"#main-key", remote.privPEM); code != http.StatusAccepted {
		t.Fatalf("inbound Create status = %d", code)
	}
	inboundID := interop.CanonicalRemoteID(model.ProtocolActivityPub, noteID)
	post, err := local.store.GetPost(inboundID)
	if err != nil {
		t.Fatalf("inbound post missing: %v", err)
	}
	wantProxy := local.url + "/ap/media?url=" + url.QueryEscape(iconURL)
	if post.Content != "Hi :remote:" || post.EmojiURLs["remote"] != wantProxy {
		t.Fatalf("inbound post content=%q emoji_urls=%v, want proxy %s", post.Content, post.EmojiURLs, wantProxy)
	}

	// Inbound Update refreshes the emoji tag map.
	iconURL2 := "https://cdn.remote.example/emoji/remote-v2.png"
	updatePayload := map[string]any{
		"@context": []any{apub.ASContext, apub.SecurityContext},
		"id":       remote.actorID + "/activities/update/42",
		"type":     "Update",
		"actor":    remote.actorID,
		"object": map[string]any{
			"id":           noteID,
			"type":         "Note",
			"attributedTo": remote.actorID,
			"content":      "<p>Hi :remote: v2</p>",
			"published":    local.now.Format(time.RFC3339),
			"to":           []string{apub.PublicCollection},
			"tag": []any{map[string]any{
				"type": "Emoji", "name": ":remote:", "icon": map[string]any{"url": iconURL2},
			}},
		},
	}
	if code := remote.signAndPost(t, inbox, mustJSON(t, updatePayload), remote.actorID+"#main-key", remote.privPEM); code != http.StatusAccepted {
		t.Fatalf("inbound Update status = %d", code)
	}
	post, err = local.store.GetPost(inboundID)
	if err != nil {
		t.Fatalf("inbound post after update: %v", err)
	}
	wantProxy2 := local.url + "/ap/media?url=" + url.QueryEscape(iconURL2)
	if !strings.Contains(post.Content, "v2") || post.EmojiURLs["remote"] != wantProxy2 {
		t.Fatalf("updated post content=%q emoji_urls=%v", post.Content, post.EmojiURLs)
	}
}
