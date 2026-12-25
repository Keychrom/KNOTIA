package api

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

const (
	maxMuteKeywordRunes    = 100
	maxMutedKeywords       = 100
	maxMutedThreads        = 200
	maxBookmarkFolderRunes = 50
)

type viewerFilter struct {
	actorKeys   map[string]bool
	keywords    []string
	threadRoots map[string]bool
}

func (f viewerFilter) active() bool {
	return len(f.actorKeys) > 0 || len(f.keywords) > 0 || len(f.threadRoots) > 0
}

func normalizeActorKey(s string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(s), "@"))
}

func addActorKeys(set map[string]bool, keys ...string) {
	for _, k := range keys {
		if norm := normalizeActorKey(k); norm != "" {
			set[norm] = true
		}
	}
}

func authorMatchesKeys(a model.Author, keys map[string]bool) bool {
	if len(keys) == 0 {
		return false
	}
	for _, k := range []string{a.ID, a.LocalAccountID, a.Handle} {
		if norm := normalizeActorKey(k); norm != "" && keys[norm] {
			return true
		}
	}
	return false
}

// buildViewerFilter collects the account's muted/blocked actors and muted
// keywords for hiding content in listings.
func (s *Server) buildViewerFilter(accountID string) viewerFilter {
	f := viewerFilter{actorKeys: make(map[string]bool), threadRoots: make(map[string]bool)}
	if accountID == "" {
		return f
	}
	for _, m := range s.store.ListMutes(accountID) {
		switch m.Kind {
		case model.MuteKindKeyword:
			if kw := strings.ToLower(strings.TrimSpace(m.Keyword)); kw != "" {
				f.keywords = append(f.keywords, kw)
			}
			continue
		case model.MuteKindThread:
			if id := strings.TrimSpace(m.PostID); id != "" {
				f.threadRoots[id] = true
			}
			continue
		}
		addActorKeys(f.actorKeys, m.TargetID, m.LocalAccountID, m.Handle)
	}
	for _, b := range s.store.ListBlocks(accountID) {
		addActorKeys(f.actorKeys, b.TargetID, b.LocalAccountID, b.Handle)
	}
	// Blocks made by another account against this viewer hide that blocker's
	// content too (bidirectional block semantics).
	for _, b := range s.store.ListAllBlocks() {
		if b.AccountID == accountID {
			continue
		}
		if normalizeActorKey(b.LocalAccountID) == normalizeActorKey(accountID) ||
			normalizeActorKey(b.TargetID) == normalizeActorKey(accountID) {
			addActorKeys(f.actorKeys, b.AccountID)
			if acct, err := s.store.GetAccount(b.AccountID); err == nil {
				addActorKeys(f.actorKeys, acct.ID, acct.Handle)
			}
		}
	}
	return f
}

// threadRootID walks InReplyTo links and returns the earliest locally stored
// post in the conversation. Cycles and missing ancestors stop the walk.
func (s *Server) threadRootID(postID string) string {
	current := strings.TrimSpace(postID)
	if current == "" {
		return ""
	}
	visited := map[string]bool{}
	for i := 0; i < 64; i++ {
		if current == "" || visited[current] {
			return current
		}
		visited[current] = true
		p, err := s.store.GetPost(current)
		if err != nil {
			return current
		}
		parent := strings.TrimSpace(p.InReplyTo)
		if parent == "" || parent == current {
			return current
		}
		if _, err := s.store.GetPost(parent); err != nil {
			return current
		}
		current = parent
	}
	return current
}

func (s *Server) postInMutedThread(f viewerFilter, p model.Post) bool {
	if len(f.threadRoots) == 0 {
		return false
	}
	root := s.threadRootID(p.ID)
	if root == "" {
		return false
	}
	return f.threadRoots[root]
}

func (s *Server) postHiddenForViewer(f viewerFilter, p model.Post) bool {
	if !f.active() {
		return false
	}
	if authorMatchesKeys(p.Author, f.actorKeys) {
		return true
	}
	if s.postInMutedThread(f, p) {
		return true
	}
	if len(f.keywords) > 0 {
		content := strings.ToLower(p.Content)
		cw := strings.ToLower(p.ContentWarning)
		for _, kw := range f.keywords {
			if strings.Contains(content, kw) || strings.Contains(cw, kw) {
				return true
			}
		}
	}
	return false
}

func (s *Server) filterPostsForViewer(posts []model.Post, viewerID string) []model.Post {
	if viewerID == "" {
		return posts
	}
	f := s.buildViewerFilter(viewerID)
	if !f.active() {
		return posts
	}
	out := make([]model.Post, 0, len(posts))
	for _, p := range posts {
		if !s.postHiddenForViewer(f, p) {
			out = append(out, p)
		}
	}
	return out
}

func (s *Server) filterNotificationsForViewer(notifications []model.Notification, viewerID string) []model.Notification {
	if viewerID == "" {
		return notifications
	}
	f := s.buildViewerFilter(viewerID)
	if !f.active() {
		return notifications
	}
	out := make([]model.Notification, 0, len(notifications))
	for _, n := range notifications {
		if authorMatchesKeys(n.Actor, f.actorKeys) {
			continue
		}
		if n.PostID != "" && len(f.threadRoots) > 0 {
			if root := s.threadRootID(n.PostID); root != "" && f.threadRoots[root] {
				continue
			}
		}
		out = append(out, n)
	}
	return out
}

func blockMatchesAuthor(b model.Block, keys map[string]bool) bool {
	for _, k := range []string{b.TargetID, b.LocalAccountID, b.Handle} {
		if norm := normalizeActorKey(k); norm != "" && keys[norm] {
			return true
		}
	}
	return false
}

// isBlockedBetween reports whether a block exists in either direction between
// accountID and the given post/actor author.
func (s *Server) isBlockedBetween(accountID string, author model.Author) bool {
	if accountID == "" {
		return false
	}
	if author.LocalAccountID == accountID {
		return false
	}
	authorKeys := make(map[string]bool)
	addActorKeys(authorKeys, author.ID, author.LocalAccountID, author.Handle)
	for _, b := range s.store.ListBlocks(accountID) {
		if blockMatchesAuthor(b, authorKeys) {
			return true
		}
	}
	if author.LocalAccountID != "" {
		for _, b := range s.store.ListBlocks(author.LocalAccountID) {
			if normalizeActorKey(b.TargetID) == normalizeActorKey(accountID) ||
				normalizeActorKey(b.LocalAccountID) == normalizeActorKey(accountID) {
				return true
			}
		}
	}
	return false
}

func (s *Server) writeBlockedError(w http.ResponseWriter) {
	s.writeError(w, newAPIError(http.StatusForbidden, "blocked", "interaction is blocked by a block preference"))
}

// followTargetBlocked reports whether following rawTarget would cross a block
// in either direction.
func (s *Server) followTargetBlocked(accountID, raw string) bool {
	parsed, err := s.resolver.Parse(raw)
	if err != nil {
		return false
	}
	author := model.Author{
		Protocol: parsed.Protocol,
		ID:       parsed.Identifier,
		Handle:   parsed.Handle,
		Instance: parsed.Instance,
	}
	if parsed.Protocol == model.ProtocolKnotia {
		if strings.HasPrefix(parsed.Identifier, "urn:knotia:") {
			if acct, err := s.store.GetAccount(parsed.Identifier); err == nil {
				author = model.AuthorFromAccount(acct)
			}
		} else {
			h := parsed.Handle
			if h == "" {
				h = parsed.Identifier
			}
			if acct, err := s.store.GetAccountByHandle(h); err == nil {
				author = model.AuthorFromAccount(acct)
			}
		}
	}
	return s.isBlockedBetween(accountID, author)
}

// resolveSafetyActor resolves an actor from explicit fields or a target
// identifier string.
func (s *Server) resolveSafetyActor(req safetyTargetRequest) (model.Mute, bool) {
	target := model.Mute{
		TargetID:       strings.TrimSpace(req.ActorID),
		LocalAccountID: strings.TrimSpace(req.LocalAccountID),
		Handle:         strings.TrimSpace(req.Handle),
		DisplayName:    strings.TrimSpace(req.DisplayName),
		Protocol:       model.Protocol(strings.ToLower(strings.TrimSpace(req.Protocol))),
	}
	if target.TargetID == "" && target.Handle == "" && strings.TrimSpace(req.Target) == "" {
		return target, false
	}
	if strings.TrimSpace(req.Target) != "" && target.TargetID == "" && target.Handle == "" {
		parsed, err := s.resolver.Parse(strings.TrimSpace(req.Target))
		if err != nil {
			return target, false
		}
		target.Protocol = parsed.Protocol
		target.TargetID = parsed.Identifier
		if parsed.Handle != "" {
			target.Handle = parsed.Handle
			target.TargetID = parsed.Handle
		}
		if parsed.Instance != "" {
			// keep instance out of TargetID; handle is canonical enough
		}
		if parsed.Protocol == model.ProtocolKnotia {
			var acct *model.Account
			if strings.HasPrefix(parsed.Identifier, "urn:knotia:") {
				acct, _ = s.store.GetAccount(parsed.Identifier)
			} else {
				h := parsed.Handle
				if h == "" {
					h = parsed.Identifier
				}
				acct, _ = s.store.GetAccountByHandle(h)
			}
			if acct != nil {
				target.LocalAccountID = acct.ID
				target.TargetID = acct.ID
				target.Handle = acct.Handle
				target.DisplayName = acct.DisplayName
			}
		}
	}
	if target.Protocol == "" {
		target.Protocol = model.ProtocolKnotia
	}
	if target.LocalAccountID != "" {
		if acct, err := s.store.GetAccount(target.LocalAccountID); err == nil {
			if target.TargetID == "" {
				target.TargetID = acct.ID
			}
			if target.Handle == "" {
				target.Handle = acct.Handle
			}
			if target.DisplayName == "" {
				target.DisplayName = acct.DisplayName
			}
		}
	}
	if target.TargetID == "" {
		target.TargetID = target.Handle
	}
	return target, target.TargetID != "" || target.Handle != ""
}

type safetyTargetRequest struct {
	Kind           string `json:"kind"`
	PostID         string `json:"post_id"`
	Target         string `json:"target"`
	ActorID        string `json:"actor_id"`
	LocalAccountID string `json:"local_account_id"`
	Handle         string `json:"handle"`
	DisplayName    string `json:"display_name"`
	Protocol       string `json:"protocol"`
	Keyword        string `json:"keyword"`
}

func (s *Server) isSelfActor(current *model.Account, target model.Mute) bool {
	if current == nil {
		return false
	}
	if target.LocalAccountID != "" && normalizeActorKey(target.LocalAccountID) == normalizeActorKey(current.ID) {
		return true
	}
	if target.TargetID != "" && normalizeActorKey(target.TargetID) == normalizeActorKey(current.ID) {
		return true
	}
	if target.Handle != "" && normalizeActorKey(target.Handle) == normalizeActorKey(current.Handle) {
		return true
	}
	return false
}

func (s *Server) handleListMutes(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	mutes := s.store.ListMutes(current.ID)
	accounts := make([]model.Mute, 0, len(mutes))
	keywords := make([]model.Mute, 0)
	threads := make([]model.Mute, 0)
	for _, m := range mutes {
		switch m.Kind {
		case model.MuteKindKeyword:
			keywords = append(keywords, m)
		case model.MuteKindThread:
			if p, err := s.store.GetPost(m.PostID); err == nil {
				preview := strings.TrimSpace(p.Content)
				if preview == "" {
					preview = strings.TrimSpace(p.ContentWarning)
				}
				if preview == "" {
					preview = "（本文なし）"
				}
				if runes := []rune(preview); len(runes) > 80 {
					preview = string(runes[:80]) + "…"
				}
				m.PostPreview = preview
			} else {
				m.PostPreview = "（投稿は削除されました）"
			}
			threads = append(threads, m)
		default:
			accounts = append(accounts, m)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"mutes":    mutes,
		"accounts": accounts,
		"keywords": keywords,
		"threads":  threads,
		"count":    len(mutes),
	})
}

func (s *Server) handleCreateMute(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var req safetyTargetRequest
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	if kind == "" {
		if strings.TrimSpace(req.Keyword) != "" {
			kind = model.MuteKindKeyword
		} else {
			kind = model.MuteKindAccount
		}
	}
	if kind == model.MuteKindKeyword {
		keyword := strings.TrimSpace(req.Keyword)
		if keyword == "" {
			s.writeError(w, newInvalidInput("keyword is required"))
			return
		}
		if utf8.RuneCountInString(keyword) > maxMuteKeywordRunes {
			s.writeError(w, newInvalidInput(fmt.Sprintf("keyword is too long (max %d characters)", maxMuteKeywordRunes)))
			return
		}
		existing := s.store.ListMutes(current.ID)
		keywordCount := 0
		for _, m := range existing {
			if m.Kind != model.MuteKindKeyword {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(m.Keyword), keyword) {
				writeJSON(w, http.StatusOK, map[string]any{"mute": m, "created": false})
				return
			}
			keywordCount++
		}
		if keywordCount >= maxMutedKeywords {
			s.writeError(w, newAPIError(http.StatusConflict, "conflict", fmt.Sprintf("too many muted keywords (max %d)", maxMutedKeywords)))
			return
		}
		mute := &model.Mute{
			ID:        model.NewID("mute"),
			AccountID: current.ID,
			Kind:      model.MuteKindKeyword,
			Keyword:   keyword,
			CreatedAt: s.clock().UTC(),
		}
		if err := s.store.AddMute(mute); err != nil {
			s.writeError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"mute": mute, "created": true})
		return
	}
	if kind == model.MuteKindThread {
		postID := strings.TrimSpace(req.PostID)
		if postID == "" {
			postID = strings.TrimSpace(req.Target)
		}
		if postID == "" {
			s.writeError(w, newInvalidInput("post_id is required"))
			return
		}
		post, err := s.store.GetPost(postID)
		if err != nil || post.Deleted {
			s.writeError(w, interop.ErrNotFound)
			return
		}
		rootID := s.threadRootID(post.ID)
		if rootID == "" {
			rootID = post.ID
		}
		threadCount := 0
		for _, existing := range s.store.ListMutes(current.ID) {
			if existing.Kind != model.MuteKindThread {
				continue
			}
			if strings.TrimSpace(existing.PostID) == rootID {
				writeJSON(w, http.StatusOK, map[string]any{"mute": existing, "created": false})
				return
			}
			threadCount++
		}
		if threadCount >= maxMutedThreads {
			s.writeError(w, newAPIError(http.StatusConflict, "conflict", fmt.Sprintf("too many muted conversations (max %d)", maxMutedThreads)))
			return
		}
		mute := &model.Mute{
			ID:        model.NewID("mute"),
			AccountID: current.ID,
			Kind:      model.MuteKindThread,
			PostID:    rootID,
			CreatedAt: s.clock().UTC(),
		}
		if err := s.store.AddMute(mute); err != nil {
			if errors.Is(err, store.ErrConflict) {
				writeJSON(w, http.StatusOK, map[string]any{"mute": mute, "created": false})
				return
			}
			s.writeError(w, err)
			return
		}
		s.hub.publish("refresh", map[string]any{"topic": "mutes", "account_id": current.ID})
		writeJSON(w, http.StatusCreated, map[string]any{"mute": mute, "created": true})
		return
	}
	if kind != model.MuteKindAccount {
		s.writeError(w, newInvalidInput("kind must be account, keyword or thread"))
		return
	}
	actor, ok := s.resolveSafetyActor(req)
	if !ok {
		s.writeError(w, newInvalidInput("actor_id or handle is required"))
		return
	}
	if s.isSelfActor(current, actor) {
		s.writeError(w, newInvalidInput("cannot mute your own account"))
		return
	}
	for _, existing := range s.store.ListMutes(current.ID) {
		if existing.Kind != model.MuteKindAccount {
			continue
		}
		if sameSafetyTarget(existing, actor) {
			writeJSON(w, http.StatusOK, map[string]any{"mute": existing, "created": false})
			return
		}
	}
	mute := &model.Mute{
		ID:             model.NewID("mute"),
		AccountID:      current.ID,
		Kind:           model.MuteKindAccount,
		TargetID:       actor.TargetID,
		LocalAccountID: actor.LocalAccountID,
		Handle:         actor.Handle,
		DisplayName:    actor.DisplayName,
		Protocol:       actor.Protocol,
		CreatedAt:      s.clock().UTC(),
	}
	if err := s.store.AddMute(mute); err != nil {
		if errors.Is(err, store.ErrConflict) {
			writeJSON(w, http.StatusOK, map[string]any{"mute": mute, "created": false})
			return
		}
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"mute": mute, "created": true})
}

func sameSafetyTarget(a, b model.Mute) bool {
	for _, k := range []string{a.LocalAccountID, a.TargetID, a.Handle} {
		nk := normalizeActorKey(k)
		if nk == "" {
			continue
		}
		for _, k2 := range []string{b.LocalAccountID, b.TargetID, b.Handle} {
			if nk == normalizeActorKey(k2) {
				return true
			}
		}
	}
	return false
}

func (s *Server) handleDeleteMute(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteMute(current.ID, r.PathValue("id")); err != nil {
		s.writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListBlocks(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	blocks := s.store.ListBlocks(current.ID)
	writeJSON(w, http.StatusOK, map[string]any{"blocks": blocks, "count": len(blocks)})
}

func (s *Server) handleCreateBlock(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var req safetyTargetRequest
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	actor, ok := s.resolveSafetyActor(req)
	if !ok {
		s.writeError(w, newInvalidInput("actor_id or handle is required"))
		return
	}
	if s.isSelfActor(current, actor) {
		s.writeError(w, newInvalidInput("cannot block your own account"))
		return
	}
	for _, existing := range s.store.ListBlocks(current.ID) {
		if sameSafetyBlockTarget(existing, actor) {
			writeJSON(w, http.StatusOK, map[string]any{"block": existing, "created": false})
			return
		}
	}
	block := &model.Block{
		ID:             model.NewID("block"),
		AccountID:      current.ID,
		TargetID:       actor.TargetID,
		LocalAccountID: actor.LocalAccountID,
		Handle:         actor.Handle,
		DisplayName:    actor.DisplayName,
		Protocol:       actor.Protocol,
		CreatedAt:      s.clock().UTC(),
	}
	if err := s.store.AddBlock(block); err != nil {
		if errors.Is(err, store.ErrConflict) {
			writeJSON(w, http.StatusOK, map[string]any{"block": block, "created": false})
			return
		}
		s.writeError(w, err)
		return
	}
	s.hub.publish("refresh", map[string]any{"topic": "blocks", "account_id": current.ID})
	writeJSON(w, http.StatusCreated, map[string]any{"block": block, "created": true})
}

func sameSafetyBlockTarget(a model.Block, b model.Mute) bool {
	for _, k := range []string{a.LocalAccountID, a.TargetID, a.Handle} {
		nk := normalizeActorKey(k)
		if nk == "" {
			continue
		}
		for _, k2 := range []string{b.LocalAccountID, b.TargetID, b.Handle} {
			if nk == normalizeActorKey(k2) {
				return true
			}
		}
	}
	return false
}

func (s *Server) handleDeleteBlock(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteBlock(current.ID, r.PathValue("id")); err != nil {
		s.writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func normalizeBookmarkFolder(raw string) (string, error) {
	folder := strings.TrimSpace(raw)
	if utf8.RuneCountInString(folder) > maxBookmarkFolderRunes {
		return "", newInvalidInput(fmt.Sprintf("bookmark folder is too long (max %d characters)", maxBookmarkFolderRunes))
	}
	return folder, nil
}

func (s *Server) handleBookmarkPost(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	post, err := s.store.GetPost(r.PathValue("id"))
	if err != nil || post.Deleted {
		s.writeError(w, interop.ErrNotFound)
		return
	}
	if s.isBlockedBetween(current.ID, post.Author) {
		s.writeBlockedError(w)
		return
	}
	var req struct {
		Folder *string `json:"folder"`
	}
	if r.ContentLength != 0 {
		if err := s.decodeJSON(r, &req); err != nil {
			s.writeError(w, err)
			return
		}
	}
	folder := ""
	if req.Folder != nil {
		folder, err = normalizeBookmarkFolder(*req.Folder)
		if err != nil {
			s.writeError(w, err)
			return
		}
	}
	bookmark := &model.Bookmark{
		ID:        model.NewID("bookmark"),
		AccountID: current.ID,
		PostID:    post.ID,
		Folder:    folder,
		CreatedAt: s.clock().UTC(),
	}
	created, err := s.store.AddBookmark(bookmark)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if !created {
		if req.Folder != nil {
			updated, uerr := s.store.SetBookmarkFolder(current.ID, post.ID, folder)
			if uerr != nil {
				s.writeError(w, uerr)
				return
			}
			bookmark = updated
		} else if existing, ok := s.store.GetBookmark(current.ID, post.ID); ok {
			bookmark = existing
		}
	}
	s.hub.publish("refresh", map[string]any{"topic": "bookmarks", "account_id": current.ID})
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{"bookmarked": true, "created": created, "bookmark": bookmark})
}

// handleUpdateBookmarkFolder moves a bookmark to another folder (empty string
// clears the folder).
func (s *Server) handleUpdateBookmarkFolder(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	postID := strings.TrimSpace(r.PathValue("postId"))
	if postID == "" {
		s.writeError(w, newInvalidInput("post id is required"))
		return
	}
	var req struct {
		Folder *string `json:"folder"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if req.Folder == nil {
		s.writeError(w, newInvalidInput("folder is required (use an empty string to clear it)"))
		return
	}
	folder, err := normalizeBookmarkFolder(*req.Folder)
	if err != nil {
		s.writeError(w, err)
		return
	}
	updated, err := s.store.SetBookmarkFolder(current.ID, postID, folder)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.hub.publish("refresh", map[string]any{"topic": "bookmarks", "account_id": current.ID})
	writeJSON(w, http.StatusOK, map[string]any{"bookmark": updated})
}

func (s *Server) handleUnbookmarkPost(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if err := s.store.RemoveBookmark(current.ID, r.PathValue("id")); err != nil {
		s.writeError(w, err)
		return
	}
	s.hub.publish("refresh", map[string]any{"topic": "bookmarks", "account_id": current.ID})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListBookmarks(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	limit := queryInt(r, "limit", 50, 1, 200)
	q := r.URL.Query()
	hasFolderFilter := q.Has("folder")
	folderFilter := strings.TrimSpace(q.Get("folder"))
	filter := s.buildViewerFilter(current.ID)
	type bookmarkEntry struct {
		post   model.Post
		folder string
	}
	all := make([]bookmarkEntry, 0)
	folderCounts := map[string]int{}
	unfiled := 0
	for _, b := range s.store.ListBookmarks(current.ID) {
		post, err := s.store.GetPost(b.PostID)
		if err != nil || post.Deleted {
			continue
		}
		if s.postHiddenForViewer(filter, *post) {
			continue
		}
		folder := strings.TrimSpace(b.Folder)
		if folder == "" {
			unfiled++
		} else {
			folderCounts[folder]++
		}
		all = append(all, bookmarkEntry{post: *post, folder: folder})
	}
	selected := all
	if hasFolderFilter {
		selected = make([]bookmarkEntry, 0, len(all))
		for _, entry := range all {
			if folderFilter == "" {
				if entry.folder == "" {
					selected = append(selected, entry)
				}
			} else if entry.folder == folderFilter {
				selected = append(selected, entry)
			}
		}
	}
	if len(selected) > limit {
		selected = selected[:limit]
	}
	posts := make([]model.Post, 0, len(selected))
	folderByPost := make(map[string]string, len(selected))
	for _, entry := range selected {
		posts = append(posts, entry.post)
		folderByPost[entry.post.ID] = entry.folder
	}
	views := s.postViewsFor(posts, current.ID)
	for i := range views {
		views[i].BookmarkFolder = folderByPost[views[i].ID]
	}
	names := make([]string, 0, len(folderCounts))
	for name := range folderCounts {
		names = append(names, name)
	}
	sort.Strings(names)
	folders := make([]map[string]any, 0, len(names))
	for _, name := range names {
		folders = append(folders, map[string]any{"name": name, "count": folderCounts[name]})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"posts":         views,
		"count":         len(views),
		"total":         len(all),
		"folders":       folders,
		"unfiled_count": unfiled,
	})
}

// registerSafetyRoutes is kept here so the route group is easy to find.
func (s *Server) registerSafetyRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/mutes", s.handleListMutes)
	mux.HandleFunc("POST /api/v1/mutes", s.handleCreateMute)
	mux.HandleFunc("DELETE /api/v1/mutes/{id}", s.handleDeleteMute)
	mux.HandleFunc("GET /api/v1/blocks", s.handleListBlocks)
	mux.HandleFunc("POST /api/v1/blocks", s.handleCreateBlock)
	mux.HandleFunc("DELETE /api/v1/blocks/{id}", s.handleDeleteBlock)
	mux.HandleFunc("POST /api/v1/posts/{id}/bookmark", s.handleBookmarkPost)
	mux.HandleFunc("DELETE /api/v1/posts/{id}/bookmark", s.handleUnbookmarkPost)
	mux.HandleFunc("GET /api/v1/bookmarks", s.handleListBookmarks)
	mux.HandleFunc("PATCH /api/v1/bookmarks/{postId}", s.handleUpdateBookmarkFolder)
}
