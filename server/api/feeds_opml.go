package api

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	maxOPMLBodyBytes = 512 << 10
	maxOPMLOutlines  = 200
)

type opmlDocument struct {
	XMLName xml.Name `xml:"opml"`
	Version string   `xml:"version,attr"`
	Head    opmlHead `xml:"head"`
	Body    opmlBody `xml:"body"`
}

type opmlHead struct {
	Title       string `xml:"title"`
	DateCreated string `xml:"dateCreated,omitempty"`
}

type opmlBody struct {
	Outlines []opmlOutline `xml:"outline"`
}

type opmlOutline struct {
	Text    string `xml:"text,attr"`
	Title   string `xml:"title,attr,omitempty"`
	Type    string `xml:"type,attr,omitempty"`
	XMLURL  string `xml:"xmlUrl,attr,omitempty"`
	HTMLURL string `xml:"htmlUrl,attr,omitempty"`
}

type opmlImportDocument struct {
	XMLName xml.Name       `xml:"opml"`
	Body    opmlImportBody `xml:"body"`
}

type opmlImportBody struct {
	Outlines []opmlImportOutline `xml:"outline"`
}

type opmlImportOutline struct {
	Text     string              `xml:"text,attr"`
	Title    string              `xml:"title,attr"`
	XMLURL   string              `xml:"xmlUrl,attr"`
	Outlines []opmlImportOutline `xml:"outline"`
}

// handleExportOPML returns the caller's feed subscriptions as OPML 2.0.
func (s *Server) handleExportOPML(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if !s.feedsEnabled(w) {
		return
	}
	doc := opmlDocument{
		Version: "2.0",
		Head: opmlHead{
			Title:       "KNOTIA feeds",
			DateCreated: s.clock().UTC().Format(time.RFC1123Z),
		},
	}
	for _, feed := range s.store.ListFeeds() {
		if feed.AccountID != current.ID {
			continue
		}
		title := feed.Title
		if title == "" {
			title = feed.URL
		}
		doc.Body.Outlines = append(doc.Body.Outlines, opmlOutline{
			Text:    title,
			Title:   title,
			Type:    "rss",
			XMLURL:  feed.URL,
			HTMLURL: feed.SiteURL,
		})
	}
	data, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		s.writeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/x-opml; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="knotia-feeds.opml"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(xml.Header))
	_, _ = w.Write(data)
	_, _ = w.Write([]byte("\n"))
}

// handleImportOPML subscribes to every xmlUrl outline in an uploaded OPML
// document. It accepts a raw XML body or JSON {"opml":"<opml ...>"}.
func (s *Server) handleImportOPML(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if !s.feedsEnabled(w) {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxOPMLBodyBytes+1))
	if err != nil {
		s.writeError(w, newInvalidInput("could not read OPML body"))
		return
	}
	if len(raw) > maxOPMLBodyBytes {
		s.writeError(w, newInvalidInput("OPML file is too large (max 512 KiB)"))
		return
	}
	xmlBody := strings.TrimSpace(string(raw))
	if strings.HasPrefix(xmlBody, "{") {
		var req struct {
			OPML string `json:"opml"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			s.writeError(w, newInvalidInput("invalid JSON body"))
			return
		}
		xmlBody = strings.TrimSpace(req.OPML)
	}
	if xmlBody == "" {
		s.writeError(w, newInvalidInput("OPML body is empty"))
		return
	}
	var doc opmlImportDocument
	if err := xml.Unmarshal([]byte(xmlBody), &doc); err != nil {
		s.writeError(w, newInvalidInput("invalid OPML XML: "+err.Error()))
		return
	}
	urls := make([]string, 0)
	var walk func(outlines []opmlImportOutline)
	walk = func(outlines []opmlImportOutline) {
		for _, o := range outlines {
			if u := strings.TrimSpace(o.XMLURL); u != "" {
				urls = append(urls, u)
			}
			if len(o.Outlines) > 0 {
				walk(o.Outlines)
			}
		}
	}
	walk(doc.Body.Outlines)
	if len(urls) > maxOPMLOutlines {
		s.writeError(w, newInvalidInput(fmt.Sprintf("too many feeds in OPML (max %d)", maxOPMLOutlines)))
		return
	}

	existing := make(map[string]bool)
	for _, feed := range s.store.ListFeeds() {
		if feed.AccountID == current.ID {
			existing[strings.ToLower(feed.URL)] = true
		}
	}
	imported, skipped := 0, 0
	errs := make([]string, 0)
	for _, rawURL := range urls {
		if existing[strings.ToLower(strings.TrimSpace(rawURL))] {
			skipped++
			continue
		}
		if _, err := s.feeds.Add(r.Context(), current.ID, rawURL); err != nil {
			if len(errs) < 20 {
				errs = append(errs, fmt.Sprintf("%s: %v", rawURL, err))
			}
			continue
		}
		existing[strings.ToLower(strings.TrimSpace(rawURL))] = true
		imported++
	}
	if imported > 0 {
		s.hub.publish("refresh", map[string]any{"topic": "feeds"})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"imported": imported,
		"skipped":  skipped,
		"errors":   errs,
	})
}
