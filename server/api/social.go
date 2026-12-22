package api

import (
	"net/http"
	"sort"
	"strings"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
)

type threadReplyView struct {
	Post  postView `json:"post"`
	Depth int      `json:"depth"`
}

// handlePostThread returns the ancestor chain, target post and descendant
// replies with their depth for a conversation view.
func (s *Server) handlePostThread(w http.ResponseWriter, r *http.Request) {
	post, err := s.store.GetPost(r.PathValue("id"))
	if err != nil || post.Deleted {
		s.writeError(w, interop.ErrNotFound)
		return
	}
	viewerID := s.optionalAccountID(r)
	if s.isBlockedBetween(viewerID, post.Author) {
		s.writeBlockedError(w)
		return
	}
	filter := s.buildViewerFilter(viewerID)

	// Ancestor chain: parent, grandparent, ... up to 50 hops, then reversed.
	ancestors := make([]model.Post, 0)
	seenAncestors := map[string]bool{post.ID: true}
	cur := post
	for i := 0; i < 50 && cur.InReplyTo != ""; i++ {
		parent, err := s.store.GetPost(cur.InReplyTo)
		if err != nil || parent.Deleted || seenAncestors[parent.ID] {
			break
		}
		seenAncestors[parent.ID] = true
		ancestors = append(ancestors, *parent)
		cur = parent
	}
	for i, j := 0, len(ancestors)-1; i < j; i, j = i+1, j-1 {
		ancestors[i], ancestors[j] = ancestors[j], ancestors[i]
	}
	ancestorViews := make([]postView, 0, len(ancestors))
	for _, ancestor := range ancestors {
		if s.postHiddenForViewer(filter, ancestor) || s.isBlockedBetween(viewerID, ancestor.Author) {
			continue
		}
		ancestorViews = append(ancestorViews, s.postViewFor(ancestor, viewerID))
	}

	// Descendants: build parent -> children index from the stored timeline.
	children := make(map[string][]model.Post)
	for _, p := range s.store.ListTimeline(0, "") {
		if p.InReplyTo != "" {
			children[p.InReplyTo] = append(children[p.InReplyTo], p)
		}
	}
	for key := range children {
		sort.SliceStable(children[key], func(i, j int) bool {
			return children[key][i].CreatedAt.Before(children[key][j].CreatedAt)
		})
	}
	replies := make([]threadReplyView, 0)
	visited := map[string]bool{post.ID: true}
	var walk func(parentID string, depth int)
	walk = func(parentID string, depth int) {
		if depth > 20 || len(replies) >= 300 {
			return
		}
		for _, child := range children[parentID] {
			if visited[child.ID] || child.Deleted {
				continue
			}
			visited[child.ID] = true
			if s.postHiddenForViewer(filter, child) || s.isBlockedBetween(viewerID, child.Author) {
				continue
			}
			replies = append(replies, threadReplyView{
				Post:  s.postViewFor(child, viewerID),
				Depth: depth,
			})
			walk(child.ID, depth+1)
			if len(replies) >= 300 {
				return
			}
		}
	}
	walk(post.ID, 1)

	writeJSON(w, http.StatusOK, map[string]any{
		"ancestors": ancestorViews,
		"post":      s.postViewFor(*post, viewerID),
		"replies":   replies,
		"count":     len(replies),
	})
}

func (s *Server) handleListMyFollowing(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	follows := s.store.ListFollowing(current.ID)
	writeJSON(w, http.StatusOK, map[string]any{"following": follows, "count": len(follows)})
}

func (s *Server) handleListMyFollowers(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	follows := s.store.ListFollowers(current.ID)
	writeJSON(w, http.StatusOK, map[string]any{"followers": follows, "count": len(follows)})
}

func (s *Server) findFollow(viewerID string, author model.Author) *model.Follow {
	if viewerID == "" {
		return nil
	}
	for _, f := range s.store.ListFollowing(viewerID) {
		if followeeMatches(f.Followee, author) {
			cp := f
			return &cp
		}
	}
	return nil
}

func sameActor(a, b model.Author) bool {
	if a.Protocol != "" && b.Protocol != "" && a.Protocol != b.Protocol {
		return false
	}
	if a.ID != "" && b.ID != "" && strings.EqualFold(a.ID, b.ID) {
		return true
	}
	if a.LocalAccountID != "" && b.LocalAccountID != "" && a.LocalAccountID == b.LocalAccountID {
		return true
	}
	if a.Handle != "" && b.Handle != "" && strings.EqualFold(a.Handle, b.Handle) {
		return true
	}
	return false
}

func followeeMatches(followee, author model.Author) bool {
	return sameActor(followee, author)
}

// handleUnfollow removes a local follow edge owned by the caller.
func (s *Server) handleUnfollow(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	followID := r.PathValue("id")
	var target *model.Follow
	for _, f := range s.store.ListFollowing(current.ID) {
		if f.ID == followID {
			cp := f
			target = &cp
			break
		}
	}
	if target == nil {
		s.writeError(w, interop.ErrNotFound)
		return
	}
	s.store.RemoveFollowAt(target.Follower.ID, target.Followee.ID, s.clock().UTC())
	s.hub.publish("refresh", map[string]any{"topic": "follows", "account_id": current.ID})
	w.WriteHeader(http.StatusNoContent)
}

// handleActorPosts returns stored posts authored by a specific actor (local or
// remote) for the profile view, along with the viewer's follow state.
func (s *Server) handleActorPosts(w http.ResponseWriter, r *http.Request) {
	protocol := model.Protocol(strings.ToLower(strings.TrimSpace(r.URL.Query().Get("protocol"))))
	actorID := strings.TrimSpace(r.URL.Query().Get("id"))
	handle := strings.TrimSpace(r.URL.Query().Get("handle"))
	localAccountID := strings.TrimSpace(r.URL.Query().Get("local_account_id"))
	if protocol == "" && actorID == "" && handle == "" && localAccountID == "" {
		s.writeError(w, newInvalidInput("protocol/id, handle or local_account_id is required"))
		return
	}
	limit := queryInt(r, "limit", 50, 1, 200)
	viewerID := s.optionalAccountID(r)
	author := model.Author{Protocol: protocol, ID: actorID, Handle: handle, LocalAccountID: localAccountID}
	posts := make([]model.Post, 0)
	for _, p := range s.store.ListTimeline(0, "") {
		if sameActor(author, p.Author) {
			posts = append(posts, p)
		}
	}
	posts = s.filterPostsForViewer(posts, viewerID)
	if len(posts) > limit {
		posts = posts[:limit]
	}
	views := s.postViewsFor(posts, viewerID)
	resp := map[string]any{
		"posts": views,
		"count": len(views),
	}
	if follow := s.findFollow(viewerID, author); follow != nil {
		resp["is_following"] = true
		resp["follow_id"] = follow.ID
	} else {
		resp["is_following"] = false
	}
	writeJSON(w, http.StatusOK, resp)
}

// registerSocialRoutes mounts thread, follow management and actor post routes.
func (s *Server) registerSocialRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/posts/{id}/thread", s.handlePostThread)
	mux.HandleFunc("GET /api/v1/accounts/me/following", s.handleListMyFollowing)
	mux.HandleFunc("GET /api/v1/accounts/me/followers", s.handleListMyFollowers)
	mux.HandleFunc("DELETE /api/v1/follows/{id}", s.handleUnfollow)
	mux.HandleFunc("GET /api/v1/actors/posts", s.handleActorPosts)
}
