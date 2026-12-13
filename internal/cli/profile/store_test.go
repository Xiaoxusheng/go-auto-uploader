package profile

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestStoreLifecycle(t *testing.T) {
	s, err := OpenAt(t.TempDir())
	if err != nil {
		t.Fatalf("打开空仓库失败: %v", err)
	}
	if _, _, err := s.Current(); err != ErrNoProfile {
		t.Fatalf("空仓库应返回 ErrNoProfile，实际 %v", err)
	}

	name, err := s.Add("", "127.0.0.1:8080/")
	if err != nil {
		t.Fatalf("新增 Profile 失败: %v", err)
	}
	if name != "127.0.0.1-8080" {
		t.Errorf("应按主机名生成名称，实际 %q", name)
	}
	if _, err := s.Add("", "https://rec.example.com"); err != nil {
		t.Fatalf("新增第二个 Profile 失败: %v", err)
	}

	// 第一个 Profile 自动成为当前。
	cur, p, err := s.Current()
	if err != nil || cur != name || p.ServerURL != "http://127.0.0.1:8080" {
		t.Fatalf("当前 Profile 应为 %q 且地址补全 http://，实际 %q %+v err=%v", name, cur, p, err)
	}
	if p.LoggedIn() {
		t.Error("未保存令牌时不应视为已登录")
	}

	expiry := time.Now().Add(time.Hour).UnixMilli()
	if err := s.SetToken(name, "tok", expiry); err != nil {
		t.Fatalf("保存令牌失败: %v", err)
	}
	if err := s.Use("rec.example.com"); err != nil {
		t.Fatalf("切换 Profile 失败: %v", err)
	}

	// 重新打开：令牌、当前 Profile 都应还在。
	s2, err := OpenAt(s.Path())
	if err != nil {
		t.Fatalf("重新打开失败: %v", err)
	}
	cur, p, err = s2.Current()
	if err != nil || cur != "rec.example.com" {
		t.Fatalf("当前 Profile 应保持为 rec.example.com，实际 %q err=%v", cur, err)
	}
	got, _ := s2.Get(name)
	if !got.LoggedIn() || got.Token != "tok" || got.Expiry != expiry {
		t.Errorf("令牌未持久化: %+v", got)
	}

	// 过期令牌视为未登录。
	if err := s2.SetToken(name, "tok", time.Now().Add(-time.Second).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	got, _ = s2.Get(name)
	if got.LoggedIn() {
		t.Error("过期令牌不应视为已登录")
	}

	// 改服务端地址会清掉旧令牌（令牌只对签发它的服务有效）。
	if err := s2.SetToken(name, "tok", expiry); err != nil {
		t.Fatal(err)
	}
	if _, err := s2.Add(name, "http://10.0.0.2:8080"); err != nil {
		t.Fatal(err)
	}
	got, _ = s2.Get(name)
	if got.Token != "" {
		t.Error("服务端地址变化后应清空旧令牌")
	}

	if err := s2.Remove("rec.example.com"); err != nil {
		t.Fatal(err)
	}
	if err := s2.Remove("rec.example.com"); err == nil {
		t.Error("重复删除应报错")
	}
	if err := s2.Use("nope"); err == nil {
		t.Error("切换到不存在的 Profile 应报错")
	}
	if _, _, err := s2.Resolve("nope"); err == nil {
		t.Error("解析不存在的 Profile 应报错")
	}
	if n, _, err := s2.Resolve(""); err != nil || n != name {
		t.Errorf("空名称应解析为当前 Profile %q，实际 %q err=%v", name, n, err)
	}
}

func TestOpenRejectsCorruptFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, fileName)
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenAt(dir); err == nil {
		t.Fatal("凭据文件损坏时应报错，而不是静默清空")
	}
	// current 指向已不存在的 Profile 时要能自愈。
	ok := `{"current":"gone","profiles":{"a":{"server_url":"http://a"}}}`
	if err := os.WriteFile(path, []byte(ok), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := OpenAt(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cur, _, err := s.Current(); err != nil || cur != "a" {
		t.Errorf("失效的 current 应回落到第一个 Profile，实际 %q err=%v", cur, err)
	}
}

func TestFilePermissionIs0600(t *testing.T) {
	s, err := OpenAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add("a", "http://a"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		t.Skip("Windows 不支持 Unix 权限位")
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("凭据文件权限应为 0600，实际 %o", perm)
	}
}

func TestMutateReloadsFromDisk(t *testing.T) {
	dir := t.TempDir()
	a, _ := OpenAt(dir)
	b, _ := OpenAt(dir)
	if _, err := a.Add("a", "http://a"); err != nil {
		t.Fatal(err)
	}
	// b 是在 a.Add 之前打开的；它之后的写入不能把 a 抹掉。
	if _, err := b.Add("b", "http://b"); err != nil {
		t.Fatal(err)
	}
	// 以磁盘内容为准：两个 Profile 都还在。
	fresh, err := OpenAt(dir)
	if err != nil {
		t.Fatal(err)
	}
	if names := strings.Join(fresh.Names(), ","); names != "a,b" {
		t.Errorf("写入前应重读磁盘合并，实际磁盘上只剩 %q", names)
	}
}

func TestAddValidation(t *testing.T) {
	s, _ := OpenAt(t.TempDir())
	if _, err := s.Add("", "ftp://x"); err == nil {
		t.Error("非 http(s) 协议应被拒绝")
	}
	if _, err := s.Add("", "   "); err == nil {
		t.Error("空地址应被拒绝")
	}
	if _, err := s.Add("bad/name", "http://x"); err == nil {
		t.Error("含路径分隔符的名称应被拒绝")
	}
	if !ValidName("prod-1.x_y") {
		t.Error("字母数字与 . _ - 应为合法名称")
	}

	// 并发写入不能死锁、不能丢数据。
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = s.Add("p", "http://x")
			_, _, _ = s.Current()
			_ = s.Names()
		}()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("并发读写死锁")
	}
}
