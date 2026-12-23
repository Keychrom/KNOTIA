package atproto

import (
	"fmt"
	"strings"

	"github.com/rivo/uniseg"
)

const (
	// AT Protocol standard post limits (Bluesky-compatible lexicon): 300
	// graphemes and 3000 UTF-8 bytes.
	maxPostGraphemes = 300
	maxPostBytes     = 3000
)

func graphemeCount(s string) int {
	return uniseg.GraphemeClusterCount(s)
}

func validatePostText(text string) error {
	if graphemeCount(text) > maxPostGraphemes {
		return fmt.Errorf("atproto: post text exceeds the 300-grapheme AT Protocol limit")
	}
	if len(text) > maxPostBytes {
		return fmt.Errorf("atproto: post text exceeds the 3000-byte AT Protocol limit")
	}
	return nil
}

func newPostRecord(text string, now string) map[string]any {
	record := map[string]any{
		"$type":     "app.bsky.feed.post",
		"text":      text,
		"createdAt": now,
	}
	if facets := buildFacets(text); len(facets) > 0 {
		record["facets"] = facets
	}
	return record
}

var _ = strings.TrimSpace
