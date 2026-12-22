package settings_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/knotia-project/knotia/server/settings"
)

func TestStoreFileRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	st, err := settings.Load(path)
	if err != nil {
		t.Fatalf("Load missing: %v", err)
	}
	if _, ok := st.Get("edit_window"); ok {
		t.Errorf("missing file should have no values")
	}
	if err := st.Replace(map[string]string{
		"edit_window":   "24h",
		"web_dir":       "",
		"media_storage": "local",
	}); err != nil {
		t.Fatalf("Replace: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("file mode = %o, want 600", info.Mode().Perm())
	}
	reloaded, err := settings.Load(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if v, ok := reloaded.Get("edit_window"); !ok || v != "24h" {
		t.Errorf("edit_window = %q ok=%v", v, ok)
	}
	if v, ok := reloaded.Get("web_dir"); !ok || v != "" {
		t.Errorf("explicit empty override lost: %q ok=%v", v, ok)
	}
	all := reloaded.All()
	all["edit_window"] = "changed"
	if v, _ := reloaded.Get("edit_window"); v != "24h" {
		t.Errorf("All should return a copy")
	}
}
