package api

import (
	"crypto/subtle"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/release"
)

// systemMemoryStats is the runtime memory snapshot exposed to admins and
// Prometheus scrapers.
type systemMemoryStats struct {
	AllocBytes     int64   `json:"alloc_bytes"` //nolint:revive // stable JSON/SDK naming
	SysBytes       int64   `json:"sys_bytes"`
	HeapObjects    int64   `json:"heap_objects"`
	GCCycles       int64   `json:"gc_cycles"`
	GCPauseSeconds float64 `json:"gc_pause_seconds"`
}

// systemStoreStats summarizes persisted state sizes and moderation queues.
type systemStoreStats struct {
	Accounts             int   `json:"accounts"`
	Posts                int   `json:"posts"`
	MediaCount           int   `json:"media_count"`
	MediaBytes           int64 `json:"media_bytes"`
	MediaOrphans         int   `json:"media_orphans"`
	MediaOrphanBytes     int64 `json:"media_orphan_bytes"`
	Deliveries           int   `json:"deliveries"`
	FailedDeliveries     int   `json:"failed_deliveries"`
	DeadLetters          int   `json:"dead_letters"`
	PendingRetries       int   `json:"pending_retries"`
	ReportsOpen          int   `json:"reports_open"`
	FeedbackOpen         int   `json:"feedback_open"`
	PendingRegistrations int   `json:"pending_registrations"`
}

// systemPluginStats mirrors pluginHealthSummary for the admin system view.
type systemPluginStats struct {
	Total      int   `json:"total"`
	Healthy    int   `json:"healthy"`
	Degraded   int   `json:"degraded"`
	Suspended  int   `json:"suspended"`
	Unknown    int   `json:"unknown"`
	Requests   int64 `json:"requests"`
	Successful int64 `json:"successful"`
	Failures   int64 `json:"failures"`
}

// adminSystemResponse is the payload of GET /api/v1/admin/system.
type adminSystemResponse struct {
	Version              string             `json:"version"`
	GoVersion            string             `json:"go_version"`
	OS                   string             `json:"os"`
	Arch                 string             `json:"arch"`
	StartedAt            time.Time          `json:"started_at"`
	ServerTime           time.Time          `json:"server_time"`
	UptimeSeconds        int64              `json:"uptime_seconds"`
	Goroutines           int                `json:"goroutines"`
	SSEClients           int                `json:"sse_clients"`
	Memory               systemMemoryStats  `json:"memory"`
	Store                systemStoreStats   `json:"store"`
	Plugins              systemPluginStats  `json:"plugins"`
	MetricsEnabled       bool               `json:"metrics_enabled"`
	MetricsTokenRequired bool               `json:"metrics_token_required"`
}

// settingsBoolValue parses a boolean-ish setting with a fallback when unset.
func settingsBoolValue(values map[string]string, key string, fallback bool) bool {
	raw, ok := values[key]
	if !ok {
		return fallback
	}
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return fallback
}

func (s *Server) metricsEnabled() bool {
	return settingsBoolValue(s.effectiveSettings(), "metrics_enabled", true)
}

func (s *Server) metricsToken() string {
	return strings.TrimSpace(s.effectiveSettings()["metrics_token"])
}

// systemSnapshot collects runtime, store and plugin statistics for the admin
// system status API and the Prometheus /metrics endpoint.
func (s *Server) systemSnapshot() adminSystemResponse {
	now := s.clock().UTC()
	started := s.startedAt
	if started.IsZero() {
		started = now
	}
	uptime := int64(now.Sub(started).Seconds())
	if uptime < 0 {
		uptime = 0
	}

	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	out := adminSystemResponse{
		Version:       release.CurrentVersion,
		GoVersion:     runtime.Version(),
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
		StartedAt:     started,
		ServerTime:    now,
		UptimeSeconds: uptime,
		Goroutines:    runtime.NumGoroutine(),
		Memory: systemMemoryStats{
			AllocBytes:     int64(ms.Alloc),
			SysBytes:       int64(ms.Sys),
			HeapObjects:    int64(ms.HeapObjects),
			GCCycles:       int64(ms.NumGC),
			GCPauseSeconds: float64(ms.PauseTotalNs) / float64(time.Second),
		},
		MetricsEnabled:       s.metricsEnabled(),
		MetricsTokenRequired: s.metricsToken() != "",
	}
	if s.hub != nil {
		out.SSEClients = s.hub.clientCount()
	}

	if s.store != nil {
		st := &out.Store
		st.Accounts = len(s.store.ListAccounts())
		st.Posts = len(s.store.ListTimeline(0, ""))
		used := s.store.ReferencedMediaIDs()
		for _, m := range s.store.ListAllMedia() {
			st.MediaCount++
			st.MediaBytes += m.Size
			if !used[m.ID] {
				st.MediaOrphans++
				st.MediaOrphanBytes += m.Size
			}
		}
		deliveries := s.store.ListDeliveries("")
		st.Deliveries = len(deliveries)
		for _, d := range deliveries {
			if d.Status == model.DeliveryFailed {
				st.FailedDeliveries++
			}
			if d.DeadLetter {
				st.DeadLetters++
			}
			if d.NextAttemptAt != nil {
				st.PendingRetries++
			}
		}
		st.ReportsOpen = len(s.store.ListReports(model.ReportStatusOpen))
		for _, f := range s.store.ListAllFeedback() {
			if f.Status == model.FeedbackStatusOpen {
				st.FeedbackOpen++
			}
		}
		st.PendingRegistrations = len(s.store.ListPendingRegistrations())
	}

	if s.pluginManager != nil {
		summary := summarizePluginHealth(s.pluginManager.Configs(), s.pluginManager.Statuses())
		out.Plugins = systemPluginStats{
			Total: summary.Total, Healthy: summary.Healthy, Degraded: summary.Degraded,
			Suspended: summary.Suspended, Unknown: summary.Unknown,
			Requests: summary.Requests, Successful: summary.Successful, Failures: summary.Failures,
		}
	}
	return out
}

// handleAdminSystem serves GET /api/v1/admin/system with the full instance
// runtime and store snapshot. Any admin role with overview scope can read it.
func (s *Server) handleAdminSystem(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, s.systemSnapshot())
}

func prometheusEscapeLabel(value string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
	return replacer.Replace(value)
}

func writePrometheusMetric(b *strings.Builder, name, help, typ string, value any) {
	fmt.Fprintf(b, "# HELP %s %s\n", name, help)
	fmt.Fprintf(b, "# TYPE %s %s\n", name, typ)
	fmt.Fprintf(b, "%s %v\n", name, value)
}

// handleMetrics serves GET /metrics in Prometheus text exposition format.
// When a metrics_token is configured the scraper must send it as a Bearer
// token or in X-Metrics-Token. Disabled metrics return 404.
func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	if !s.metricsEnabled() {
		s.writeError(w, newAPIError(http.StatusNotFound, "not_found", "metrics are disabled"))
		return
	}
	if token := s.metricsToken(); token != "" {
		provided := ""
		if auth := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(strings.ToLower(auth), "bearer ") {
			provided = strings.TrimSpace(auth[len("bearer "):])
		}
		if provided == "" {
			provided = strings.TrimSpace(r.Header.Get("X-Metrics-Token"))
		}
		if subtle.ConstantTimeCompare([]byte(provided), []byte(token)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="knotia-metrics"`)
			s.writeError(w, newAPIError(http.StatusUnauthorized, "unauthorized", "metrics token required"))
			return
		}
	}

	snap := s.systemSnapshot()
	var b strings.Builder
	fmt.Fprintf(&b, "# HELP knotia_build_info Running KNOTIA build information.\n")
	fmt.Fprintf(&b, "# TYPE knotia_build_info gauge\n")
	fmt.Fprintf(&b, "knotia_build_info{version=\"%s\",go_version=\"%s\",os=\"%s\",arch=\"%s\"} 1\n",
		prometheusEscapeLabel(snap.Version), prometheusEscapeLabel(snap.GoVersion),
		prometheusEscapeLabel(snap.OS), prometheusEscapeLabel(snap.Arch))
	writePrometheusMetric(&b, "knotia_uptime_seconds", "Seconds since the server started.", "gauge", snap.UptimeSeconds)
	writePrometheusMetric(&b, "knotia_goroutines", "Number of goroutines.", "gauge", snap.Goroutines)
	writePrometheusMetric(&b, "knotia_sse_clients", "Connected Server-Sent Events clients.", "gauge", snap.SSEClients)
	writePrometheusMetric(&b, "knotia_memory_alloc_bytes", "Bytes of allocated heap objects.", "gauge", snap.Memory.AllocBytes)
	writePrometheusMetric(&b, "knotia_memory_sys_bytes", "Total bytes obtained from the OS.", "gauge", snap.Memory.SysBytes)
	writePrometheusMetric(&b, "knotia_memory_heap_objects", "Number of allocated heap objects.", "gauge", snap.Memory.HeapObjects)
	writePrometheusMetric(&b, "knotia_gc_cycles_total", "Completed garbage collection cycles.", "counter", snap.Memory.GCCycles)
	writePrometheusMetric(&b, "knotia_gc_pause_seconds_total", "Total GC stop-the-world pause seconds.", "counter", snap.Memory.GCPauseSeconds)
	writePrometheusMetric(&b, "knotia_store_accounts", "Stored accounts.", "gauge", snap.Store.Accounts)
	writePrometheusMetric(&b, "knotia_store_posts", "Stored posts.", "gauge", snap.Store.Posts)
	writePrometheusMetric(&b, "knotia_store_media_count", "Stored media objects.", "gauge", snap.Store.MediaCount)
	writePrometheusMetric(&b, "knotia_store_media_bytes", "Total bytes of stored media.", "gauge", snap.Store.MediaBytes)
	writePrometheusMetric(&b, "knotia_store_media_orphans", "Stored media objects not referenced by any post.", "gauge", snap.Store.MediaOrphans)
	writePrometheusMetric(&b, "knotia_store_media_orphan_bytes", "Bytes of unreferenced media objects.", "gauge", snap.Store.MediaOrphanBytes)
	writePrometheusMetric(&b, "knotia_deliveries_total", "Outbound delivery records.", "gauge", snap.Store.Deliveries)
	writePrometheusMetric(&b, "knotia_deliveries_failed", "Outbound deliveries in failed state.", "gauge", snap.Store.FailedDeliveries)
	writePrometheusMetric(&b, "knotia_deliveries_dead_letters", "Outbound deliveries marked as dead letters.", "gauge", snap.Store.DeadLetters)
	writePrometheusMetric(&b, "knotia_deliveries_pending_retries", "Outbound deliveries scheduled for retry.", "gauge", snap.Store.PendingRetries)
	writePrometheusMetric(&b, "knotia_reports_open", "Open moderation reports.", "gauge", snap.Store.ReportsOpen)
	writePrometheusMetric(&b, "knotia_feedback_open", "Open feedback items.", "gauge", snap.Store.FeedbackOpen)
	writePrometheusMetric(&b, "knotia_pending_registrations", "Registrations awaiting approval.", "gauge", snap.Store.PendingRegistrations)
	writePrometheusMetric(&b, "knotia_plugins_total", "Configured adapter plugins.", "gauge", snap.Plugins.Total)
	writePrometheusMetric(&b, "knotia_plugins_healthy", "Adapter plugins in healthy state.", "gauge", snap.Plugins.Healthy)
	writePrometheusMetric(&b, "knotia_plugins_degraded", "Adapter plugins in degraded state.", "gauge", snap.Plugins.Degraded)
	writePrometheusMetric(&b, "knotia_plugins_suspended", "Adapter plugins in suspended state.", "gauge", snap.Plugins.Suspended)
	writePrometheusMetric(&b, "knotia_plugin_requests_total", "Total adapter plugin requests.", "counter", snap.Plugins.Requests)
	writePrometheusMetric(&b, "knotia_plugin_requests_successful_total", "Successful adapter plugin requests.", "counter", snap.Plugins.Successful)
	writePrometheusMetric(&b, "knotia_plugin_requests_failed_total", "Failed adapter plugin requests.", "counter", snap.Plugins.Failures)

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(b.String()))
}
