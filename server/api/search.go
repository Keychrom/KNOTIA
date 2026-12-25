package api

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/knotia-project/knotia/server/model"
)

// searchFilters is the parsed advanced search query: free-text terms,
// exclusions and structured operators (from/has/is/since/until/protocol/sort).
type searchFilters struct {
	Raw      string
	Terms    []string
	Exclude  []string
	From     string
	Has      []string
	Is       []string
	Since    *time.Time
	Until    *time.Time
	Protocol model.Protocol
	Sort     string
}

var searchOperatorKeys = map[string]bool{
	"from": true, "has": true, "is": true, "since": true, "until": true,
	"protocol": true, "sort": true,
}

var searchHasValues = map[string]bool{
	"media": true, "image": true, "video": true, "audio": true,
	"poll": true, "quote": true, "cw": true,
}

var searchIsValues = map[string]bool{
	"reply": true, "original": true, "quote": true,
}

func appendUnique(list []string, value string) []string {
	for _, existing := range list {
		if existing == value {
			return list
		}
	}
	return append(list, value)
}

func normalizeSearchFrom(raw string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(raw), "@"))
}

func tokenizeSearchQuery(raw string) []string {
	tokens := make([]string, 0)
	var b strings.Builder
	inQuote := false
	flush := func() {
		if b.Len() > 0 {
			tokens = append(tokens, b.String())
			b.Reset()
		}
	}
	for _, r := range raw {
		switch {
		case r == '"':
			inQuote = !inQuote
		case unicode.IsSpace(r) && !inQuote:
			flush()
		default:
			b.WriteRune(r)
		}
	}
	flush()
	return tokens
}

func parseSearchTime(raw string, endOfDay bool) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, newInvalidInput("date filter value is required")
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		t = t.UTC()
		if endOfDay {
			t = t.Add(24*time.Hour - time.Nanosecond)
		}
		return t, nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UTC(), nil
	}
	return time.Time{}, newInvalidInput(fmt.Sprintf("invalid date %q (use YYYY-MM-DD or RFC 3339)", raw))
}

func parseSearchHasValue(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if !searchHasValues[v] {
		return "", newInvalidInput(fmt.Sprintf("unknown has: filter %q (media, image, video, audio, poll, quote, cw)", raw))
	}
	return v, nil
}

func parseSearchIsValue(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if !searchIsValues[v] {
		return "", newInvalidInput(fmt.Sprintf("unknown is: filter %q (reply, original, quote)", raw))
	}
	return v, nil
}

func parseSearchSortValue(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return "latest", nil
	}
	if v != "latest" && v != "oldest" {
		return "", newInvalidInput(fmt.Sprintf("sort must be latest or oldest (got %q)", raw))
	}
	return v, nil
}

// parseSearchFilters parses the free-form q string (tokens, quoted phrases,
// -exclusions and key:value operators) and merges explicit query parameters.
func parseSearchFilters(raw string, params url.Values) (searchFilters, error) {
	f := searchFilters{
		Raw:   strings.TrimSpace(raw),
		Terms: []string{}, Exclude: []string{}, Has: []string{}, Is: []string{},
		Sort: "latest",
	}
	for _, tok := range tokenizeSearchQuery(raw) {
		negated := strings.HasPrefix(tok, "-") && len(tok) > 1
		core := tok
		if negated {
			core = tok[1:]
		}
		key := ""
		value := ""
		hasColon := false
		if idx := strings.Index(core, ":"); idx > 0 {
			key = strings.ToLower(strings.TrimSpace(core[:idx]))
			value = strings.TrimSpace(core[idx+1:])
			hasColon = searchOperatorKeys[key]
		}
		if hasColon {
			if negated {
				return f, newInvalidInput(fmt.Sprintf("negated operator -%s: is not supported (negate plain words with -word)", key))
			}
			if err := f.applyOperator(key, value); err != nil {
				return f, err
			}
			continue
		}
		term := strings.ToLower(strings.TrimSpace(core))
		if term == "" {
			continue
		}
		if negated {
			f.Exclude = appendUnique(f.Exclude, term)
		} else {
			f.Terms = appendUnique(f.Terms, term)
		}
	}
	// Explicit query parameters extend/override the parsed operators.
	if v := strings.TrimSpace(params.Get("from")); v != "" {
		from := normalizeSearchFrom(v)
		if from == "" {
			return f, newInvalidInput("from requires a username or handle")
		}
		f.From = from
	}
	if v, ok := params["has"]; ok {
		for _, rawItem := range v {
			for _, part := range strings.Split(rawItem, ",") {
				part = strings.TrimSpace(part)
				if part == "" {
					continue
				}
				val, err := parseSearchHasValue(part)
				if err != nil {
					return f, err
				}
				f.Has = appendUnique(f.Has, val)
			}
		}
	}
	if v, ok := params["is"]; ok {
		for _, rawItem := range v {
			for _, part := range strings.Split(rawItem, ",") {
				part = strings.TrimSpace(part)
				if part == "" {
					continue
				}
				val, err := parseSearchIsValue(part)
				if err != nil {
					return f, err
				}
				f.Is = appendUnique(f.Is, val)
			}
		}
	}
	if v := strings.TrimSpace(params.Get("since")); v != "" {
		t, err := parseSearchTime(v, false)
		if err != nil {
			return f, err
		}
		f.Since = &t
	}
	if v := strings.TrimSpace(params.Get("until")); v != "" {
		t, err := parseSearchTime(v, true)
		if err != nil {
			return f, err
		}
		f.Until = &t
	}
	if v := strings.TrimSpace(params.Get("protocol")); v != "" {
		f.Protocol = model.Protocol(strings.ToLower(v))
	}
	if v := strings.TrimSpace(params.Get("sort")); v != "" {
		sortBy, err := parseSearchSortValue(v)
		if err != nil {
			return f, err
		}
		f.Sort = sortBy
	}
	if f.Since != nil && f.Until != nil && f.Since.After(*f.Until) {
		return f, newInvalidInput("since must be before until")
	}
	return f, nil
}

func (f *searchFilters) applyOperator(key, value string) error {
	switch key {
	case "from":
		from := normalizeSearchFrom(value)
		if from == "" {
			return newInvalidInput("from: requires a username or handle")
		}
		f.From = from
	case "has":
		val, err := parseSearchHasValue(value)
		if err != nil {
			return err
		}
		f.Has = appendUnique(f.Has, val)
	case "is":
		val, err := parseSearchIsValue(value)
		if err != nil {
			return err
		}
		f.Is = appendUnique(f.Is, val)
	case "since":
		t, err := parseSearchTime(value, false)
		if err != nil {
			return err
		}
		f.Since = &t
	case "until":
		t, err := parseSearchTime(value, true)
		if err != nil {
			return err
		}
		f.Until = &t
	case "protocol":
		v := strings.ToLower(strings.TrimSpace(value))
		if v == "" {
			return newInvalidInput("protocol: requires a protocol name")
		}
		f.Protocol = model.Protocol(v)
	case "sort":
		sortBy, err := parseSearchSortValue(value)
		if err != nil {
			return err
		}
		f.Sort = sortBy
	}
	return nil
}

func (f searchFilters) isBlank() bool {
	return len(f.Terms) == 0 && len(f.Exclude) == 0 && f.From == "" &&
		len(f.Has) == 0 && len(f.Is) == 0 && f.Since == nil && f.Until == nil && f.Protocol == ""
}

func (f searchFilters) accountSeed() string {
	if f.From != "" {
		return f.From
	}
	if len(f.Terms) > 0 {
		return f.Terms[0]
	}
	return ""
}

func postSearchHaystack(p model.Post) string {
	parts := make([]string, 0, 8+len(p.Tags))
	parts = append(parts,
		strings.ToLower(p.Content),
		strings.ToLower(p.ContentWarning),
		strings.ToLower(p.Author.Handle),
		strings.ToLower(p.Author.DisplayName),
		strings.ToLower(p.Author.ID),
	)
	for _, tag := range p.Tags {
		parts = append(parts, strings.ToLower(tag.Name))
	}
	return strings.Join(parts, "\n")
}

func authorMatchesFrom(handle, username, from string) bool {
	from = normalizeSearchFrom(from)
	if from == "" {
		return true
	}
	h := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(handle), "@"))
	u := strings.ToLower(strings.TrimSpace(username))
	if strings.Contains(from, "@") {
		return h == from
	}
	if h != "" {
		local := h
		if idx := strings.Index(local, "@"); idx >= 0 {
			local = local[:idx]
		}
		if local == from {
			return true
		}
	}
	return u != "" && u == from
}

func postMatchesFrom(p model.Post, from string) bool {
	return authorMatchesFrom(p.Author.Handle, "", from)
}

func attachmentKind(att model.Attachment) string {
	mt := strings.ToLower(strings.TrimSpace(att.MediaType))
	switch {
	case strings.HasPrefix(mt, "image/"):
		return "image"
	case strings.HasPrefix(mt, "video/"):
		return "video"
	case strings.HasPrefix(mt, "audio/"):
		return "audio"
	}
	raw := strings.ToLower(strings.TrimSpace(att.URL))
	if idx := strings.IndexAny(raw, "?#"); idx >= 0 {
		raw = raw[:idx]
	}
	switch {
	case strings.HasSuffix(raw, ".jpg"), strings.HasSuffix(raw, ".jpeg"), strings.HasSuffix(raw, ".png"),
		strings.HasSuffix(raw, ".gif"), strings.HasSuffix(raw, ".webp"):
		return "image"
	case strings.HasSuffix(raw, ".mp4"), strings.HasSuffix(raw, ".webm"):
		return "video"
	case strings.HasSuffix(raw, ".mp3"), strings.HasSuffix(raw, ".m4a"), strings.HasSuffix(raw, ".ogg"), strings.HasSuffix(raw, ".wav"):
		return "audio"
	}
	return ""
}

func postHasKind(p model.Post, kind string) bool {
	switch kind {
	case "media":
		return len(p.Attachments) > 0
	case "image", "video", "audio":
		for _, att := range p.Attachments {
			if attachmentKind(att) == kind {
				return true
			}
		}
		return false
	case "poll":
		return p.Poll != nil
	case "quote":
		return p.QuotedPostID != "" || p.QuotedSnapshot != nil
	case "cw":
		return strings.TrimSpace(p.ContentWarning) != ""
	}
	return false
}

func postIsKind(p model.Post, kind string) bool {
	switch kind {
	case "reply":
		return p.InReplyTo != ""
	case "original":
		return p.InReplyTo == ""
	case "quote":
		return p.QuotedPostID != "" || p.QuotedSnapshot != nil
	}
	return false
}

func (f searchFilters) matchesPost(p model.Post) bool {
	haystack := ""
	if len(f.Terms) > 0 || len(f.Exclude) > 0 {
		haystack = postSearchHaystack(p)
	}
	for _, term := range f.Terms {
		if !strings.Contains(haystack, term) {
			return false
		}
	}
	for _, term := range f.Exclude {
		if strings.Contains(haystack, term) {
			return false
		}
	}
	if f.From != "" && !postMatchesFrom(p, f.From) {
		return false
	}
	if f.Since != nil && p.CreatedAt.Before(*f.Since) {
		return false
	}
	if f.Until != nil && p.CreatedAt.After(*f.Until) {
		return false
	}
	for _, kind := range f.Has {
		if !postHasKind(p, kind) {
			return false
		}
	}
	for _, kind := range f.Is {
		if !postIsKind(p, kind) {
			return false
		}
	}
	return true
}

func (f searchFilters) matchesAccount(acct model.Account) bool {
	haystack := strings.ToLower(strings.Join([]string{
		acct.Username, acct.Handle, acct.DisplayName, acct.Bio,
	}, "\n"))
	for _, term := range f.Exclude {
		if strings.Contains(haystack, term) {
			return false
		}
	}
	if f.From != "" {
		return authorMatchesFrom(acct.Handle, acct.Username, f.From)
	}
	for _, term := range f.Terms {
		if !strings.Contains(haystack, term) {
			return false
		}
	}
	return true
}

func sortSearchPosts(posts []model.Post, sortBy string) {
	if sortBy == "oldest" {
		sort.SliceStable(posts, func(i, j int) bool {
			if !posts[i].CreatedAt.Equal(posts[j].CreatedAt) {
				return posts[i].CreatedAt.Before(posts[j].CreatedAt)
			}
			return posts[i].ID < posts[j].ID
		})
		return
	}
	sort.SliceStable(posts, func(i, j int) bool {
		if !posts[i].CreatedAt.Equal(posts[j].CreatedAt) {
			return posts[i].CreatedAt.After(posts[j].CreatedAt)
		}
		return posts[i].ID < posts[j].ID
	})
}

func (f searchFilters) parsedJSON(protocol model.Protocol) map[string]any {
	out := map[string]any{
		"text":    strings.Join(f.Terms, " "),
		"terms":   append([]string(nil), f.Terms...),
		"exclude": append([]string(nil), f.Exclude...),
		"from":    f.From,
		"has":     append([]string(nil), f.Has...),
		"is":      append([]string(nil), f.Is...),
		"sort":    f.Sort,
	}
	if protocol != "" {
		out["protocol"] = string(protocol)
	}
	if f.Since != nil {
		out["since"] = f.Since.UTC().Format(time.RFC3339)
	}
	if f.Until != nil {
		out["until"] = f.Until.UTC().Format(time.RFC3339)
	}
	return out
}
