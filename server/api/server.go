// Package api implements the KNOTIA HTTP REST API (v1).
package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

const maxRequestBody = 1 << 20 // 1 MiB

var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{1,29}$`)

// RouteRegistrar is implemented by subsystems that mount their own HTTP routes
// on the server mux (for example the KNP service).
type RouteRegistrar interface {
	Register(mux *http.ServeMux)
}

// Server wires the HTTP API to the store and interoperability layer.
type Server struct {
	store      *store.Memory
	router     *interop.Router
	caps       *interop.CapabilityManager
	resolver   *interop.IdentityResolver
	domain     string
	corsOrigin string
	logger     *slog.Logger
	clock      func() time.Time
	knp        RouteRegistrar
	webDir     string
}

// SetKNP registers the KNP HTTP endpoints (discovery, keys, inbox, users,
// objects, followers) alongside the REST API.
func (s *Server) SetKNP(r RouteRegistrar) {
	s.knp = r
}

// SetWebDir enables serving the built SvelteKit web client (SPA with fallback
// to index.html) from dir. API, KNP and discovery routes take precedence.
func (s *Server) SetWebDir(dir string) {
	s.webDir = dir
}

// New creates an API server.
func New(
	st *store.Memory,
	router *interop.Router,
	caps *interop.CapabilityManager,
	resolver *interop.IdentityResolver,
	domain, corsOrigin string,
	logger *slog.Logger,
	clock func() time.Time,
) *Server {
	if clock == nil {
		clock = time.Now
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{
		store:      st,
		router:     router,
		caps:       caps,
		resolver:   resolver,
		domain:     domain,
		corsOrigin: corsOrigin,
		logger:     logger,
		clock:      clock,
	}
}

// Handler returns the HTTP handler with all routes and middleware.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /api/v1/capabilities", s.handleCapabilities)

	mux.HandleFunc("GET /api/v1/accounts", s.handleListAccounts)
	mux.HandleFunc("POST /api/v1/accounts", s.handleCreateAccount)
	mux.HandleFunc("GET /api/v1/accounts/{id}", s.handleGetAccount)
	mux.HandleFunc("GET /api/v1/accounts/{id}/identities", s.handleListIdentities)
	mux.HandleFunc("POST /api/v1/accounts/{id}/identities", s.handleLinkIdentity)

	mux.HandleFunc("GET /api/v1/timeline", s.handleTimeline)
	mux.HandleFunc("POST /api/v1/posts", s.handleCreatePost)
	mux.HandleFunc("GET /api/v1/posts/{id}", s.handleGetPost)
	mux.HandleFunc("DELETE /api/v1/posts/{id}", s.handleDeletePost)
	mux.HandleFunc("POST /api/v1/posts/{id}/reply", s.handleReply)
	mux.HandleFunc("POST /api/v1/posts/{id}/like", s.handleLike)
	mux.HandleFunc("POST /api/v1/posts/{id}/react", s.handleReact)
	mux.HandleFunc("POST /api/v1/posts/{id}/repost", s.handleRepost)

	mux.HandleFunc("POST /api/v1/follows", s.handleFollow)
	mux.HandleFunc("GET /api/v1/search", s.handleSearch)
	mux.HandleFunc("GET /api/v1/notifications", s.handleNotifications)
	mux.HandleFunc("POST /api/v1/notifications/read", s.handleNotificationsRead)
	mux.HandleFunc("GET /api/v1/deliveries", s.handleDeliveries)

	if s.knp != nil {
		s.knp.Register(mux)
	}
	if s.webDir != "" {
		mux.Handle("/", staticHandler(s.webDir))
	}

	return s.middleware(mux)
}

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.corsOrigin != "" {
			w.Header().Set("Access-Control-Allow-Origin", s.corsOrigin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ---- DTOs ----

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type errorResponse struct {
	Error errorDetail `json:"error"`
}

type accountView struct {
	*model.Account
	LinkedIdentities []model.LinkedIdentity `json:"linked_identities"`
}

type postView struct {
	model.Post
	Reactions model.ReactionSummary `json:"reactions"`
}

// ---- Handlers ----

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"service": "knotia",
		"version": "0.1.0",
		"time":    s.clock().UTC(),
	})
}

func (s *Server) handleCapabilities(w http.ResponseWriter, r *http.Request) {
	matrix, err := s.caps.Matrix(r.Context())
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"capabilities": matrix})
}

func (s *Server) handleCreateAccount(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Bio         string `json:"bio"`
		AvatarURL   string `json:"avatar_url"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if !usernamePattern.MatchString(req.Username) {
		s.writeError(w, fmt.Errorf("%w: username must match %s", interop.ErrInvalidInput, usernamePattern.String()))
		return
	}
	display := strings.TrimSpace(req.DisplayName)
	if display == "" {
		display = req.Username
	}
	account := &model.Account{
		ID:          model.NewID("user"),
		Username:    req.Username,
		Handle:      "@" + strings.ToLower(req.Username) + "@" + s.domain,
		DisplayName: display,
		Bio:         req.Bio,
		AvatarURL:   req.AvatarURL,
		CreatedAt:   s.clock().UTC(),
	}
	if err := s.store.CreateAccount(account); err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, accountView{Account: account, LinkedIdentities: []model.LinkedIdentity{}})
}

func (s *Server) handleListAccounts(w http.ResponseWriter, r *http.Request) {
	accounts := s.store.ListAccounts()
	views := make([]accountView, 0, len(accounts))
	for i := range accounts {
		views = append(views, s.accountView(&accounts[i]))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"accounts": views,
		"count":    len(views),
		"domain":   s.domain,
	})
}

func (s *Server) handleGetAccount(w http.ResponseWriter, r *http.Request) {
	account, err := s.findAccount(r.PathValue("id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.accountView(account))
}

func (s *Server) handleListIdentities(w http.ResponseWriter, r *http.Request) {
	account, err := s.findAccount(r.PathValue("id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	identities := s.store.ListIdentities(account.ID)
	writeJSON(w, http.StatusOK, map[string]any{"identities": identities, "count": len(identities)})
}

func (s *Server) handleLinkIdentity(w http.ResponseWriter, r *http.Request) {
	account, err := s.findAccount(r.PathValue("id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	var req struct {
		Protocol   string      `json:"protocol"`
		Identifier string      `json:"identifier"`
		Proof      model.Proof `json:"proof"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	protocol := model.Protocol(strings.ToLower(strings.TrimSpace(req.Protocol)))
	if !protocol.Valid() || protocol == model.ProtocolKnotia {
		s.writeError(w, fmt.Errorf("%w: protocol must be an external protocol", interop.ErrInvalidInput))
		return
	}
	if strings.TrimSpace(req.Identifier) == "" {
		s.writeError(w, fmt.Errorf("%w: identifier is required", interop.ErrInvalidInput))
		return
	}
	a, ok := s.registryAdapter(protocol)
	if !ok {
		s.writeError(w, &interop.CapabilityError{Protocol: protocol, Reason: "no adapter registered for this protocol"})
		return
	}
	verifier, ok := a.(adapter.ProofVerifier)
	if !ok {
		s.writeError(w, fmt.Errorf("%w: proof verification for %s is not available in this build", adapter.ErrNotImplemented, protocol.DisplayName()))
		return
	}
	if err := verifier.VerifyOwnership(r.Context(), req.Identifier, req.Proof); err != nil {
		s.writeError(w, fmt.Errorf("%w: ownership proof failed: %v", interop.ErrInvalidInput, err))
		return
	}
	now := s.clock().UTC()
	li := &model.LinkedIdentity{
		ID:            model.NewID("identity"),
		AccountID:     account.ID,
		Protocol:      protocol,
		Identifier:    req.Identifier,
		DisplayHandle: req.Identifier,
		Proof:         req.Proof,
		Verified:      true,
		CreatedAt:     now,
		VerifiedAt:    &now,
	}
	if parsed, err := s.resolver.Parse(req.Identifier); err == nil {
		li.Instance = parsed.Instance
		if parsed.Handle != "" {
			li.DisplayHandle = parsed.Handle
		}
	}
	if err := s.store.AddIdentity(li); err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, li)
}

func (s *Server) handleTimeline(w http.ResponseWriter, r *http.Request) {
	limit := queryInt(r, "limit", 50, 1, 200)
	protocol := model.Protocol(strings.ToLower(strings.TrimSpace(r.URL.Query().Get("protocol"))))
	if protocol != "" && !protocol.Valid() {
		s.writeError(w, fmt.Errorf("%w: unknown protocol %q", interop.ErrInvalidInput, protocol))
		return
	}
	posts := s.store.ListTimeline(limit, protocol)
	views := s.postViews(posts)
	writeJSON(w, http.StatusOK, map[string]any{"posts": views, "count": len(views)})
}

func (s *Server) handleCreatePost(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AccountID      string             `json:"account_id"`
		Content        string             `json:"content"`
		ContentWarning string             `json:"content_warning"`
		Visibility     string             `json:"visibility"`
		Attachments    []model.Attachment `json:"attachments"`
		Tags           []model.Tag        `json:"tags"`
		Mentions       []string           `json:"mentions"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	res, err := s.router.CreatePost(r.Context(), req.AccountID, interop.PublishInput{
		Content:        req.Content,
		ContentWarning: req.ContentWarning,
		Visibility:     model.Visibility(req.Visibility),
		Attachments:    req.Attachments,
		Tags:           req.Tags,
		Mentions:       req.Mentions,
	})
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"post":       s.postView(res.Post),
		"deliveries": res.Deliveries,
	})
}

func (s *Server) handleGetPost(w http.ResponseWriter, r *http.Request) {
	post, err := s.store.GetPost(r.PathValue("id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	if post.Deleted {
		s.writeError(w, interop.ErrNotFound)
		return
	}
	writeJSON(w, http.StatusOK, s.postView(*post))
}

func (s *Server) handleDeletePost(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AccountID string `json:"account_id"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if err := s.router.DeletePost(r.Context(), req.AccountID, r.PathValue("id")); err != nil {
		s.writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleReply(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AccountID  string `json:"account_id"`
		Content    string `json:"content"`
		Visibility string `json:"visibility"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	res, err := s.router.Reply(r.Context(), req.AccountID, r.PathValue("id"), req.Content, req.Visibility)
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"post":       s.postView(res.Post),
		"deliveries": res.Deliveries,
	})
}

type interactionRequest struct {
	AccountID string `json:"account_id"`
	Emoji     string `json:"emoji,omitempty"`
}

func (s *Server) handleLike(w http.ResponseWriter, r *http.Request) {
	s.handleInteraction(w, r, "like")
}

func (s *Server) handleReact(w http.ResponseWriter, r *http.Request) {
	s.handleInteraction(w, r, "react")
}

func (s *Server) handleRepost(w http.ResponseWriter, r *http.Request) {
	s.handleInteraction(w, r, "repost")
}

func (s *Server) handleInteraction(w http.ResponseWriter, r *http.Request, kind string) {
	var req interactionRequest
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	postID := r.PathValue("id")
	var (
		res *interop.InteractionResult
		err error
	)
	switch kind {
	case "like":
		res, err = s.router.Like(r.Context(), req.AccountID, postID)
	case "react":
		res, err = s.router.React(r.Context(), req.AccountID, postID, req.Emoji)
	case "repost":
		res, err = s.router.Repost(r.Context(), req.AccountID, postID)
	default:
		err = interop.ErrInvalidInput
	}
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"reaction": res.Reaction,
		"delivery": res.Delivery,
		"summary":  s.store.SummarizeReactions(postID),
	})
}

func (s *Server) handleFollow(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AccountID string `json:"account_id"`
		Target    string `json:"target"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	res, err := s.router.Follow(r.Context(), req.AccountID, req.Target)
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"follow":   res.Follow,
		"delivery": res.Delivery,
	})
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	limit := queryInt(r, "limit", 50, 1, 200)
	posts := s.store.SearchPosts(q, limit)
	views := s.postViews(posts)
	writeJSON(w, http.StatusOK, map[string]any{
		"query": q,
		"scope": "local",
		"posts": views,
		"count": len(views),
	})
}

func (s *Server) handleNotifications(w http.ResponseWriter, r *http.Request) {
	accountID := strings.TrimSpace(r.URL.Query().Get("account_id"))
	if accountID == "" {
		s.writeError(w, fmt.Errorf("%w: account_id query parameter is required", interop.ErrInvalidInput))
		return
	}
	if _, err := s.store.GetAccount(accountID); err != nil {
		s.writeError(w, err)
		return
	}
	notifications := s.store.ListNotifications(accountID)
	writeJSON(w, http.StatusOK, map[string]any{
		"notifications": notifications,
		"count":         len(notifications),
	})
}

func (s *Server) handleNotificationsRead(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AccountID string `json:"account_id"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if _, err := s.store.GetAccount(req.AccountID); err != nil {
		s.writeError(w, err)
		return
	}
	s.store.MarkNotificationsRead(req.AccountID)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeliveries(w http.ResponseWriter, r *http.Request) {
	accountID := strings.TrimSpace(r.URL.Query().Get("account_id"))
	deliveries := s.store.ListDeliveries(accountID)
	writeJSON(w, http.StatusOK, map[string]any{
		"deliveries": deliveries,
		"count":      len(deliveries),
	})
}

// ---- Helpers ----

func (s *Server) registryAdapter(p model.Protocol) (adapter.Adapter, bool) {
	return s.router.Adapter(p)
}

func (s *Server) accountView(a *model.Account) accountView {
	identities := s.store.ListIdentities(a.ID)
	if identities == nil {
		identities = []model.LinkedIdentity{}
	}
	return accountView{Account: a, LinkedIdentities: identities}
}

func (s *Server) findAccount(idOrHandle string) (*model.Account, error) {
	v := strings.TrimSpace(idOrHandle)
	if strings.HasPrefix(v, "urn:knotia:") {
		return s.store.GetAccount(v)
	}
	return s.store.GetAccountByHandle(v)
}

func (s *Server) postView(p model.Post) postView {
	return postView{Post: p, Reactions: s.store.SummarizeReactions(p.ID)}
}

func (s *Server) postViews(posts []model.Post) []postView {
	out := make([]postView, 0, len(posts))
	for _, p := range posts {
		out = append(out, s.postView(p))
	}
	return out
}

func (s *Server) decodeJSON(r *http.Request, dst any) error {
	body := io.LimitReader(r.Body, maxRequestBody)
	dec := json.NewDecoder(body)
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("%w: request body is empty", interop.ErrInvalidInput)
		}
		return fmt.Errorf("%w: invalid JSON body: %v", interop.ErrInvalidInput, err)
	}
	return nil
}

func (s *Server) writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	code := "internal_error"

	var capErr *interop.CapabilityError
	switch {
	case errors.Is(err, interop.ErrPrivacy), errors.Is(err, adapter.ErrVisibilityUnsupported):
		status, code = http.StatusUnprocessableEntity, "privacy_restricted"
	case errors.As(err, &capErr), errors.Is(err, adapter.ErrCapabilityUnsupported):
		status, code = http.StatusUnprocessableEntity, "capability_unsupported"
	case errors.Is(err, adapter.ErrNotImplemented):
		status, code = http.StatusNotImplemented, "not_implemented"
	case errors.Is(err, adapter.ErrUnauthorized):
		status, code = http.StatusBadGateway, "adapter_unauthorized"
	case errors.Is(err, adapter.ErrNotFound), errors.Is(err, store.ErrNotFound), errors.Is(err, interop.ErrNotFound):
		status, code = http.StatusNotFound, "not_found"
	case errors.Is(err, store.ErrConflict), errors.Is(err, interop.ErrConflict):
		status, code = http.StatusConflict, "conflict"
	case errors.Is(err, store.ErrForbidden), errors.Is(err, interop.ErrForbidden):
		status, code = http.StatusForbidden, "forbidden"
	case errors.Is(err, interop.ErrInvalidInput), errors.Is(err, interop.ErrLocal):
		status, code = http.StatusBadRequest, "invalid_input"
	default:
		s.logger.Error("unhandled API error", "err", err)
	}
	writeJSON(w, status, errorResponse{Error: errorDetail{Code: code, Message: err.Error()}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func queryInt(r *http.Request, key string, def, min, max int) int {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	if n < min {
		return min
	}
	if n > max {
		return max
	}
	return n
}
