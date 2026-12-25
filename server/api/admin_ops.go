package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

// StatePersister persists the current in-memory store state to its configured
// backend (JSON file or PostgreSQL) after a restore.
type StatePersister func(ctx context.Context) error

const (
	maxBackupBytes = 96 << 20 // 96 MiB, same ceiling as account archives
)

var (
	restoreMu       sync.Mutex
	restoreInFlight bool
)

// SetStatePersister installs the hook used to persist restored snapshots.
func (s *Server) SetStatePersister(persist StatePersister) {
	s.statePersister = persist
}

func (s *Server) maintenanceEnabled() bool {
	v := s.effectiveSettings()["maintenance_mode"]
	return strings.EqualFold(strings.TrimSpace(v), "true") || v == "1"
}

func (s *Server) maintenanceMessage() string {
	if v := strings.TrimSpace(s.effectiveSettings()["maintenance_message"]); v != "" {
		return v
	}
	return "現在メンテナンス中です。しばらくしてから再度アクセスしてください。"
}

func isMaintenanceAllowedPath(path string, method string) bool {
	if !strings.HasPrefix(path, "/api/") {
		return true
	}
	if method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions {
		return true
	}
	switch {
	case path == "/api/v1/auth/login",
		path == "/api/v1/auth/password-reset",
		path == "/api/v1/auth/logout",
		path == "/api/v1/auth/passkeys/login/begin",
		path == "/api/v1/auth/passkeys/login/finish",
		path == "/healthz",
		strings.HasPrefix(path, "/api/v1/atproto/oauth/callback"):
		return true
	}
	return false
}

func (s *Server) isAdminAuthenticated(r *http.Request) bool {
	acct, err := s.authenticate(r)
	return err == nil && model.IsAdminRole(acct.Role)
}

func (s *Server) handleMaintenanceCheck(w http.ResponseWriter, r *http.Request, next http.Handler) {
	if s.maintenanceEnabled() && !isMaintenanceAllowedPath(r.URL.Path, r.Method) && !s.isAdminAuthenticated(r) {
		w.Header().Set("Retry-After", "600")
		s.writeError(w, newAPIError(http.StatusServiceUnavailable, "maintenance_mode", s.maintenanceMessage()))
		return
	}
	next.ServeHTTP(w, r)
}

// handleAdminSetMaintenance enables or disables maintenance mode (runtime).
func (s *Server) handleAdminSetMaintenance(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if !s.requireAdminReauth(w, r, current) {
		return
	}
	var req struct {
		Enabled *bool  `json:"enabled"`
		Message string `json:"message"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if req.Enabled == nil {
		s.writeError(w, newInvalidInput("enabled is required"))
		return
	}
	msg := strings.TrimSpace(req.Message)
	if len([]rune(msg)) > 300 {
		s.writeError(w, newInvalidInput("message must be at most 300 characters"))
		return
	}
	if s.settingsStore == nil {
		s.writeError(w, newAPIError(http.StatusNotImplemented, "not_implemented", "admin settings are not configured"))
		return
	}
	stored := s.settingsStore.All()
	stored["maintenance_mode"] = fmt.Sprintf("%t", *req.Enabled)
	if msg != "" {
		stored["maintenance_message"] = msg
	}
	if err := s.settingsStore.Replace(stored); err != nil {
		s.writeError(w, err)
		return
	}
	action := "maintenance.disable"
	if *req.Enabled {
		action = "maintenance.enable"
	}
	s.audit(current, action, "instance", "", msg)
	s.hub.publish("refresh", map[string]any{"topic": "settings"})
	writeJSON(w, http.StatusOK, map[string]any{
		"maintenance_mode":    *req.Enabled,
		"maintenance_message": s.maintenanceMessage(),
	})
}

// ---- Settings reset / export / import ----

func secretSettingKeys() map[string]bool {
	out := map[string]bool{}
	for _, def := range adminSettingDefs() {
		if def.Type == "password" {
			out[def.Key] = true
		}
	}
	return out
}

func (s *Server) applySettingsCandidate(old, candidate map[string]string) error {
	merged := make(map[string]string, len(s.settingsDefaults)+len(candidate))
	for k, v := range s.settingsDefaults {
		merged[k] = v
	}
	for k, v := range candidate {
		merged[k] = v
	}
	if s.settingsStore == nil {
		return nil
	}
	if err := s.settingsStore.Replace(candidate); err != nil {
		return err
	}
	if s.settingsApply != nil {
		if err := s.settingsApply(merged); err != nil {
			_ = s.settingsStore.Replace(old)
			return err
		}
	}
	return nil
}

func (s *Server) handleAdminResetSettings(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if s.settingsStore == nil {
		s.writeError(w, newAPIError(http.StatusNotImplemented, "not_implemented", "admin settings are not configured"))
		return
	}
	var req struct {
		Keys []string `json:"keys"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if (len(req.Keys) == 0 || len(req.Keys) > 1) && !s.requireAdminReauth(w, r, current) {
		return
	}
	defs := adminSettingDefs()
	byKey := make(map[string]settingDef, len(defs))
	for _, def := range defs {
		byKey[def.Key] = def
	}
	if len(req.Keys) == 0 {
		for _, def := range defs {
			if !def.Required && def.Key != "maintenance_mode" {
				req.Keys = append(req.Keys, def.Key)
			}
		}
	}
	old := s.settingsStore.All()
	candidate := make(map[string]string, len(old))
	for k, v := range old {
		candidate[k] = v
	}
	reset := make([]string, 0, len(req.Keys))
	seen := map[string]bool{}
	for _, key := range req.Keys {
		if seen[key] {
			continue
		}
		seen[key] = true
		if _, ok := byKey[key]; !ok {
			s.writeError(w, newInvalidInput(fmt.Sprintf("unknown setting %q", key)))
			return
		}
		delete(candidate, key)
		reset = append(reset, key)
	}
	if err := s.applySettingsCandidate(old, candidate); err != nil {
		s.writeError(w, newInvalidInput(err.Error()))
		return
	}
	s.audit(current, "settings.reset", "instance", "", strings.Join(reset, ", "))
	s.hub.publish("refresh", map[string]any{"topic": "settings"})
	writeJSON(w, http.StatusOK, s.settingsResponse())
}

type settingsExportDoc struct {
	Format     string            `json:"format"`
	Version    int               `json:"version"`
	ExportedAt time.Time         `json:"exported_at"`
	Values     map[string]string `json:"values"`
	Excluded   []string          `json:"excluded"`
}

func (s *Server) handleAdminExportSettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	secret := secretSettingKeys()
	values := map[string]string{}
	if s.settingsStore != nil {
		for k, v := range s.settingsStore.All() {
			if secret[k] {
				continue
			}
			values[k] = v
		}
	}
	excluded := make([]string, 0, len(secret))
	for k := range secret {
		excluded = append(excluded, k)
	}
	doc := settingsExportDoc{
		Format:     "knotia-settings",
		Version:    1,
		ExportedAt: s.clock().UTC(),
		Values:     values,
		Excluded:   excluded,
	}
	w.Header().Set("Content-Disposition", `attachment; filename="knotia-settings-export.json"`)
	writeJSON(w, http.StatusOK, doc)
}

func (s *Server) handleAdminImportSettings(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if s.settingsStore == nil {
		s.writeError(w, newAPIError(http.StatusNotImplemented, "not_implemented", "admin settings are not configured"))
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		s.writeError(w, newInvalidInput("could not read import body"))
		return
	}
	// Accept either the exported document or a raw {"values": {...}} object.
	var doc struct {
		Format string            `json:"format"`
		Values map[string]string `json:"values"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		s.writeError(w, newInvalidInput("invalid JSON settings document"))
		return
	}
	if doc.Format != "" && doc.Format != "knotia-settings" {
		s.writeError(w, newInvalidInput("unsupported settings format"))
		return
	}
	if len(doc.Values) == 0 {
		s.writeError(w, newInvalidInput("values is required and must not be empty"))
		return
	}
	defs := adminSettingDefs()
	byKey := make(map[string]settingDef, len(defs))
	for _, def := range defs {
		byKey[def.Key] = def
	}
	secret := secretSettingKeys()
	old := s.settingsStore.All()
	candidate := make(map[string]string, len(old))
	for k, v := range old {
		candidate[k] = v
	}
	imported, skipped := 0, 0
	keys := make([]string, 0, len(doc.Values))
	for key, raw := range doc.Values {
		keys = append(keys, key)
		def, exists := byKey[key]
		if !exists {
			s.writeError(w, newInvalidInput(fmt.Sprintf("unknown setting %q", key)))
			return
		}
		if secret[key] {
			skipped++
			continue
		}
		normalized, err := normalizeSettingValue(def, raw)
		if err != nil {
			s.writeError(w, err)
			return
		}
		if normalized == s.settingsDefaults[key] {
			delete(candidate, key)
		} else {
			candidate[key] = normalized
		}
		imported++
	}
	if err := s.applySettingsCandidate(old, candidate); err != nil {
		s.writeError(w, newInvalidInput(err.Error()))
		return
	}
	s.audit(current, "settings.import", "instance", "", fmt.Sprintf("imported=%d skipped_secret=%d", imported, skipped))
	s.hub.publish("refresh", map[string]any{"topic": "settings"})
	out := s.settingsResponse()
	out["imported"] = imported
	out["skipped_secret"] = skipped
	writeJSON(w, http.StatusOK, out)
}

// ---- Snapshot backup / restore ----

type backupSummary struct {
	Accounts int `json:"accounts"`
	Posts    int `json:"posts"`
	Media    int `json:"media"`
	Size     int `json:"size"`
}

func decodeBackupSnapshot(data []byte) (snapshotProbe, error) {
	// Validate against a temporary store so invalid or wrong-version files do
	// not touch live state.
	probeStore := store.NewMemory()
	if err := probeStore.LoadFromJSON(data); err != nil {
		return snapshotProbe{}, err
	}
	return snapshotProbe{
		accounts: len(probeStore.ListAccounts()),
		posts:    len(probeStore.ListTimeline(0, "")),
	}, nil
}

type snapshotProbe struct {
	accounts int
	posts    int
}

func (s *Server) handleAdminBackupDownload(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	data, err := s.store.SnapshotJSON()
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.audit(current, "backup.export", "instance", "", fmt.Sprintf("bytes=%d", len(data)))
	filename := fmt.Sprintf("knotia-backup-%s.json", s.clock().UTC().Format("20060102-150405"))
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleAdminBackupRestore(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if !s.requireAdminReauth(w, r, current) {
		return
	}
	restoreMu.Lock()
	if restoreInFlight {
		restoreMu.Unlock()
		s.writeError(w, newAPIError(http.StatusConflict, "conflict", "a restore is already in progress"))
		return
	}
	restoreInFlight = true
	restoreMu.Unlock()
	defer func() {
		restoreMu.Lock()
		restoreInFlight = false
		restoreMu.Unlock()
	}()

	// Bound restore bodies by the same 96 MiB limit used for account archives.
	r.Body = http.MaxBytesReader(w, r.Body, maxBackupBytes)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		s.writeError(w, newInvalidInput("backup file exceeds the 96 MiB limit or could not be read"))
		return
	}
	confirm := strings.TrimSpace(r.Header.Get("X-Restore-Confirm"))
	var doc struct {
		Confirm string          `json:"confirm"`
		Restore json.RawMessage `json:"snapshot"`
	}
	if len(raw) > 0 && raw[0] == '{' {
		if err := json.Unmarshal(raw, &doc); err == nil && (doc.Confirm != "" || len(doc.Restore) > 0) {
			if confirm == "" {
				confirm = strings.TrimSpace(doc.Confirm)
			}
			if len(doc.Restore) > 0 {
				raw = doc.Restore
			}
		}
	}
	if confirm != "RESTORE" {
		s.writeError(w, newInvalidInput(`confirm must be "RESTORE" to apply a snapshot`))
		return
	}
	probe, err := decodeBackupSnapshot(raw)
	if err != nil {
		s.writeError(w, fmt.Errorf("%w: invalid snapshot: %v", interop.ErrInvalidInput, err))
		return
	}
	// Re-apply state into memory; the caller's admin session may be replaced by
	// whatever sessions exist in the backup, so the response tells them to sign
	// in again if needed.
	if err := s.store.LoadFromJSON(raw); err != nil {
		s.writeError(w, fmt.Errorf("%w: %v", interop.ErrInvalidInput, err))
		return
	}
	accounts := s.store.ListAccounts()
	restoredUsers := len(accounts)
	postCount := len(s.store.ListTimeline(0, ""))
	if s.statePersister != nil {
		if err := s.statePersister(r.Context()); err != nil {
			s.logger.Error("failed to persist restored snapshot", "err", err)
		}
	}
	s.audit(current, "backup.restore", "instance", "", fmt.Sprintf("accounts=%d posts=%d", probe.accounts, probe.posts))
	s.hub.publish("refresh", map[string]any{"topic": "admin"})
	writeJSON(w, http.StatusOK, map[string]any{
		"status":   "ok",
		"accounts": restoredUsers,
		"posts":    postCount,
		"note":     "スナップショットを復元しました。復元前の管理者アカウントがバックアップに含まれていない場合は、再度ログインし直してください。",
	})
}

// ---- Media usage & orphan cleanup ----

type mediaTypeStat struct {
	Kind  string `json:"kind"`
	Count int    `json:"count"`
	Bytes int64  `json:"bytes"`
}

type adminMediaStatsResponse struct {
	Storage         string          `json:"storage"`
	Count           int             `json:"count"`
	TotalBytes      int64           `json:"total_bytes"`
	ReferencedCount int             `json:"referenced_count"`
	ReferencedBytes int64           `json:"referenced_bytes"`
	OrphanCount     int             `json:"orphan_count"`
	OrphanBytes     int64           `json:"orphan_bytes"`
	OldestOrphanAt  *string         `json:"oldest_orphan_at,omitempty"`
	Types           []mediaTypeStat `json:"types"`
}

func (s *Server) collectOrphanMedia(olderThan time.Duration, now time.Time) (adminMediaStatsResponse, []model.Media) {
	used := s.store.ReferencedMediaIDs()
	items := s.store.ListAllMedia()
	stats := adminMediaStatsResponse{Count: len(items)}
	if s.mediaStorage != nil {
		stats.Storage = s.mediaStorage.Name()
	}
	var oldest *string
	candidates := make([]model.Media, 0)
	typeTotals := make(map[string]*mediaTypeStat, len(mediaKindOrder))
	for _, kind := range mediaKindOrder {
		typeTotals[kind] = &mediaTypeStat{Kind: kind}
	}
	for _, m := range items {
		stats.TotalBytes += m.Size
		if bucket, ok := typeTotals[mediaKind(m.ContentType)]; ok {
			bucket.Count++
			bucket.Bytes += m.Size
		}
		if used[m.ID] {
			stats.ReferencedCount++
			stats.ReferencedBytes += m.Size
			continue
		}
		if olderThan > 0 && now.Sub(m.CreatedAt) < olderThan {
			continue
		}
		stats.OrphanCount++
		stats.OrphanBytes += m.Size
		candidates = append(candidates, m)
		ts := m.CreatedAt.UTC().Format(time.RFC3339)
		if oldest == nil || ts < *oldest {
			v := ts
			oldest = &v
		}
	}
	stats.OldestOrphanAt = oldest
	stats.Types = make([]mediaTypeStat, 0, len(mediaKindOrder))
	for _, kind := range mediaKindOrder {
		stats.Types = append(stats.Types, *typeTotals[kind])
	}
	return stats, candidates
}

func (s *Server) handleAdminMediaStats(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	stats, _ := s.collectOrphanMedia(0, s.clock().UTC())
	writeJSON(w, http.StatusOK, stats)
}

// deleteMediaObject removes a media storage object and its metadata. The
// storage blob is deleted first so metadata is only removed on success.
func (s *Server) deleteMediaObject(ctx context.Context, m model.Media) bool {
	if s.mediaStorage != nil {
		if err := s.mediaStorage.Delete(ctx, mediaKey(&m)); err != nil {
			s.logger.Warn("failed to delete media object", "id", m.ID, "err", err)
			return false
		}
	}
	if err := s.store.DeleteMediaAsAdmin(m.ID); err != nil {
		return false
	}
	return true
}

const maxSelectedMediaDeletes = 500

func (s *Server) handleAdminCleanupOrphanMedia(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if !s.requireAdminReauth(w, r, current) {
		return
	}
	var req struct {
		Confirm        bool     `json:"confirm"`
		OlderThanHours int      `json:"older_than_hours"`
		IDs            []string `json:"ids"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if !req.Confirm {
		s.writeError(w, newInvalidInput("confirm=true is required to delete orphan media"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	deleted, skipped, bytesFreed := 0, 0, int64(0)
	if len(req.IDs) > 0 {
		// Explicit selection: delete only the requested IDs that still exist
		// and are unreferenced; referenced or missing IDs are skipped.
		seen := make(map[string]bool, len(req.IDs))
		ids := make([]string, 0, len(req.IDs))
		for _, raw := range req.IDs {
			id := strings.TrimSpace(raw)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			ids = append(ids, id)
		}
		if len(ids) > maxSelectedMediaDeletes {
			s.writeError(w, newInvalidInput(fmt.Sprintf("too many media ids (max %d)", maxSelectedMediaDeletes)))
			return
		}
		referenced := s.store.ReferencedMediaIDs()
		for _, id := range ids {
			m, err := s.store.GetMedia(id)
			if err != nil {
				skipped++
				continue
			}
			if referenced[m.ID] {
				skipped++
				continue
			}
			if !s.deleteMediaObject(ctx, *m) {
				skipped++
				continue
			}
			deleted++
			bytesFreed += m.Size
		}
		s.audit(current, "media.cleanup_selected", "instance", "",
			fmt.Sprintf("deleted=%d skipped=%d bytes=%d requested=%d", deleted, skipped, bytesFreed, len(ids)))
		stats, _ := s.collectOrphanMedia(0, s.clock().UTC())
		writeJSON(w, http.StatusOK, map[string]any{
			"mode":        "selected",
			"deleted":     deleted,
			"skipped":     skipped,
			"bytes_freed": bytesFreed,
			"stats":       stats,
		})
		return
	}
	olderThan := time.Duration(0)
	if req.OlderThanHours > 0 {
		olderThan = time.Duration(req.OlderThanHours) * time.Hour
	}
	_, candidates := s.collectOrphanMedia(olderThan, s.clock().UTC())
	for i := range candidates {
		m := candidates[i]
		if !s.deleteMediaObject(ctx, m) {
			continue
		}
		deleted++
		bytesFreed += m.Size
	}
	s.audit(current, "media.cleanup_orphans", "instance", "",
		fmt.Sprintf("deleted=%d bytes=%d older_than_hours=%d", deleted, bytesFreed, req.OlderThanHours))
	stats, _ := s.collectOrphanMedia(0, s.clock().UTC())
	writeJSON(w, http.StatusOK, map[string]any{
		"mode":        "older_than",
		"deleted":     deleted,
		"skipped":     skipped,
		"bytes_freed": bytesFreed,
		"stats":       stats,
	})
}
