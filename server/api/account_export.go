package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/knotia-project/knotia/server/model"
)

const (
	accountExportFormat     = "knotia-account-export"
	accountExportVersion    = 2
	accountExportMinVersion = 1
	maxAccountImportBytes   = 96 << 20
	maxImportedPosts        = 5000
	maxImportedFollowing    = 2000
)

type accountExportDocument struct {
	Format          string                      `json:"format"`
	Version         int                         `json:"version"`
	ExportedAt      time.Time                   `json:"exported_at"`
	Account         accountExportProfile        `json:"account"`
	Posts           []accountExportPost         `json:"posts"`
	Media           []accountExportMedia        `json:"media,omitempty"`
	DMConversations []accountExportConversation `json:"dm_conversations,omitempty"`
	Feeds           []string                    `json:"feeds"`
	TimelineViews   []accountExportView         `json:"timeline_views"`
	Following       []string                    `json:"following"`
}

type accountExportProfile struct {
	ID          string              `json:"id,omitempty"`
	Username    string              `json:"username"`
	Handle      string              `json:"handle,omitempty"`
	DisplayName string              `json:"display_name,omitempty"`
	Bio         string              `json:"bio,omitempty"`
	AvatarURL   string              `json:"avatar_url,omitempty"`
	Links       []model.ProfileLink `json:"links,omitempty"`
}

type accountExportPoll struct {
	Options   []string   `json:"options"`
	Multiple  bool       `json:"multiple,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

type accountExportPost struct {
	Content        string             `json:"content"`
	ContentWarning string             `json:"content_warning,omitempty"`
	Visibility     string             `json:"visibility"`
	CreatedAt      time.Time          `json:"created_at"`
	UpdatedAt      *time.Time         `json:"updated_at,omitempty"`
	Attachments    []model.Attachment `json:"attachments,omitempty"`
	Tags           []model.Tag        `json:"tags,omitempty"`
	Poll           *accountExportPoll `json:"poll,omitempty"`
}

type accountExportView struct {
	Name      string   `json:"name"`
	Protocols []string `json:"protocols"`
}

type accountImportSummary struct {
	Profile                bool `json:"profile"`
	Posts                  int  `json:"posts"`
	PostsSkipped           int  `json:"posts_skipped"`
	Feeds                  int  `json:"feeds"`
	FeedsSkipped           int  `json:"feeds_skipped"`
	TimelineViews          int  `json:"timeline_views"`
	TimelineViewsSkipped   int  `json:"timeline_views_skipped"`
	Following              int  `json:"following"`
	FollowingSkipped       int  `json:"following_skipped"`
	Media                  int  `json:"media"`
	MediaSkipped           int  `json:"media_skipped"`
	DMConversations        int  `json:"dm_conversations"`
	DMConversationsSkipped int  `json:"dm_conversations_skipped"`
	DMMessages             int  `json:"dm_messages"`
	DMMessagesSkipped      int  `json:"dm_messages_skipped"`
}

type accountImportResponse struct {
	Account          accountView          `json:"account"`
	Imported         accountImportSummary `json:"imported"`
	Errors           []string             `json:"errors"`
	DMUnmatchedPeers []string             `json:"dm_unmatched_peers,omitempty"`
	SourceURL        string               `json:"source_url,omitempty"`
}

func exportFollowTarget(a model.Author) string {
	switch a.Protocol {
	case model.ProtocolKnotia:
		if a.Handle != "" {
			return "knotia:" + a.Handle
		}
		return "knotia:" + a.ID
	case model.ProtocolActivityPub:
		if a.Handle != "" {
			return "activitypub:" + a.Handle
		}
		return "activitypub:" + a.ID
	default:
		if a.Handle != "" {
			return string(a.Protocol) + ":" + a.Handle
		}
		if a.ID != "" {
			return string(a.Protocol) + ":" + a.ID
		}
		return ""
	}
}

// handleExportAccount returns a portable JSON archive of the authenticated
// account's profile, native posts, feed subscriptions, timeline views and
// following targets. Secrets (password hashes, sessions, API tokens, passkeys,
// linked-identity proofs) are never included.
func (s *Server) handleExportAccount(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	now := s.clock().UTC()
	doc := accountExportDocument{
		Format:     accountExportFormat,
		Version:    accountExportVersion,
		ExportedAt: now,
		Account: accountExportProfile{
			ID:          current.ID,
			Username:    current.Username,
			Handle:      current.Handle,
			DisplayName: current.DisplayName,
			Bio:         current.Bio,
			AvatarURL:   current.AvatarURL,
			Links:       append([]model.ProfileLink(nil), current.Links...),
		},
		Posts:           make([]accountExportPost, 0),
		Feeds:           make([]string, 0),
		TimelineViews:   make([]accountExportView, 0),
		Following:       make([]string, 0),
		Media:           make([]accountExportMedia, 0),
		DMConversations: make([]accountExportConversation, 0),
	}
	for _, post := range s.store.ListPostsByAuthor(current.ID, 0) {
		if post.Deleted || !post.IsNative() || post.Author.LocalAccountID != current.ID {
			continue
		}
		ep := accountExportPost{
			Content:        post.Content,
			ContentWarning: post.ContentWarning,
			Visibility:     string(post.Visibility),
			CreatedAt:      post.CreatedAt.UTC(),
			UpdatedAt:      post.UpdatedAt,
			Attachments:    append([]model.Attachment(nil), post.Attachments...),
			Tags:           append([]model.Tag(nil), post.Tags...),
		}
		if post.Poll != nil {
			p := &accountExportPoll{
				Multiple:  post.Poll.Multiple,
				CreatedAt: post.Poll.CreatedAt.UTC(),
			}
			for _, opt := range post.Poll.Options {
				p.Options = append(p.Options, opt.Text)
			}
			if post.Poll.ExpiresAt != nil {
				t := post.Poll.ExpiresAt.UTC()
				p.ExpiresAt = &t
			}
			ep.Poll = p
		}
		doc.Posts = append(doc.Posts, ep)
	}
	for _, feed := range s.store.ListFeeds() {
		if feed.AccountID == current.ID {
			doc.Feeds = append(doc.Feeds, feed.URL)
		}
	}
	for _, view := range s.store.ListTimelineViews(current.ID) {
		ev := accountExportView{Name: view.Name, Protocols: make([]string, 0, len(view.Protocols))}
		for _, p := range view.Protocols {
			ev.Protocols = append(ev.Protocols, string(p))
		}
		doc.TimelineViews = append(doc.TimelineViews, ev)
	}
	for _, follow := range s.store.ListFollowing(current.ID) {
		if target := exportFollowTarget(follow.Followee); target != "" {
			doc.Following = append(doc.Following, target)
		}
	}
	doc.Media = s.exportAccountMedia(r.Context(), current.ID)
	doc.DMConversations = s.exportAccountDMConversations(current.ID)

	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		s.writeError(w, err)
		return
	}
	filename := fmt.Sprintf("knotia-export-%s-%s.json", current.Username, now.Format("20060102"))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
	_, _ = w.Write([]byte("\n"))
}

// parseAccountArchive decodes and validates an account archive document.
func parseAccountArchive(raw []byte) (*accountExportDocument, error) {
	if len(raw) > maxAccountImportBytes {
		return nil, newInvalidInput("archive is too large (max 96 MiB)")
	}
	var doc accountExportDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, newInvalidInput("invalid archive JSON: " + err.Error())
	}
	if doc.Format != accountExportFormat {
		return nil, newInvalidInput(fmt.Sprintf("unsupported archive format %q", doc.Format))
	}
	if doc.Version < accountExportMinVersion || doc.Version > accountExportVersion {
		return nil, newInvalidInput(fmt.Sprintf("unsupported archive version %d", doc.Version))
	}
	if len(doc.Posts) > maxImportedPosts {
		return nil, newInvalidInput(fmt.Sprintf("too many posts in archive (max %d)", maxImportedPosts))
	}
	if len(doc.Following) > maxImportedFollowing {
		return nil, newInvalidInput(fmt.Sprintf("too many following entries in archive (max %d)", maxImportedFollowing))
	}
	if len(doc.Media) > maxImportedMedia {
		return nil, newInvalidInput(fmt.Sprintf("too many media entries in archive (max %d)", maxImportedMedia))
	}
	if len(doc.DMConversations) > maxImportedDMConversations {
		return nil, newInvalidInput(fmt.Sprintf("too many DM conversations in archive (max %d)", maxImportedDMConversations))
	}
	dmMessageCount := 0
	for _, ec := range doc.DMConversations {
		dmMessageCount += len(ec.Messages)
	}
	if dmMessageCount > maxImportedDMMessages {
		return nil, newInvalidInput(fmt.Sprintf("too many DM messages in archive (max %d)", maxImportedDMMessages))
	}
	if utf8.RuneCountInString(strings.TrimSpace(doc.Account.DisplayName)) > maxDisplayNameLen {
		return nil, newInvalidInput("archive display_name is too long (max 80 characters)")
	}
	if utf8.RuneCountInString(strings.TrimSpace(doc.Account.Bio)) > maxBioLen {
		return nil, newInvalidInput("archive bio is too long (max 500 characters)")
	}
	if _, err := normalizeProfileLinks(doc.Account.Links); err != nil {
		return nil, newInvalidInput("archive links are invalid: " + err.Error())
	}
	return &doc, nil
}

// importAccountDocument applies a validated archive to current. Imported posts
// are created locally without federation delivery; per-item failures are
// reported in Errors.
func (s *Server) importAccountDocument(ctx context.Context, current *model.Account, doc *accountExportDocument) (accountImportResponse, error) {
	now := s.clock().UTC()
	summary := accountImportSummary{}
	errs := make([]string, 0)

	// Profile fields. Username/handle are never overwritten.
	displayName, bio, avatarURL := current.DisplayName, current.Bio, current.AvatarURL
	profileChanged := false
	if v := strings.TrimSpace(doc.Account.DisplayName); v != "" {
		if utf8.RuneCountInString(v) > maxDisplayNameLen {
			return accountImportResponse{}, newInvalidInput("archive display_name is too long (max 80 characters)")
		}
		if v != displayName {
			displayName = v
			profileChanged = true
		}
	}
	if v := strings.TrimSpace(doc.Account.Bio); v != "" {
		if utf8.RuneCountInString(v) > maxBioLen {
			return accountImportResponse{}, newInvalidInput("archive bio is too long (max 500 characters)")
		}
		if v != bio {
			bio = v
			profileChanged = true
		}
	}
	if rawAvatar := strings.TrimSpace(doc.Account.AvatarURL); rawAvatar != "" && rawAvatar != avatarURL {
		validated, verr := s.validateAvatarURL(rawAvatar)
		if verr != nil {
			errs = append(errs, "avatar_url skipped: "+verr.Error())
		} else {
			avatarURL = validated
			profileChanged = true
		}
	}
	account := current
	if profileChanged {
		updated, uerr := s.store.UpdateAccountProfile(current.ID, displayName, bio, avatarURL)
		if uerr != nil {
			return accountImportResponse{}, uerr
		}
		account = updated
		summary.Profile = true
	}
	if len(doc.Account.Links) > 0 {
		normalizedLinks, lerr := normalizeProfileLinks(doc.Account.Links)
		if lerr != nil {
			errs = append(errs, "links skipped: "+lerr.Error())
		} else if !sameProfileLinks(normalizedLinks, current.Links) {
			updated, uerr := s.store.UpdateAccountLinks(current.ID, normalizedLinks)
			if uerr != nil {
				return accountImportResponse{}, uerr
			}
			account = updated
			summary.Profile = true
		}
	}

	// Media: restore media files first so post/DM attachments can be remapped.
	mediaMap, mediaImported, mediaSkipped := s.importAccountMedia(ctx, current.ID, doc.Media, now, &errs)
	summary.Media = mediaImported
	summary.MediaSkipped = mediaSkipped

	// Posts: dedupe against existing native posts by content + timestamp + visibility.
	existingPosts := make(map[string]bool)
	for _, post := range s.store.ListPostsByAuthor(current.ID, 0) {
		if post.IsNative() {
			existingPosts[importPostKey(post.Content, post.CreatedAt, post.Visibility)] = true
		}
	}
	author := model.AuthorFromAccount(account)
	for i, ep := range doc.Posts {
		visibility := model.Visibility(strings.TrimSpace(ep.Visibility))
		if visibility == "" {
			visibility = model.VisibilityPublic
		}
		if !visibility.Valid() {
			errs = append(errs, fmt.Sprintf("post %d skipped: invalid visibility %q", i, ep.Visibility))
			summary.PostsSkipped++
			continue
		}
		content := ep.Content
		contentWarning := strings.TrimSpace(ep.ContentWarning)
		createdAt := ep.CreatedAt.UTC()
		if createdAt.IsZero() {
			createdAt = now
		}
		attachments := make([]model.Attachment, 0, len(ep.Attachments))
		for _, att := range ep.Attachments {
			if remapped, ok := s.remapArchiveAttachment(att, mediaMap); ok {
				attachments = append(attachments, remapped)
			}
		}
		var poll *model.Poll
		if ep.Poll != nil {
			if len(ep.Poll.Options) < 2 || len(ep.Poll.Options) > 4 {
				errs = append(errs, fmt.Sprintf("post %d: poll skipped (must have 2-4 options)", i))
			} else {
				poll = &model.Poll{
					ID:        model.NewID("poll"),
					Multiple:  ep.Poll.Multiple,
					CreatedAt: ep.Poll.CreatedAt.UTC(),
				}
				if poll.CreatedAt.IsZero() {
					poll.CreatedAt = createdAt
				}
				valid := true
				for _, text := range ep.Poll.Options {
					text = strings.TrimSpace(text)
					if text == "" {
						valid = false
						break
					}
					poll.Options = append(poll.Options, model.PollOption{ID: model.NewID("opt"), Text: text})
				}
				if !valid {
					errs = append(errs, fmt.Sprintf("post %d: poll skipped (empty option)", i))
					poll = nil
				} else if ep.Poll.ExpiresAt != nil {
					t := ep.Poll.ExpiresAt.UTC()
					poll.ExpiresAt = &t
				}
			}
		}
		if strings.TrimSpace(content) == "" && len(attachments) == 0 && poll == nil {
			errs = append(errs, fmt.Sprintf("post %d skipped: empty post", i))
			summary.PostsSkipped++
			continue
		}
		key := importPostKey(content, createdAt, visibility)
		if existingPosts[key] {
			summary.PostsSkipped++
			continue
		}
		id := model.NewID("post")
		post := &model.Post{
			ID:             id,
			Author:         author,
			Content:        content,
			ContentWarning: contentWarning,
			Visibility:     visibility,
			CreatedAt:      createdAt,
			UpdatedAt:      ep.UpdatedAt,
			Attachments:    attachments,
			Tags:           append([]model.Tag(nil), ep.Tags...),
			Poll:           poll,
			Source: model.Source{
				Protocol:          model.ProtocolKnotia,
				CanonicalObjectID: id,
				SourceObjectID:    id,
				SourceAuthorID:    account.ID,
				SourceInstance:    s.domain,
				OriginalTimestamp: createdAt,
				ReceivedTimestamp: now,
			},
		}
		if ep.UpdatedAt != nil {
			post.Edited = true
		}
		if cerr := s.store.CreatePost(post); cerr != nil {
			errs = append(errs, fmt.Sprintf("post %d: %v", i, cerr))
			summary.PostsSkipped++
			continue
		}
		existingPosts[key] = true
		summary.Posts++
	}

	// Local DMs (v2 archives).
	dmConvs, dmConvsSkipped, dmMsgs, dmMsgsSkipped, unmatchedPeers := s.importAccountDMConversations(
		current.ID, doc.Account.ID, doc.Account.Username, doc.DMConversations, mediaMap, now, &errs,
	)
	summary.DMConversations = dmConvs
	summary.DMConversationsSkipped = dmConvsSkipped
	summary.DMMessages = dmMsgs
	summary.DMMessagesSkipped = dmMsgsSkipped

	// Feeds.
	existingFeeds := make(map[string]bool)
	for _, feed := range s.store.ListFeeds() {
		if feed.AccountID == current.ID {
			existingFeeds[strings.ToLower(strings.TrimSpace(feed.URL))] = true
		}
	}
	for _, rawURL := range doc.Feeds {
		url := strings.TrimSpace(rawURL)
		if url == "" {
			continue
		}
		if existingFeeds[strings.ToLower(url)] {
			summary.FeedsSkipped++
			continue
		}
		if s.feeds == nil {
			errs = append(errs, fmt.Sprintf("feed %s skipped: feeds are not enabled", url))
			summary.FeedsSkipped++
			continue
		}
		if _, ferr := s.feeds.Add(ctx, current.ID, url); ferr != nil {
			errs = append(errs, fmt.Sprintf("feed %s: %v", url, ferr))
			summary.FeedsSkipped++
			continue
		}
		existingFeeds[strings.ToLower(url)] = true
		summary.Feeds++
	}

	// Timeline views.
	viewCount := len(s.store.ListTimelineViews(current.ID))
	existingNames := make(map[string]bool)
	for _, v := range s.store.ListTimelineViews(current.ID) {
		existingNames[strings.ToLower(strings.TrimSpace(v.Name))] = true
	}
	for i, ev := range doc.TimelineViews {
		if viewCount >= maxTimelineViewsPerUser {
			errs = append(errs, fmt.Sprintf("timeline view %q skipped: too many saved views", ev.Name))
			summary.TimelineViewsSkipped++
			continue
		}
		name, nerr := validateTimelineViewName(ev.Name)
		if nerr != nil {
			errs = append(errs, fmt.Sprintf("timeline view %d skipped: %v", i, nerr))
			summary.TimelineViewsSkipped++
			continue
		}
		protocols, perr := parseTimelineViewProtocols(ev.Protocols)
		if perr != nil {
			errs = append(errs, fmt.Sprintf("timeline view %q skipped: %v", name, perr))
			summary.TimelineViewsSkipped++
			continue
		}
		if existingNames[strings.ToLower(name)] {
			summary.TimelineViewsSkipped++
			continue
		}
		view := &model.TimelineView{
			ID:        model.NewID("view"),
			AccountID: current.ID,
			Name:      name,
			Protocols: protocols,
			CreatedAt: now,
		}
		if aerr := s.store.AddTimelineView(view); aerr != nil {
			errs = append(errs, fmt.Sprintf("timeline view %q: %v", name, aerr))
			summary.TimelineViewsSkipped++
			continue
		}
		existingNames[strings.ToLower(name)] = true
		viewCount++
		summary.TimelineViews++
	}

	// Following targets.
	existingFollowing := make(map[string]bool)
	for _, f := range s.store.ListFollowing(current.ID) {
		if target := exportFollowTarget(f.Followee); target != "" {
			existingFollowing[strings.ToLower(target)] = true
		}
	}
	for _, rawTarget := range doc.Following {
		target := strings.TrimSpace(rawTarget)
		if target == "" {
			continue
		}
		if existingFollowing[strings.ToLower(target)] {
			summary.FollowingSkipped++
			continue
		}
		if _, ferr := s.router.Follow(ctx, current.ID, target); ferr != nil {
			errs = append(errs, fmt.Sprintf("follow %s: %v", target, ferr))
			summary.FollowingSkipped++
			continue
		}
		existingFollowing[strings.ToLower(target)] = true
		summary.Following++
	}

	if summary.Posts > 0 {
		s.hub.publish("refresh", map[string]any{"topic": "posts", "account_id": current.ID})
	}
	if summary.Feeds > 0 {
		s.hub.publish("refresh", map[string]any{"topic": "feeds"})
	}
	if summary.Profile {
		s.hub.publish("refresh", map[string]any{"topic": "accounts", "account_id": current.ID})
	}
	if summary.Media > 0 {
		s.hub.publish("refresh", map[string]any{"topic": "media", "account_id": current.ID})
	}
	if summary.DMMessages > 0 || summary.DMConversations > 0 {
		s.hub.publish("refresh", map[string]any{"topic": "dm", "account_id": current.ID})
	}
	return accountImportResponse{
		Account:          s.accountView(account),
		Imported:         summary,
		Errors:           errs,
		DMUnmatchedPeers: unmatchedPeers,
	}, nil
}

// handleImportAccount restores an archive created by handleExportAccount into
// the authenticated account.
func (s *Server) handleImportAccount(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxAccountImportBytes+1))
	if err != nil {
		s.writeError(w, newInvalidInput("could not read archive"))
		return
	}
	doc, perr := parseAccountArchive(raw)
	if perr != nil {
		s.writeError(w, perr)
		return
	}
	resp, ierr := s.importAccountDocument(r.Context(), current, doc)
	if ierr != nil {
		s.writeError(w, ierr)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func importPostKey(content string, createdAt time.Time, visibility model.Visibility) string {
	return content + "\x00" + createdAt.UTC().Format(time.RFC3339Nano) + "\x00" + string(visibility)
}
