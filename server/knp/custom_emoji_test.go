package knp_test

import (
	"net/http"
	"testing"

	"github.com/knotia-project/knotia/server/model"
)

func TestKNPCustomEmojiFederation(t *testing.T) {
	a := newTestInstance(t)
	b := newTestInstance(t)
	wireTestResolvers(a, b)

	status, out := callJSON(t, a.handler, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"username": "alice", "password": "alice-password1",
	}, "")
	if status != http.StatusCreated {
		t.Fatalf("register alice: %d %v", status, out)
	}
	aliceID := out["account"].(map[string]any)["id"].(string)
	aliceToken := out["token"].(string)
	aliceAcct, err := a.store.GetAccount(aliceID)
	if err != nil {
		t.Fatalf("get alice: %v", err)
	}

	status, out = callJSON(t, b.handler, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"username": "bob", "password": "bob-password1",
	}, "")
	if status != http.StatusCreated {
		t.Fatalf("register bob: %d %v", status, out)
	}
	bobID := out["account"].(map[string]any)["id"].(string)
	bobToken := out["token"].(string)
	bobAcct, err := b.store.GetAccount(bobID)
	if err != nil {
		t.Fatalf("get bob: %v", err)
	}

	// Catalogs: A uses a relative media URL, B an absolute CDN URL.
	if err := a.store.CreateCustomEmoji(&model.CustomEmoji{Shortcode: "knotia", URL: "/media/a-emoji.png", Enabled: true, CreatedAt: a.now, UpdatedAt: a.now}); err != nil {
		t.Fatalf("create emoji on a: %v", err)
	}
	bEmojiURL := "https://cdn-b.example/emoji/knotia.png"
	if err := b.store.CreateCustomEmoji(&model.CustomEmoji{Shortcode: "knotia", URL: bEmojiURL, Enabled: true, CreatedAt: b.now, UpdatedAt: b.now}); err != nil {
		t.Fatalf("create emoji on b: %v", err)
	}

	// Bob (remote) follows Alice so A delivers posts to B.
	if _, created := a.store.AddFollow(&model.Follow{
		ID: "follow-bob-alice",
		Follower: model.Author{
			Protocol: model.ProtocolKnotia, ID: bobAcct.ID, Handle: bobAcct.Handle, Instance: b.domain,
		},
		Followee: model.AuthorFromAccount(aliceAcct), Protocol: model.ProtocolKnotia, CreatedAt: a.now,
	}); !created {
		t.Fatalf("add remote follow failed")
	}

	// A posts with a catalog emoji; B receives the post with absolute emoji URL.
	status, out = callJSON(t, a.handler, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "Hello :knotia: KNP", "visibility": "public",
	}, aliceToken)
	if status != http.StatusCreated {
		t.Fatalf("create post: %d %v", status, out)
	}
	postID := out["post"].(map[string]any)["id"].(string)
	remotePost, err := b.store.GetPost(postID)
	if err != nil {
		t.Fatalf("post not delivered to b: %v", err)
	}
	wantAURL := a.url + "/media/a-emoji.png"
	if remotePost.EmojiURLs["knotia"] != wantAURL {
		t.Fatalf("B post emoji_urls = %v, want %s", remotePost.EmojiURLs, wantAURL)
	}

	// Bob reacts to Alice's post with :knotia:; B sends emoji_url in the activity.
	status, out = callJSON(t, b.handler, http.MethodPost, "/api/v1/posts/"+postID+"/react", map[string]any{
		"emoji": ":knotia:",
	}, bobToken)
	if status != http.StatusOK {
		t.Fatalf("react on b: %d %v", status, out)
	}
	summary := a.store.SummarizeReactions(postID)
	if summary.Emojis[":knotia:"] != 1 {
		t.Fatalf("A summary emojis = %+v", summary.Emojis)
	}
	if summary.EmojiURLs[":knotia:"] != bEmojiURL {
		t.Fatalf("A summary emoji_urls = %+v, want %s", summary.EmojiURLs, bEmojiURL)
	}
	if summary.ByProtocol["knotia"].Emojis[":knotia:"] != 1 {
		t.Fatalf("A by_protocol = %+v", summary.ByProtocol)
	}
}
