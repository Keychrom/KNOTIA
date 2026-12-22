package knp_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/knp"
)

func TestKNPKeyRotationGraceAndCacheRefresh(t *testing.T) {
	a := newTestInstance(t)
	b := newTestInstance(t)
	wireTestResolvers(a, b)

	oldDocResp, err := http.Get(a.url + "/knp/v1/keys/main")
	if err != nil {
		t.Fatalf("get old key: %v", err)
	}
	var oldDoc knp.KeyDocument
	_ = json.NewDecoder(oldDocResp.Body).Decode(&oldDoc)
	oldDocResp.Body.Close()
	if oldDoc.PublicKey == "" || len(oldDoc.PreviousKeys) != 0 {
		t.Fatalf("initial key document = %+v", oldDoc)
	}

	status, out := callJSON(t, a.handler, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"username": "alice", "display_name": "Alice", "password": "alice-password1",
	})
	if status != http.StatusCreated {
		t.Fatalf("register alice: status=%d body=%v", status, out)
	}
	aliceID := out["account"].(map[string]any)["id"].(string)
	aliceToken := out["token"].(string)
	status, out = callJSON(t, b.handler, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"username": "bob", "display_name": "Bob", "password": "bob-password1",
	})
	if status != http.StatusCreated {
		t.Fatalf("register bob: status=%d body=%v", status, out)
	}
	bobID := out["account"].(map[string]any)["id"].(string)
	bobToken := out["token"].(string)
	status, out = callJSON(t, b.handler, http.MethodPost, "/api/v1/follows", map[string]any{
		"account_id": bobID, "target": "knotia:@alice@" + a.domain,
	}, bobToken)
	if status != http.StatusCreated {
		t.Fatalf("follow: status=%d body=%v", status, out)
	}

	// First post makes B fetch and cache A's key document.
	status, out = callJSON(t, a.handler, http.MethodPost, "/api/v1/posts", map[string]any{
		"account_id": aliceID, "content": "before rotation", "visibility": "public",
	}, aliceToken)
	if status != http.StatusCreated {
		t.Fatalf("post before rotation: status=%d body=%v", status, out)
	}
	if len(b.store.ListTimeline(0, "")) != 1 {
		t.Fatalf("B posts before rotation = %d", len(b.store.ListTimeline(0, "")))
	}

	// Rotate A's key on the instance and over HTTP.
	rot, err := a.knp.RotateKey(2 * time.Hour)
	if err != nil {
		t.Fatalf("RotateKey: %v", err)
	}
	if rot.PublicKey == oldDoc.PublicKey || rot.PreviousKeys != 1 {
		t.Fatalf("rotation result = %+v", rot)
	}
	if !rot.GraceUntil.Equal(a.now.Add(2 * time.Hour)) {
		t.Errorf("grace until = %v", rot.GraceUntil)
	}
	docResp, err := http.Get(a.url + "/knp/v1/keys/main")
	if err != nil {
		t.Fatalf("get rotated key: %v", err)
	}
	var newDoc knp.KeyDocument
	_ = json.NewDecoder(docResp.Body).Decode(&newDoc)
	docResp.Body.Close()
	if newDoc.PublicKey != rot.PublicKey || len(newDoc.PreviousKeys) != 1 {
		t.Fatalf("rotated key document = %+v", newDoc)
	}
	if newDoc.PreviousKeys[0].PublicKey != oldDoc.PublicKey || !newDoc.PreviousKeys[0].ValidUntil.Equal(a.now.Add(2*time.Hour)) {
		t.Errorf("previous key = %+v", newDoc.PreviousKeys[0])
	}

	// Next post is signed with the new key. B has the old key cached; the
	// inbox verifies, refreshes the key on failure and accepts the activity.
	status, out = callJSON(t, a.handler, http.MethodPost, "/api/v1/posts", map[string]any{
		"account_id": aliceID, "content": "after rotation", "visibility": "public",
	}, aliceToken)
	if status != http.StatusCreated {
		t.Fatalf("post after rotation: status=%d body=%v", status, out)
	}
	found := false
	for _, p := range b.store.ListTimeline(0, "") {
		if p.Content == "after rotation" {
			found = true
		}
	}
	if !found {
		t.Errorf("B did not receive post signed with rotated key")
	}

	// Rotating again keeps both valid previous keys until grace expires.
	rot2, err := a.knp.RotateKey(time.Hour)
	if err != nil {
		t.Fatalf("second RotateKey: %v", err)
	}
	if rot2.PreviousKeys != 2 {
		t.Errorf("second rotation previous keys = %d, want 2", rot2.PreviousKeys)
	}
}
