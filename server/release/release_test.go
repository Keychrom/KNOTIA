package release

import (
	"errors"
	"testing"
)

func TestAllSortsNewestFirstAndIncludesCurrent(t *testing.T) {
	all, err := All()
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	if len(all) == 0 {
		t.Fatal("All returned no releases")
	}
	for i := 1; i < len(all); i++ {
		if compareVersions(all[i-1].Version, all[i].Version) <= 0 {
			t.Errorf("releases not sorted newest first: %s before %s", all[i-1].Version, all[i].Version)
		}
	}
	if all[0].Version != CurrentVersion {
		t.Errorf("newest release = %s, CurrentVersion = %s", all[0].Version, CurrentVersion)
	}
	for _, rel := range all {
		if rel.Title == "" || rel.ReleasedAt.IsZero() || len(rel.Sections) == 0 {
			t.Errorf("release %s has incomplete metadata", rel.Version)
		}
	}
}

func TestGet(t *testing.T) {
	rel, err := Get(CurrentVersion)
	if err != nil {
		t.Fatalf("Get(%s): %v", CurrentVersion, err)
	}
	if rel.Version != CurrentVersion {
		t.Errorf("Get version = %q, want %q", rel.Version, CurrentVersion)
	}
	if len(rel.Sections) == 0 || len(rel.Sections[0].Items) == 0 {
		t.Errorf("release %s has empty sections", rel.Version)
	}
	if _, err := Get("99.99.99"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get(unknown) error = %v, want ErrNotFound", err)
	}
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.8.2", "0.8.1", 1},
		{"0.8.10", "0.8.2", 1},
		{"0.9.0", "0.8.99", 1},
		{"0.8.1", "0.8.1", 0},
		{"0.8.1", "0.8.1-rc1", 1},
		{"0.8.1-rc1", "0.8.1-rc2", -1},
	}
	for _, c := range cases {
		if got := compareVersions(c.a, c.b); got != c.want {
			t.Errorf("compareVersions(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}
