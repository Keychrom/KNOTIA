// Package feeds implements RSS 2.0 and Atom 1.0 feed parsing, subscription
// polling and ingestion into the KNOTIA post store.
package feeds

import (
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/knotia-project/knotia/server/model"
)

var errInvalidFeed = errors.New("feeds: invalid or unsupported feed")

// Item is a normalized feed entry before mapping into a Post.
type Item struct {
	ID         string
	Title      string
	Link       string
	Author     string
	Content    string
	Published  time.Time
	Updated    time.Time
	Categories []string
	ImageURL   string
	MediaType  string
	Enclosures []Enclosure
}

// Enclosure is a media attachment referenced by a feed entry (RSS enclosure,
// Media RSS content or Atom link rel="enclosure").
type Enclosure struct {
	URL       string
	MediaType string
}

func normalizeMediaType(rawType, rawURL string) string {
	ct := strings.ToLower(strings.TrimSpace(strings.Split(rawType, ";")[0]))
	if ct == "" || ct == "application/octet-stream" {
		ct = inferMediaType(rawURL)
	}
	if strings.HasPrefix(ct, "image/") || strings.HasPrefix(ct, "audio/") || strings.HasPrefix(ct, "video/") {
		return ct
	}
	return ""
}

func inferMediaType(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	switch strings.ToLower(path.Ext(u.Path)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".mp3":
		return "audio/mpeg"
	case ".m4a":
		return "audio/mp4"
	case ".ogg", ".oga":
		return "audio/ogg"
	case ".wav":
		return "audio/wav"
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mov":
		return "video/quicktime"
	}
	return ""
}

// Parsed is the normalized representation of an RSS or Atom document.
type Parsed struct {
	Protocol model.Protocol
	Title    string
	SiteURL  string
	HubURL   string // WebSub hub link (rel="hub")
	FeedURL  string // WebSub self link (rel="self" / Atom self)
	Items    []Item
}

type rssDoc struct {
	XMLName xml.Name   `xml:"rss"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title string `xml:"title"`
	// AtomLinks must precede Link: Go's encoding/xml resolves the shared
	// local name "link" by field order, and the namespaced atom:link elements
	// would otherwise be swallowed by the plain <link> field.
	AtomLinks   []atomLink `xml:"http://www.w3.org/2005/Atom link"`
	Link        string     `xml:"link"`
	Description string     `xml:"description"`
	Items       []rssItem  `xml:"item"`
}

type rssEnclosure struct {
	URL  string `xml:"url,attr"`
	Type string `xml:"type,attr"`
}

type rssMediaContent struct {
	URL  string `xml:"url,attr"`
	Type string `xml:"type,attr"`
}

type rssItem struct {
	Title          string            `xml:"title"`
	Link           string            `xml:"link"`
	GUID           string            `xml:"guid"`
	Description    string            `xml:"description"`
	ContentEncoded string            `xml:"http://purl.org/rss/1.0/modules/content/ encoded"`
	PubDate        string            `xml:"pubDate"`
	DCDate         string            `xml:"http://purl.org/dc/elements/1.1/ date"`
	Author         string            `xml:"author"`
	DCCreator      string            `xml:"http://purl.org/dc/elements/1.1/ creator"`
	Categories     []string          `xml:"category"`
	Enclosures     []rssEnclosure    `xml:"enclosure"`
	MediaContents  []rssMediaContent `xml:"http://search.yahoo.com/mrss/ content"`
}

type atomDoc struct {
	XMLName xml.Name    `xml:"feed"`
	Title   string      `xml:"title"`
	ID      string      `xml:"id"`
	Links   []atomLink  `xml:"link"`
	Author  atomAuthor  `xml:"author"`
	Entries []atomEntry `xml:"entry"`
}

type atomAuthor struct {
	Name string `xml:"name"`
}

type atomLink struct {
	Href  string `xml:"href,attr"`
	Rel   string `xml:"rel,attr"`
	Type  string `xml:"type,attr"`
	Title string `xml:"title,attr"`
}

type atomCategory struct {
	Term  string `xml:"term,attr"`
	Label string `xml:"label,attr"`
}

type atomEntry struct {
	ID         string         `xml:"id"`
	Title      string         `xml:"title"`
	Links      []atomLink     `xml:"link"`
	Published  string         `xml:"published"`
	Updated    string         `xml:"updated"`
	Summary    string         `xml:"summary"`
	Content    string         `xml:"content"`
	Author     atomAuthor     `xml:"author"`
	Categories []atomCategory `xml:"category"`
}

// Parse detects RSS 2.0 or Atom 1.0 and returns normalized feed metadata and
// items. Relative links are resolved against baseURL.
func Parse(data []byte, baseURL string) (*Parsed, error) {
	data = trimBOM(data)
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil, fmt.Errorf("%w: empty document", errInvalidFeed)
	}
	var base *url.URL
	if baseURL != "" {
		base, _ = url.Parse(baseURL)
	}
	var rss rssDoc
	if err := xml.Unmarshal(data, &rss); err == nil {
		out := &Parsed{
			Protocol: model.ProtocolRSS,
			Title:    strings.TrimSpace(rss.Channel.Title),
			SiteURL:  resolveRef(base, strings.TrimSpace(rss.Channel.Link)),
		}
		applyFeedLinks(out, rss.Channel.AtomLinks, base)
		for _, it := range rss.Channel.Items {
			item := Item{
				ID:        strings.TrimSpace(it.GUID),
				Title:     cleanText(it.Title),
				Link:      resolveRef(base, strings.TrimSpace(it.Link)),
				Author:    cleanText(firstNonEmpty(it.DCCreator, it.Author)),
				Content:   firstNonEmpty(it.ContentEncoded, it.Description),
				Published: parseDate(firstNonEmpty(it.PubDate, it.DCDate)),
			}
			if item.Updated.IsZero() {
				item.Updated = item.Published
			}
			if image, mediaType := rssImage(it); image != "" {
				item.ImageURL = resolveRef(base, image)
				item.MediaType = mediaType
			}
			for _, enc := range it.Enclosures {
				u := resolveRef(base, strings.TrimSpace(enc.URL))
				if u == "" {
					continue
				}
				if ct := normalizeMediaType(enc.Type, u); ct != "" {
					item.Enclosures = append(item.Enclosures, Enclosure{URL: u, MediaType: ct})
				}
			}
			for _, mc := range it.MediaContents {
				u := resolveRef(base, strings.TrimSpace(mc.URL))
				if u == "" {
					continue
				}
				if ct := normalizeMediaType(mc.Type, u); ct != "" {
					item.Enclosures = append(item.Enclosures, Enclosure{URL: u, MediaType: ct})
				}
			}
			for _, c := range it.Categories {
				if c = strings.TrimSpace(c); c != "" {
					item.Categories = append(item.Categories, c)
				}
			}
			out.Items = append(out.Items, item)
		}
		return out, nil
	}
	var atom atomDoc
	if err := xml.Unmarshal(data, &atom); err == nil {
		out := &Parsed{
			Protocol: model.ProtocolAtom,
			Title:    cleanText(atom.Title),
		}
		for _, l := range atom.Links {
			rel := strings.ToLower(strings.TrimSpace(l.Rel))
			if (rel == "alternate" || rel == "") && l.Href != "" && out.SiteURL == "" {
				out.SiteURL = resolveRef(base, l.Href)
			}
		}
		applyFeedLinks(out, atom.Links, base)
		for _, e := range atom.Entries {
			item := Item{
				ID:        strings.TrimSpace(e.ID),
				Title:     cleanText(e.Title),
				Content:   firstNonEmpty(e.Content, e.Summary),
				Author:    cleanText(firstNonEmpty(e.Author.Name, atom.Author.Name)),
				Published: parseDate(e.Published),
				Updated:   parseDate(e.Updated),
			}
			if item.Published.IsZero() {
				item.Published = item.Updated
			}
			for _, l := range e.Links {
				rel := strings.ToLower(strings.TrimSpace(l.Rel))
				switch {
				case (rel == "alternate" || rel == "") && l.Href != "" && item.Link == "":
					item.Link = resolveRef(base, l.Href)
				case rel == "enclosure" && l.Href != "":
					u := resolveRef(base, l.Href)
					ct := normalizeMediaType(l.Type, u)
					if ct == "" {
						continue
					}
					item.Enclosures = append(item.Enclosures, Enclosure{URL: u, MediaType: ct})
					if item.ImageURL == "" && strings.HasPrefix(ct, "image/") {
						item.ImageURL = u
						item.MediaType = ct
					}
				}
			}
			for _, c := range e.Categories {
				name := strings.TrimSpace(firstNonEmpty(c.Label, c.Term))
				if name != "" {
					item.Categories = append(item.Categories, name)
				}
			}
			out.Items = append(out.Items, item)
		}
		return out, nil
	}
	return nil, fmt.Errorf("%w: expected an RSS <rss> or Atom <feed> document", errInvalidFeed)
}

func applyFeedLinks(out *Parsed, links []atomLink, base *url.URL) {
	for _, l := range links {
		if strings.TrimSpace(l.Href) == "" {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(l.Rel)) {
		case "hub":
			if out.HubURL == "" {
				out.HubURL = resolveRef(base, strings.TrimSpace(l.Href))
			}
		case "self":
			if out.FeedURL == "" {
				out.FeedURL = resolveRef(base, strings.TrimSpace(l.Href))
			}
		}
	}
}

func rssImage(it rssItem) (string, string) {
	for _, enc := range it.Enclosures {
		ct := strings.ToLower(strings.TrimSpace(enc.Type))
		if enc.URL != "" && strings.HasPrefix(ct, "image/") {
			return enc.URL, ct
		}
	}
	for _, mc := range it.MediaContents {
		ct := strings.ToLower(strings.TrimSpace(mc.Type))
		if mc.URL != "" && strings.HasPrefix(ct, "image/") {
			return mc.URL, ct
		}
	}
	return "", ""
}

func trimBOM(data []byte) []byte {
	if len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		return data[3:]
	}
	return data
}

func resolveRef(base *url.URL, ref string) string {
	if ref == "" {
		return ""
	}
	u, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	if base == nil {
		return u.String()
	}
	return base.ResolveReference(u).String()
}

var (
	htmlTagRe    = regexp.MustCompile(`(?s)<[^>]*>`)
	scriptRe     = regexp.MustCompile(`(?is)<script\b[^>]*>.*?</script>`)
	styleRe      = regexp.MustCompile(`(?is)<style\b[^>]*>.*?</style>`)
	lineBreakRe  = regexp.MustCompile(`(?i)<(?:br\s*/?|/p|/div|/li|/h[1-6])>`)
	whitespaceRe = regexp.MustCompile(`\s+`)
)

// cleanText strips HTML tags and entities from feed titles and author names.
func cleanText(s string) string {
	s = lineBreakRe.ReplaceAllString(s, " ")
	s = htmlTagRe.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	return strings.TrimSpace(whitespaceRe.ReplaceAllString(s, " "))
}

// StripHTML converts a feed entry body (often HTML) into plain text suitable
// for a KNOTIA post.
func StripHTML(s string) string {
	if s == "" {
		return ""
	}
	s = strings.TrimSpace(s)
	// Preserve paragraphs and line breaks before removing tags.
	s = lineBreakRe.ReplaceAllString(s, "\n")
	s = scriptRe.ReplaceAllString(s, "")
	s = styleRe.ReplaceAllString(s, "")
	s = htmlTagRe.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(whitespaceRe.ReplaceAllString(line, " "))
		if line != "" {
			out = append(out, line)
		}
	}
	text := strings.Join(out, "\n")
	if utf8.RuneCountInString(text) > 4000 {
		runes := []rune(text)
		text = string(runes[:4000]) + "…"
	}
	return strings.TrimSpace(text)
}

var feedDateLayouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	time.RFC1123Z,
	time.RFC1123,
	time.RFC822Z,
	time.RFC822,
	"Mon, 2 Jan 2006 15:04:05 -0700",
	"Mon, 2 Jan 2006 15:04:05 MST",
	"2 Jan 2006 15:04:05 -0700",
	"2006-01-02 15:04:05",
	"2006-01-02",
}

func parseDate(raw string) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}
	}
	for _, layout := range feedDateLayouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return t
		}
	}
	return time.Time{}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
