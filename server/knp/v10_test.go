package knp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"testing"

	"github.com/knotia-project/knotia/server/knp"
	"github.com/knotia-project/knotia/server/model"
)

func TestKNPCapabilityRegistryFollowersAndRemoteFetch(t *testing.T) {
	a := newTestInstance(t)
	b := newTestInstance(t)
	wireTestResolvers(a, b)

	// Server-level protocol registry is advertised in discovery (deduped,
	// sorted) alongside KNP activity capabilities.
	a.knp.SetProtocols([]string{"nostr", "knotia", "activitypub", "knotia"})
	resp, err := http.Get(a.url + "/.well-known/knotia")
	if err != nil {
		t.Fatalf("discovery GET: %v", err)
	}
	var disc knp.Discovery
	_ = json.NewDecoder(resp.Body).Decode(&disc)
	resp.Body.Close()
	if len(disc.Protocols) != 3 || disc.Protocols[0] != "activitypub" || disc.Protocols[1] != "knotia" || disc.Protocols[2] != "nostr" {
		t.Errorf("discovery protocols = %v", disc.Protocols)
	}
	hasVote := false
	for _, c := range disc.Capabilities {
		if c == "vote" {
			hasVote = true
		}
	}
	if !hasVote {
		t.Errorf("discovery capabilities = %v, want vote", disc.Capabilities)
	}

	// Register Alice on A and Bob on B.
	status, out := callJSON(t, a.handler, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"username": "alice", "display_name": "Alice", "password": "alice-password1",
	})
	if status != http.StatusCreated {
		t.Fatalf("register alice: %d %v", status, out)
	}
	aliceID := out["account"].(map[string]any)["id"].(string)
	aliceToken := out["token"].(string)
	status, out = callJSON(t, b.handler, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"username": "bob", "display_name": "Bob", "password": "bob-password1",
	})
	if status != http.StatusCreated {
		t.Fatalf("register bob: %d %v", status, out)
	}
	bobID := out["account"].(map[string]any)["id"].(string)
	bobToken := out["token"].(string)

	// Alice publishes a public post.
	status, out = callJSON(t, a.handler, http.MethodPost, "/api/v1/posts", map[string]any{
		"account_id": aliceID, "content": "remote fetch me", "visibility": "public",
	}, aliceToken)
	if status != http.StatusCreated {
		t.Fatalf("create post: %d %v", status, out)
	}
	postID := out["post"].(map[string]any)["id"].(string)

	// Direct KNP on-demand object fetch keeps provenance.
	remote, err := b.knp.FetchRemoteObject(context.Background(), a.domain, postID)
	if err != nil {
		t.Fatalf("FetchRemoteObject: %v", err)
	}
	if remote.Content != "remote fetch me" || remote.Source.SourceInstance != a.domain || remote.Author.ID != aliceID {
		t.Errorf("fetched object = %+v", remote)
	}

	// API endpoint wraps the same on-demand fetch for an authenticated user.
	status, out = callJSON(t, b.handler, http.MethodGet, "/api/v1/remote/post?protocol=knotia&domain="+a.domain+"&id="+postID, nil, bobToken)
	if status != http.StatusOK {
		t.Fatalf("remote post API: status=%d body=%v", status, out)
	}
	fetched := out["post"].(map[string]any)
	if fetched["content"] != "remote fetch me" {
		t.Errorf("remote post API content = %v", fetched["content"])
	}

	// Followers collection exposes type/totalItems plus items and reflects
	// follow changes.
	if _, created := a.store.AddFollow(&model.Follow{
		ID:       model.NewID("follow"),
		Follower: model.Author{Protocol: model.ProtocolKnotia, ID: bobID, Instance: b.domain},
		Followee: model.Author{Protocol: model.ProtocolKnotia, ID: aliceID, LocalAccountID: aliceID, Handle: "@alice@" + a.domain},
		Protocol: model.ProtocolKnotia,
	}); !created {
		t.Fatalf("AddFollow: not created")
	}
	followersResp, err := http.Get(a.url + "/knp/v1/followers/" + aliceID)
	if err != nil {
		t.Fatalf("followers GET: %v", err)
	}
	var followers struct {
		Type       string   `json:"type"`
		TotalItems int      `json:"totalItems"`
		Items      []string `json:"items"`
	}
	_ = json.NewDecoder(followersResp.Body).Decode(&followers)
	followersResp.Body.Close()
	if followers.Type != "OrderedCollection" || followers.TotalItems != 1 || len(followers.Items) != 1 || followers.Items[0] != bobID {
		t.Errorf("followers collection = %+v", followers)
	}

	// Sanity: protocol names are lower-case and stable.
	sort.Strings(disc.Protocols)
	if strings.Join(disc.Protocols, ",") != "activitypub,knotia,nostr" {
		t.Errorf("protocols = %v", disc.Protocols)
	}
}
