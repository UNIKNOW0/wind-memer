package paths

import (
	"path/filepath"
	"testing"
)

func TestEnvOverrides(t *testing.T) {
	t.Setenv("MEMER_DATA_DIR", `D:\data`)
	t.Setenv("MEMER_CACHE_DIR", `D:\cache`)
	t.Setenv("MEMER_CONFIG_DIR", `D:\conf`)

	if got, want := DataDir(), `D:\data`; got != want {
		t.Errorf("DataDir = %q, want %q", got, want)
	}
	if got, want := CacheDir(), `D:\cache`; got != want {
		t.Errorf("CacheDir = %q, want %q", got, want)
	}
	if got, want := ConfigDir(), `D:\conf`; got != want {
		t.Errorf("ConfigDir = %q, want %q", got, want)
	}
	if got, want := DBPath(), filepath.Join(`D:\data`, "memes.db"); got != want {
		t.Errorf("DBPath = %q, want %q", got, want)
	}
	if got, want := ThumbsDir(), filepath.Join(`D:\cache`, "thumbs"); got != want {
		t.Errorf("ThumbsDir = %q, want %q", got, want)
	}
	if got, want := ConfigPath(), filepath.Join(`D:\conf`, "config.toml"); got != want {
		t.Errorf("ConfigPath = %q, want %q", got, want)
	}
	if got, want := LogPath(), filepath.Join(`D:\data`, "memer.log"); got != want {
		t.Errorf("LogPath = %q, want %q", got, want)
	}
}

func TestLocalAppDataDefaults(t *testing.T) {
	t.Setenv("MEMER_DATA_DIR", "")
	t.Setenv("MEMER_CACHE_DIR", "")
	t.Setenv("MEMER_CONFIG_DIR", "")
	t.Setenv("LOCALAPPDATA", `C:\Users\u\AppData\Local`)
	t.Setenv("APPDATA", `C:\Users\u\AppData\Roaming`)

	if got, want := DataDir(), `C:\Users\u\AppData\Local\memer`; got != want {
		t.Errorf("DataDir = %q, want %q", got, want)
	}
	if got, want := ConfigDir(), `C:\Users\u\AppData\Roaming\memer`; got != want {
		t.Errorf("ConfigDir = %q, want %q", got, want)
	}
}

func TestEnsureDirsCreatesFolders(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MEMER_DATA_DIR", filepath.Join(root, "data"))
	t.Setenv("MEMER_CACHE_DIR", filepath.Join(root, "cache"))
	t.Setenv("MEMER_CONFIG_DIR", filepath.Join(root, "conf"))

	if err := EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	if got, want := ThumbsDir(), filepath.Join(root, "cache", "thumbs"); got != want {
		t.Errorf("ThumbsDir = %q, want %q", got, want)
	}
}
