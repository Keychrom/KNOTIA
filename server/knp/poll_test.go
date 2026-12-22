package knp_test

import (
	"net/http"
	"testing"

	"github.com/knotia-project/knotia/server/model"
)

func TestKNPPollVoteFederation(t *testing.T) {
	a := newTestInstance(t)
	b := newTestInstance(t)
	wireTestResolvers(a, b)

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

	// Bob follows Alice so Alice's posts are delivered to B.
	status, out = callJSON(t, b.handler, http.MethodPost, "/api/v1/follows", map[string]any{
		"account_id": bobID, "target": "knotia:@alice@" + a.domain,
	}, bobToken)
	if status != http.StatusCreated {
		t.Fatalf("follow: status=%d body=%v", status, out)
	}

	// Alice creates a poll post; B receives it with the poll.
	status, out = callJSON(t, a.handler, http.MethodPost, "/api/v1/posts", map[string]any{
		"account_id": aliceID,
		"content":    "Which language?",
		"poll":       map[string]any{"options": []string{"Go", "Rust"}, "expires_in": 3600},
	}, aliceToken)
	if status != http.StatusCreated {
		t.Fatalf("create poll: status=%d body=%v", status, out)
	}
	postID := out["post"].(map[string]any)["id"].(string)
	poll := out["post"].(map[string]any)["poll"].(map[string]any)
	optGo := poll["options"].([]any)[0].(map[string]any)["id"].(string)
	optRust := poll["options"].([]any)[1].(map[string]any)["id"].(string)

	bPost, err := b.store.GetPost(postID)
	if err != nil {
		t.Fatalf("B did not receive poll post: %v", err)
	}
	if bPost.Poll == nil || len(bPost.Poll.Options) != 2 || bPost.Poll.Options[0].ID != optGo {
		t.Fatalf("B poll = %+v", bPost.Poll)
	}

	// Bob (on B) votes on Alice's remote poll; B forwards a Vote activity.
	status, out = callJSON(t, b.handler, http.MethodPost, "/api/v1/posts/"+postID+"/poll/vote", map[string]any{
		"account_id": bobID, "option_id": optGo,
	}, bobToken)
	if status != http.StatusOK {
		t.Fatalf("bob vote: status=%d body=%v", status, out)
	}
	deliveries, _ := out["deliveries"].([]any)
	if len(deliveries) != 1 {
		t.Fatalf("vote deliveries = %v", out["deliveries"])
	}
	vd := deliveries[0].(map[string]any)
	if vd["protocol"] != "knotia" || vd["capability"] != "vote" || vd["status"] != "delivered" {
		t.Fatalf("vote delivery = %v", vd)
	}
	if vp := out["post"].(map[string]any)["viewer_poll"].(map[string]any); vp["total_votes"].(float64) != 1 {
		t.Errorf("B viewer_poll = %v", vp)
	}

	// A applied the remote ballot.
	aPost, err := a.store.GetPost(postID)
	if err != nil {
		t.Fatalf("get A post: %v", err)
	}
	if aPost.Poll.TotalVotes() != 1 || aPost.Poll.Options[0].Votes != 1 || aPost.Poll.Options[1].Votes != 0 {
		t.Fatalf("A poll after remote vote = %+v", aPost.Poll)
	}
	if votes := a.store.PollVotes(postID, "remote:"+bobID); len(votes) != 1 || votes[0] != optGo {
		t.Errorf("A remote ballot = %v", votes)
	}
	foundNotif := false
	for _, n := range a.store.ListNotifications(aliceID) {
		if n.Type == "poll_vote" && n.PostID == postID {
			foundNotif = true
		}
	}
	if !foundNotif {
		t.Errorf("A missing poll_vote notification")
	}

	// The origin sent an Update back, syncing authoritative counts to B.
	bPost, _ = b.store.GetPost(postID)
	if bPost.Poll.TotalVotes() != 1 || bPost.Poll.Options[0].Votes != 1 {
		t.Errorf("B poll after sync = %+v", bPost.Poll)
	}
	if bPost.Edited {
		t.Errorf("vote sync should not mark the post edited")
	}

	// Voting twice from B is rejected locally.
	status, out = callJSON(t, b.handler, http.MethodPost, "/api/v1/posts/"+postID+"/poll/vote", map[string]any{
		"account_id": bobID, "option_id": optRust,
	}, bobToken)
	if status != http.StatusConflict {
		t.Errorf("second remote vote: status=%d body=%v", status, out)
	}

	// Alice votes locally; the published Update syncs counts to B.
	status, out = callJSON(t, a.handler, http.MethodPost, "/api/v1/posts/"+postID+"/poll/vote", map[string]any{
		"account_id": aliceID, "option_id": optRust,
	}, aliceToken)
	if status != http.StatusOK {
		t.Fatalf("alice vote: status=%d body=%v", status, out)
	}
	bPost, _ = b.store.GetPost(postID)
	if bPost.Poll == nil || bPost.Poll.Options[0].Votes != 1 || bPost.Poll.Options[1].Votes != 1 {
		t.Errorf("B poll after local vote sync = %+v", bPost.Poll)
	}
	if bPost.Poll.TotalVotes() != 2 {
		t.Errorf("B total votes = %d, want 2", bPost.Poll.TotalVotes())
	}

	// Verify the source of the synced poll post stays remote KNOTIA on B.
	if bPost.Source.Protocol != model.ProtocolKnotia || bPost.Source.SourceInstance != a.domain {
		t.Errorf("B post source = %+v", bPost.Source)
	}
}
