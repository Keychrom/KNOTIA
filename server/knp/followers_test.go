package knp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/knp"
	"github.com/knotia-project/knotia/server/model"
)

func TestFollowersPaginationAndIncrementalSync(t *testing.T) {
	a := newTestInstance(t)
	b := newTestInstance(t)
	wireTestResolvers(a, b)
	status, out := callJSON(t, a.handler, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"username": "alice", "display_name": "Alice", "password": "alice-password1",
	})
	if status != http.StatusCreated {
		t.Fatalf("register alice: %d %v", status, out)
	}
	aliceID := out["account"].(map[string]any)["id"].(string)
	alice, err := a.store.GetAccount(aliceID)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	followerIDs := make([]string, 0, 5)
	for i := 0; i < 5; i++ {
		id := fmt.Sprintf("urn:knotia:user:follower-%d", i)
		followerIDs = append(followerIDs, id)
		if _, created := a.store.AddFollow(&model.Follow{
			ID: model.NewID("follow"),
			Follower: model.Author{
				Protocol: model.ProtocolKnotia, ID: id, Instance: fmt.Sprintf("remote-%d.example", i),
			},
			Followee:  model.AuthorFromAccount(alice),
			Protocol:  model.ProtocolKnotia,
			CreatedAt: a.now.Add(time.Duration(i+1) * time.Minute),
		}); !created {
			t.Fatalf("AddFollow %d failed", i)
		}
	}
	sort.Strings(followerIDs)

	// Manual pagination through the HTTP collection: limit=2 -> 2 + 2 + 1.
	var seen []string
	endpoint := a.url + "/knp/v1/followers/" + aliceID + "?limit=2"
	pages := 0
	for endpoint != "" {
		resp, err := http.Get(endpoint)
		if err != nil {
			t.Fatalf("GET followers: %v", err)
		}
		var page knp.FollowersPage
		if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
			t.Fatalf("decode followers page: %v", err)
		}
		resp.Body.Close()
		if page.Type != "OrderedCollection" || page.TotalItems != 5 {
			t.Fatalf("page metadata = %+v", page)
		}
		seen = append(seen, page.Items...)
		if page.Next != "" && !strings.HasPrefix(page.Next, a.url+"/") {
			t.Fatalf("next URL outside instance: %q", page.Next)
		}
		endpoint = page.Next
		pages++
		if pages > 5 {
			t.Fatalf("too many follower pages")
		}
	}
	if pages != 3 {
		t.Errorf("pages = %d, want 3", pages)
	}
	if strings.Join(seen, ",") != strings.Join(followerIDs, ",") {
		t.Errorf("paginated followers = %v, want %v", seen, followerIDs)
	}

	// Invalid pagination/since values are rejected.
	for _, query := range []string{"?limit=0", "?limit=501", "?offset=-1", "?since=not-a-time"} {
		resp, err := http.Get(a.url + "/knp/v1/followers/" + aliceID + query)
		if err != nil {
			t.Fatalf("GET followers %s: %v", query, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("followers %s status=%d, want 400", query, resp.StatusCode)
		}
	}

	// Client follows pagination automatically.
	ctx := context.Background()
	client := b.knp.Client()
	fetched, err := client.FetchFollowers(ctx, a.domain, aliceID)
	if err != nil {
		t.Fatalf("FetchFollowers: %v", err)
	}
	sort.Strings(fetched)
	if strings.Join(fetched, ",") != strings.Join(followerIDs, ",") {
		t.Errorf("FetchFollowers = %v, want %v", fetched, followerIDs)
	}

	// Incremental sync from before all follows returns all five additions.
	changes, err := client.FetchFollowerChanges(ctx, a.domain, aliceID, a.now)
	if err != nil {
		t.Fatalf("FetchFollowerChanges: %v", err)
	}
	if len(changes.Added) != 5 || len(changes.Removed) != 0 || changes.TotalItems != 5 {
		t.Fatalf("initial changes = %+v", changes)
	}
	if !changes.Until.Equal(a.now) {
		t.Errorf("changes until = %v, want %v", changes.Until, a.now)
	}

	// Remove follower-0 and sync from after the additions: only the removal is
	// returned.
	if !a.store.RemoveFollowAt(followerIDs[0], aliceID, a.now.Add(10*time.Minute)) {
		t.Fatalf("RemoveFollowAt failed")
	}
	since := a.now.Add(6 * time.Minute)
	changes, err = client.FetchFollowerChanges(ctx, a.domain, aliceID, since)
	if err != nil {
		t.Fatalf("FetchFollowerChanges after removal: %v", err)
	}
	if len(changes.Removed) != 1 || changes.Removed[0] != followerIDs[0] || len(changes.Added) != 0 || changes.TotalItems != 4 {
		t.Fatalf("removal changes = %+v", changes)
	}

	// Incremental pages also paginate (limit=1 over the 5 initial changes).
	resp, err := http.Get(a.url + "/knp/v1/followers/" + aliceID + "?since=" + a.now.UTC().Format(time.RFC3339) + "&limit=1")
	if err != nil {
		t.Fatalf("GET incremental page: %v", err)
	}
	var page knp.FollowersPage
	_ = json.NewDecoder(resp.Body).Decode(&page)
	resp.Body.Close()
	if len(page.Added) != 1 || page.Next == "" || !strings.HasPrefix(page.Next, a.url+"/") {
		t.Errorf("incremental page = %+v", page)
	}
}
