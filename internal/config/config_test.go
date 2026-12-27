package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestDefaultAndSaveLoad(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	st := NewStore(p)
	err := st.LoadFromDisk(CLI{Dirs: "/a,/b", Workers: 5, ScanInterval: 10, Server: "http://x"})
	if err != nil {
		t.Fatal(err)
	}
	c := st.Get()
	if c.Workers != 5 || len(c.Dirs) != 2 || c.Dirs[0] != "/a" {
		t.Fatalf("unexpected cfg %+v", c)
	}

	st.Update(func(x *Config) { x.ConvertMP4 = true })
	if err := st.Save(); err != nil {
		t.Fatal(err)
	}

	st2 := NewStore(p)
	if _, err := Load(p); err != nil {
		t.Fatal(err)
	}
	if err := st2.LoadFromDisk(CLI{}); err != nil {
		t.Fatal(err)
	}
	if !st2.Get().ConvertMP4 {
		t.Fatal("ConvertMP4 should persist")
	}
	if st2.Get().Workers != 5 {
		t.Fatal("workers should persist")
	}
}

func TestGetCopiesDirs(t *testing.T) {
	st := NewStore(filepath.Join(t.TempDir(), "c.json"))
	st.Replace(Config{Dirs: []string{"x"}, Workers: 1})
	got := st.Get()
	got.Dirs[0] = "hacked"
	if st.Get().Dirs[0] != "x" {
		t.Fatal("Get must copy Dirs slice")
	}
}

func TestValidate(t *testing.T) {
	c := Config{Workers: 0, ScanInterval: 0}
	if c.Validate() == nil {
		t.Fatal("should fail")
	}
	c.Workers, c.ScanInterval = 1, 1
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	_ = os.TempDir()
}

// 历史散落配置文件应被合并进 config.json 并改名 .bak，且旧字段语义不丢。
func TestMigrateLegacy(t *testing.T) {
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)

	files := map[string]string{
		"builtin_config.json":  `{"quality":"hd","segment_time":5,"watermark_text":"abc"}`,
		"builtin_cookies.json": `{"douyin":"ck1"}`,
		"bilibili_config.json": `{"enable":true,"tid":174}`,
	}
	for name, body := range files {
		if err := os.WriteFile(name, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}

	st := NewStore(filepath.Join(dir, "config.json"))
	if err := st.LoadFromDisk(CLI{Workers: 1, ScanInterval: 1}); err != nil {
		t.Fatal(err)
	}
	migrated, err := st.MigrateLegacy()
	if err != nil {
		t.Fatal(err)
	}
	if len(migrated) != 3 {
		t.Fatalf("migrated=%v", migrated)
	}

	c := st.Get()
	if c.Builtin.Quality != "hd" || c.Builtin.SegmentTime != 5 || c.Builtin.WatermarkText != "abc" {
		t.Fatalf("builtin=%+v", c.Builtin)
	}
	if c.Builtin.Cookies.Douyin != "ck1" {
		t.Fatalf("cookies=%+v", c.Builtin.Cookies)
	}
	if !c.Bilibili.Enable || c.Bilibili.Tid != 174 {
		t.Fatalf("bilibili=%+v", c.Bilibili)
	}
	if c.DataDirPath() != "./data" {
		t.Fatalf("dataDir=%q", c.DataDirPath())
	}

	for name := range files {
		if _, err := os.Stat(name); err == nil {
			t.Fatalf("%s 应已被改名", name)
		}
		if _, err := os.Stat(name + ".bak"); err != nil {
			t.Fatalf("%s.bak 缺失", name)
		}
	}

	// 二次迁移应无操作（幂等）
	if again, _ := st.MigrateLegacy(); len(again) != 0 {
		t.Fatalf("second migrate=%v", again)
	}
}

// 解析失败的历史文件必须保持原样，不能被改名吞掉。
func TestMigrateLegacyKeepsBrokenFile(t *testing.T) {
	dir := t.TempDir()
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)

	if err := os.WriteFile("builtin_config.json", []byte("{not json"), 0644); err != nil {
		t.Fatal(err)
	}
	st := NewStore(filepath.Join(dir, "config.json"))
	if _, err := st.MigrateLegacy(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("builtin_config.json"); err != nil {
		t.Fatal("损坏的历史文件应保持原样以便人工修复")
	}
}

func TestBuiltinDefaults(t *testing.T) {
	b := BuiltinSettings{}
	b.ApplyDefaults()
	if b.Quality != "uhd" || b.CheckInterval != 30 || b.SavePath != "./downloads" ||
		b.WatermarkFontSize != 38 || b.WatermarkPosition != "bottom-right" {
		t.Fatalf("defaults=%+v", b)
	}
}

func TestLoadFromDiskRejectsInvalidConfigWithoutReplacingIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	st := NewStore(path)
	st.Replace(Config{Workers: 7})
	for _, raw := range []string{`{"workers": 9,}`, `{"workers":"bad"}`, "null", ""} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if err := st.LoadFromDisk(CLI{}); err == nil {
			t.Fatalf("无效配置应返回错误: %q", raw)
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != raw || st.Get().Workers != 7 {
			t.Fatalf("不应替换文件或内存: got=%q workers=%d err=%v", got, st.Get().Workers, err)
		}
	}
}

func TestUpdateAndSaveFailureLeavesSnapshotUntouched(t *testing.T) {
	st := NewStore(t.TempDir()) // 不能用普通文件替换目录
	st.Replace(Config{Workers: 3, Dirs: []string{"old"}, Builtin: BuiltinSettings{
		HighlightPoseGate: &HighlightPoseGateConfig{Enable: true, FPS: 4},
	}})
	err := st.UpdateAndSave(func(c *Config) {
		c.Workers = 8
		c.Dirs[0] = "new"
		c.Builtin.HighlightPoseGate.FPS = 2
	})
	got := st.Get()
	if err == nil || got.Workers != 3 || got.Dirs[0] != "old" || got.Builtin.HighlightPoseGate.FPS != 4 {
		t.Fatal("持久化失败泄漏了部分候选配置")
	}
}

func TestHighlightMergeGapRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	for _, tc := range []struct {
		raw  string
		want int
	}{
		{`{}`, 20},
		{`{"builtin":{}}`, 20},
		{`{"builtin":{"highlight_merge_gap":0}}`, 0},
		{`{"builtin":{"highlight_merge_gap":35}}`, 35},
	} {
		if err := os.WriteFile(path, []byte(tc.raw), 0600); err != nil {
			t.Fatal(err)
		}
		st := NewStore(path)
		if err := st.LoadFromDisk(CLI{}); err != nil {
			t.Fatal(err)
		}
		if err := st.Save(); err != nil {
			t.Fatal(err)
		}
		got, err := Load(path)
		if err != nil || got.Builtin.HighlightMergeGap != tc.want {
			t.Fatalf("%s: merge gap=%d, want=%d err=%v", tc.raw, got.Builtin.HighlightMergeGap, tc.want, err)
		}
	}
}

func TestSavePrivateConfig(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 文件权限由 ACL 控制")
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{}"), 0644); err != nil {
		t.Fatal(err)
	}
	st := NewStore(path)
	if err := st.LoadFromDisk(CLI{}); err != nil {
		t.Fatal(err)
	}
	if err := st.Save(); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0600 {
		t.Fatalf("配置文件权限为 %o，期望 0600", got)
	}
}
