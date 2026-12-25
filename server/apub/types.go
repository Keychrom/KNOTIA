package apub

import (
	"encoding/json"
	"html"
	"regexp"
	"strings"
	"time"
)

// Image is an ActivityStreams image (actor avatar).
type Image struct {
	Type string `json:"type,omitempty"`
	URL  string `json:"url"`
}

// PublicKey is the ActivityPub public key block of an actor.
type PublicKey struct {
	ID           string `json:"id"`
	Owner        string `json:"owner"`
	PublicKeyPEM string `json:"publicKeyPem"`
}

// ActorEndpoints holds shared inbox endpoints advertised by an actor.
type ActorEndpoints struct {
	SharedInbox string `json:"sharedInbox,omitempty"`
}

// Actor is an ActivityPub actor document (Person).
type Actor struct {
	Context           any             `json:"@context,omitempty"`
	ID                string          `json:"id"`
	Type              string          `json:"type"`
	PreferredUsername string          `json:"preferredUsername,omitempty"`
	Name              string          `json:"name,omitempty"`
	Summary           string          `json:"summary,omitempty"`
	URL               string          `json:"url,omitempty"`
	Inbox             string          `json:"inbox,omitempty"`
	Outbox            string          `json:"outbox,omitempty"`
	Followers         string          `json:"followers,omitempty"`
	Following         string          `json:"following,omitempty"`
	Endpoints         *ActorEndpoints `json:"endpoints,omitempty"`
	Icon              *Image          `json:"icon,omitempty"`
	PublicKey         *PublicKey      `json:"publicKey,omitempty"`
	MovedTo           string          `json:"movedTo,omitempty"`
	AlsoKnownAs       []string        `json:"alsoKnownAs,omitempty"`
}

// MediaURL accepts an ActivityStreams URL that may be a string or an object
// with a "url" field.
type MediaURL string

// UnmarshalJSON decodes either "https://…" or {"url": "https://…"}.
func (m *MediaURL) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		*m = MediaURL(s)
		return nil
	}
	var obj struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(data, &obj); err == nil && obj.URL != "" {
		*m = MediaURL(obj.URL)
		return nil
	}
	return nil
}

// NoteAttachment is a media attachment on a Note.
type NoteAttachment struct {
	Type      string   `json:"type,omitempty"`
	URL       MediaURL `json:"url"`
	MediaType string   `json:"mediaType,omitempty"`
	Name      string   `json:"name,omitempty"`
	Width     int      `json:"width,omitempty"`
	Height    int      `json:"height,omitempty"`
}

// ActivityTag is an ActivityStreams tag (used for custom emoji metadata).
type ActivityTag struct {
	Type string `json:"type,omitempty"`
	Name string `json:"name,omitempty"`
	Icon *struct {
		URL string `json:"url"`
	} `json:"icon,omitempty"`
}

// Activity is an ActivityStreams activity envelope.
type Activity struct {
	Context         any             `json:"@context,omitempty"`
	ID              string          `json:"id"`
	Type            string          `json:"type"`
	Actor           string          `json:"actor,omitempty"`
	Object          json.RawMessage `json:"object,omitempty"`
	To              []string        `json:"to,omitempty"`
	CC              []string        `json:"cc,omitempty"`
	Published       *time.Time      `json:"published,omitempty"`
	Content         string          `json:"content,omitempty"` // EmojiReact payload where used
	MisskeyReaction string          `json:"_misskey_reaction,omitempty"`
	Tag             []ActivityTag   `json:"tag,omitempty"`
}

// QuestionOption is one choice of an ActivityStreams Question (poll).
type QuestionOption struct {
	Type    string           `json:"type,omitempty"`
	Name    string           `json:"name"`
	Replies *QuestionReplies `json:"replies,omitempty"`
}

// QuestionReplies carries the vote count of a poll option.
type QuestionReplies struct {
	Type       string `json:"type,omitempty"`
	TotalItems int    `json:"totalItems"`
}

// Note is an ActivityStreams Note (or Question) object.
type Note struct {
	ID           string           `json:"id"`
	Type         string           `json:"type"`
	AttributedTo string           `json:"attributedTo,omitempty"`
	Content      string           `json:"content,omitempty"`
	Summary      string           `json:"summary,omitempty"`
	Published    string           `json:"published,omitempty"`
	InReplyTo    string           `json:"inReplyTo,omitempty"`
	To           []string         `json:"to,omitempty"`
	CC           []string         `json:"cc,omitempty"`
	URL          string           `json:"url,omitempty"`
	Attachment   []NoteAttachment `json:"attachment,omitempty"`
	Tag          []ActivityTag    `json:"tag,omitempty"`
	Quote        json.RawMessage  `json:"quote,omitempty"`
	OneOf        []QuestionOption `json:"oneOf,omitempty"`
	AnyOf        []QuestionOption `json:"anyOf,omitempty"`
	EndTime      string           `json:"endTime,omitempty"`
}

// WebFingerLink is one link of a WebFinger JRD document.
type WebFingerLink struct {
	Rel  string `json:"rel"`
	Type string `json:"type,omitempty"`
	Href string `json:"href,omitempty"`
}

// WebFingerDocument is a WebFinger JRD document.
type WebFingerDocument struct {
	Subject string          `json:"subject"`
	Links   []WebFingerLink `json:"links"`
}

// ObjectID extracts an object IRI from a JSON value that may be a string, an
// object with an "id" field, or an array of either.
func ObjectID(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	var obj struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil && obj.ID != "" {
		return obj.ID
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(raw, &arr); err == nil && len(arr) > 0 {
		return ObjectID(arr[0])
	}
	return ""
}

// ObjectString extracts a plain string field from an object value.
func ObjectString(raw json.RawMessage, field string) string {
	if len(raw) == 0 {
		return ""
	}
	m := map[string]any{}
	if err := json.Unmarshal(raw, &m); err != nil {
		return ""
	}
	if v, ok := m[field].(string); ok {
		return v
	}
	return ""
}

// HostFromURL returns the host part of an absolute URL.
func HostFromURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if i := strings.Index(raw, "://"); i >= 0 {
		rest := raw[i+3:]
		if j := strings.IndexAny(rest, "/?#"); j >= 0 {
			rest = rest[:j]
		}
		return strings.ToLower(rest)
	}
	return ""
}

func containsString(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

// filterOut returns a copy of list without entries equal to drop.
func filterOut(list []string, drop ...string) []string {
	out := make([]string, 0, len(list))
	for _, v := range list {
		skip := false
		for _, d := range drop {
			if v == d {
				skip = true
				break
			}
		}
		if !skip && v != "" {
			out = append(out, v)
		}
	}
	return out
}

var (
	htmlTag          = regexp.MustCompile(`(?is)<[^>]+>`)
	htmlLineReplacer = strings.NewReplacer(
		"<br>", "\n", "<br/>", "\n", "<br />", "\n",
		"</p>", "\n", "</div>", "\n", "</li>", "\n",
	)
)

// stripHTML converts ActivityStreams HTML content into plain text.
func stripHTML(s string) string {
	if s == "" {
		return ""
	}
	s = htmlLineReplacer.Replace(s)
	s = htmlTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	return strings.TrimSpace(s)
}

// escapeHTML converts plain text into simple HTML for Note.content.
func escapeHTML(s string) string {
	escaped := html.EscapeString(s)
	lines := strings.Split(escaped, "\n")
	for i, line := range lines {
		lines[i] = "<p>" + line + "</p>"
	}
	return strings.Join(lines, "")
}
