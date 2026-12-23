package apub_test

import (
	"net/http"
	"testing"

	"github.com/knotia-project/knotia/server/apub"
)

func TestInboundMisskeyAndAkkomaReactionsAndUndo(t *testing.T) {
	local := newLocalEnv(t)
	remote := newAPRemote(t, local.now)

	status, out := callJSON(t, local.handler, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"username": "bob", "display_name": "Bob", "password": "bob-password1",
	}, "")
	if status != http.StatusCreated {
		t.Fatalf("register: %d %v", status, out)
	}
	token := out["token"].(string)
	status, out = callJSON(t, local.handler, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "local note", "visibility": "public",
	}, token)
	if status != http.StatusCreated {
		t.Fatalf("create post: %d %v", status, out)
	}
	postID := out["post"].(map[string]any)["id"].(string)
	inbox := local.url + "/users/bob/inbox"
	noteURL := local.url + "/ap/objects/" + postID

	// Misskey federates emoji reactions as Like with _misskey_reaction.
	like := map[string]any{
		"@context":          []any{apub.ASContext, apub.SecurityContext},
		"id":                remote.actorID + "/likes/1",
		"type":              "Like",
		"actor":             remote.actorID,
		"object":            noteURL,
		"_misskey_reaction": "👍",
		"content":           "👍",
	}
	if code := remote.signAndPost(t, inbox, mustJSON(t, like), remote.actorID+"#main-key", remote.privPEM); code != http.StatusAccepted {
		t.Fatalf("inbound Misskey Like status = %d", code)
	}
	summary := local.store.SummarizeReactions(postID)
	if summary.Emojis["👍"] != 1 || summary.Likes != 0 {
		t.Fatalf("after Misskey like summary = %+v", summary)
	}
	if summary.ByProtocol["activitypub"].Emojis["👍"] != 1 {
		t.Errorf("activitypub bucket = %+v", summary.ByProtocol)
	}

	// Akkoma/Pleroma EmojiReact with a custom emoji tag.
	emojiReact := map[string]any{
		"@context": []any{apub.ASContext, apub.SecurityContext},
		"id":       remote.actorID + "/react/1",
		"type":     "EmojiReact",
		"actor":    remote.actorID,
		"object":   noteURL,
		"content":  ":blobcat:",
		"tag": []any{map[string]any{
			"type": "Emoji",
			"name": ":blobcat:",
			"icon": map[string]any{"url": "https://cdn.example/blobcat.png"},
		}},
	}
	if code := remote.signAndPost(t, inbox, mustJSON(t, emojiReact), remote.actorID+"#main-key", remote.privPEM); code != http.StatusAccepted {
		t.Fatalf("inbound EmojiReact status = %d", code)
	}
	summary = local.store.SummarizeReactions(postID)
	if summary.Emojis[":blobcat:"] != 1 || summary.EmojiURLs[":blobcat:"] != "https://cdn.example/blobcat.png" {
		t.Fatalf("after EmojiReact summary = %+v", summary)
	}

	// Undo with a bare activity IRI removes the Misskey reaction.
	undoLike := map[string]any{
		"@context": []any{apub.ASContext, apub.SecurityContext},
		"id":       remote.actorID + "/undo/1",
		"type":     "Undo",
		"actor":    remote.actorID,
		"object":   remote.actorID + "/likes/1",
	}
	if code := remote.signAndPost(t, inbox, mustJSON(t, undoLike), remote.actorID+"#main-key", remote.privPEM); code != http.StatusAccepted {
		t.Fatalf("inbound Undo status = %d", code)
	}
	summary = local.store.SummarizeReactions(postID)
	if summary.Emojis["👍"] != 0 || summary.Emojis[":blobcat:"] != 1 {
		t.Errorf("after Undo summary = %+v", summary)
	}

	// Undo with an embedded EmojiReact removes the custom emoji reaction too.
	undoReact := map[string]any{
		"@context": []any{apub.ASContext, apub.SecurityContext},
		"id":       remote.actorID + "/undo/2",
		"type":     "Undo",
		"actor":    remote.actorID,
		"object": map[string]any{
			"id":      remote.actorID + "/react/1",
			"type":    "EmojiReact",
			"actor":   remote.actorID,
			"object":  noteURL,
			"content": ":blobcat:",
		},
	}
	if code := remote.signAndPost(t, inbox, mustJSON(t, undoReact), remote.actorID+"#main-key", remote.privPEM); code != http.StatusAccepted {
		t.Fatalf("inbound Undo EmojiReact status = %d", code)
	}
	summary = local.store.SummarizeReactions(postID)
	if len(summary.Emojis) != 0 {
		t.Errorf("after Undo EmojiReact summary = %+v", summary)
	}
}
