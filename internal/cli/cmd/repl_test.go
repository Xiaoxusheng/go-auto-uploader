package cmd

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSplitCommandLine(t *testing.T) {
	cases := []struct {
		in   string
		want []string
		fail bool
	}{
		{`ls -P douyin`, []string{"ls", "-P", "douyin"}, false},
		{`flags 旺仔 --title-block "回放,带货, 挂机"`, []string{"flags", "旺仔", "--title-block", "回放,带货, 挂机"}, false},
		{`add 'https://live.douyin.com/123' --name "测试 主播"`, []string{"add", "https://live.douyin.com/123", "--name", "测试 主播"}, false},
		{`cfg set dirs D:\live,E:\rec`, []string{"cfg", "set", "dirs", `D:\live,E:\rec`}, false},
		{`   `, nil, false},
		{`flags "未闭合`, nil, true},
	}
	for _, c := range cases {
		got, err := splitCommandLine(c.in)
		if c.fail {
			if err == nil {
				t.Errorf("splitCommandLine(%q) 应报错", c.in)
			}
			continue
		}
		if err != nil {
			t.Errorf("splitCommandLine(%q) 意外报错: %v", c.in, err)
			continue
		}
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("splitCommandLine(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestREPLCompletion(t *testing.T) {
	// 1. 顶层短命令补全
	pref, cands := completeREPL("pa")
	if pref != "pa" {
		t.Fatalf("prefix = %q, want pa", pref)
	}
	foundPause := false
	for _, c := range cands {
		if c[0] == "pause" {
			foundPause = true
		}
	}
	if !foundPause {
		t.Errorf("补全 'pa' 应包含顶层短命令 pause，实际: %v", cands)
	}

	// 2. 子命令补全（带前导 ucli 兼容）
	_, cands = completeREPL("ucli live con")
	foundCfg := false
	for _, c := range cands {
		if c[0] == "config" {
			foundCfg = true
		}
	}
	if !foundCfg {
		t.Errorf("补全 'ucli live con' 应包含 config，实际: %v", cands)
	}

	// 3. Flag 补全
	pref, cands = completeREPL("ls --st")
	if pref != "--st" {
		t.Fatalf("flag prefix = %q, want --st", pref)
	}
	foundStatus := false
	for _, c := range cands {
		if c[0] == "--status" {
			foundStatus = true
		}
	}
	if !foundStatus {
		t.Errorf("补全 'ls --st' 应包含 --status，实际: %v", cands)
	}

	// 4. REPL 内置命令 exit / clear / help 补全
	_, cands = completeREPL("ex")
	foundExit := false
	for _, c := range cands {
		if c[0] == "exit" {
			foundExit = true
		}
	}
	if !foundExit {
		t.Errorf("补全 'ex' 应包含内置 exit，实际: %v", cands)
	}
}

func TestREPLHistoryPersistence(t *testing.T) {
	p := filepath.Join(t.TempDir(), "history")
	var h []string
	h = appendREPLHistory(h, "st")
	h = appendREPLHistory(h, "st") // 相邻去重
	h = appendREPLHistory(h, "ls -P douyin")
	saveREPLHistory(p, h)

	got := loadREPLHistory(p)
	if strings.Join(got, "|") != "st|ls -P douyin" {
		t.Errorf("历史记录持久化不符: %v", got)
	}
}
