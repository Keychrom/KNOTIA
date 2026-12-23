// Package release embeds the user-facing release notes shipped with KNOTIA.
//
// Every update adds one JSON file to releases/<version>.json. The file is the
// single source of truth for the in-app 更新履歴 page, the dedicated
// /updates/<version> page and GET /api/v1/updates. Version numbers advance as
// 0.8.1, 0.8.2, ... (see docs/roadmap.md).
package release

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// CurrentVersion is the running KNOTIA release version. It must match the
// newest file in releases/.
const CurrentVersion = "0.8.21"

// ErrNotFound is returned when a requested release version does not exist.
var ErrNotFound = errors.New("release: version not found")

//go:embed releases/*.json
var files embed.FS

// Section groups related release-note items under a heading (for example
// "追加" or "変更").
type Section struct {
	Title string   `json:"title"`
	Items []string `json:"items"`
}

// Release is one KNOTIA update shown in the in-app 更新履歴 page.
type Release struct {
	Version    string    `json:"version"`
	ReleasedAt time.Time `json:"released_at"`
	Title      string    `json:"title"`
	Summary    string    `json:"summary,omitempty"`
	Sections   []Section `json:"sections"`
}

var versionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:[-+][0-9A-Za-z.-]+)?$`)

// All returns all embedded releases, newest version first.
func All() ([]Release, error) {
	entries, err := fs.ReadDir(files, "releases")
	if err != nil {
		return nil, fmt.Errorf("release: read releases: %w", err)
	}
	seen := make(map[string]bool)
	out := make([]Release, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		raw, err := files.ReadFile("releases/" + entry.Name())
		if err != nil {
			return nil, fmt.Errorf("release: read %s: %w", entry.Name(), err)
		}
		var rel Release
		if err := json.Unmarshal(raw, &rel); err != nil {
			return nil, fmt.Errorf("release: parse %s: %w", entry.Name(), err)
		}
		if err := validate(rel, entry.Name()); err != nil {
			return nil, err
		}
		if seen[rel.Version] {
			return nil, fmt.Errorf("release: duplicate version %s", rel.Version)
		}
		seen[rel.Version] = true
		out = append(out, rel)
	}
	sort.Slice(out, func(i, j int) bool {
		return compareVersions(out[i].Version, out[j].Version) > 0
	})
	return out, nil
}

// Get returns the release for an exact version string.
func Get(version string) (*Release, error) {
	all, err := All()
	if err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].Version == version {
			return &all[i], nil
		}
	}
	return nil, ErrNotFound
}

func validate(rel Release, fileName string) error {
	if !versionPattern.MatchString(rel.Version) {
		return fmt.Errorf("release: %s has invalid version %q", fileName, rel.Version)
	}
	if fileName != rel.Version+".json" {
		return fmt.Errorf("release: file %s must be named %s.json", fileName, rel.Version)
	}
	if rel.ReleasedAt.IsZero() {
		return fmt.Errorf("release: %s is missing released_at", rel.Version)
	}
	if strings.TrimSpace(rel.Title) == "" {
		return fmt.Errorf("release: %s is missing title", rel.Version)
	}
	if len(rel.Sections) == 0 {
		return fmt.Errorf("release: %s has no sections", rel.Version)
	}
	for i, section := range rel.Sections {
		if strings.TrimSpace(section.Title) == "" {
			return fmt.Errorf("release: %s section %d is missing a title", rel.Version, i)
		}
		if len(section.Items) == 0 {
			return fmt.Errorf("release: %s section %q has no items", rel.Version, section.Title)
		}
		for j, item := range section.Items {
			if strings.TrimSpace(item) == "" {
				return fmt.Errorf("release: %s section %q item %d is empty", rel.Version, section.Title, j)
			}
		}
	}
	return nil
}

// compareVersions compares two numeric semver-like versions. Pre-release or
// build suffixes are compared lexically after the numeric core.
func compareVersions(a, b string) int {
	ac, apre := splitVersion(a)
	bc, bpre := splitVersion(b)
	for i := 0; i < 3; i++ {
		av, _ := strconv.Atoi(ac[i])
		bv, _ := strconv.Atoi(bc[i])
		if av != bv {
			if av < bv {
				return -1
			}
			return 1
		}
	}
	switch {
	case apre == bpre:
		return 0
	case apre == "":
		return 1
	case bpre == "":
		return -1
	case apre < bpre:
		return -1
	default:
		return 1
	}
}

func splitVersion(v string) ([3]string, string) {
	var core [3]string
	pre := ""
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		pre = v[i+1:]
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	for i := 0; i < 3 && i < len(parts); i++ {
		core[i] = parts[i]
	}
	return core, pre
}
