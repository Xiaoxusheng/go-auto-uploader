package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeRemoteBasePathAndSafeBaseDir(t *testing.T) {
	t.Parallel()
	cases := []struct {
		raw      string
		wantBase string
		wantSafe string
	}{
		{"", "/home", "/home/_safe_uploads"},
		{"   ", "/home", "/home/_safe_uploads"},
		{"/home", "/home", "/home/_safe_uploads"},
		{"/百度网盘", "/百度网盘", "/百度网盘/_safe_uploads"},
		{"百度网盘", "/百度网盘", "/百度网盘/_safe_uploads"},
		{"/百度网盘/", "/百度网盘", "/百度网盘/_safe_uploads"},
		{`\百度网盘\直播归档\`, "/百度网盘/直播归档", "/百度网盘/直播归档/_safe_uploads"},
		{"/", "/", "/_safe_uploads"},
		{"///", "/", "/_safe_uploads"},
		{"/百度网盘/_safe_uploads", "/百度网盘/_safe_uploads", "/百度网盘/_safe_uploads"},
		{"/_safe_uploads", "/_safe_uploads", "/_safe_uploads"},
		{"../115网盘//子目录/", "/115网盘/子目录", "/115网盘/子目录/_safe_uploads"},
	}

	for _, tc := range cases {
		gotBase := NormalizeRemoteBasePath(tc.raw)
		if gotBase != tc.wantBase {
			t.Fatalf("NormalizeRemoteBasePath(%q) = %q, want %q", tc.raw, gotBase, tc.wantBase)
		}
		cfg := Config{RemoteBasePath: tc.raw}
		if gotSafe := cfg.SafeBaseDir(); gotSafe != tc.wantSafe {
			t.Fatalf("Config{RemoteBasePath:%q}.SafeBaseDir() = %q, want %q", tc.raw, gotSafe, tc.wantSafe)
		}
	}
}

func TestLoadLegacyConfigDefaultsRemoteBasePath(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	if err := os.WriteFile(p, []byte(`{"workers":4,"scanInterval":15,"remoteServer":"http://127.0.0.1:5244"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("Load 失败: %v", err)
	}
	if cfg.RemoteBasePath != "/home" || cfg.SafeBaseDir() != "/home/_safe_uploads" {
		t.Fatalf("旧配置缺省回退错误: base=%q safe=%q", cfg.RemoteBasePath, cfg.SafeBaseDir())
	}
}
