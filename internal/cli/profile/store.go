// Package profile 管理多服务器 Profile：每个 Profile 记住服务端地址与登录令牌。
//
// 凭据文件权限固定 0600，且只落 server_url / token / expiry 三项——绝不保存明文密码。
// 每次写入前都先重读磁盘再做局部修改，TUI 与另一终端里的 ucli 同时运行时不会互相覆盖。
package profile

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"upload/internal/fsutil"
)

// EnvDir 覆盖配置目录的环境变量；测试与便携部署用。
const EnvDir = "UCLI_CONFIG_DIR"

// fileName 配置文件名。
const fileName = "profiles.json"

// Profile 一台 uploader 服务器的连接信息。
type Profile struct {
	ServerURL string `json:"server_url"`
	// Token 登录令牌（Bearer），未登录为空。
	Token string `json:"token,omitempty"`
	// Expiry 令牌过期的 Unix 毫秒时间戳；0 表示未知，按未过期处理。
	Expiry int64 `json:"expiry,omitempty"`
}

// LoggedIn 令牌是否存在且未过期。
func (p Profile) LoggedIn() bool {
	return p.Token != "" && (p.Expiry == 0 || time.Now().UnixMilli() < p.Expiry)
}

// fileData profiles.json 的落盘结构。
type fileData struct {
	Current  string              `json:"current"`
	Profiles map[string]*Profile `json:"profiles"`
}

// Store 凭据仓库。
type Store struct {
	path string
	mu   sync.Mutex
	data fileData
}

// ErrNoProfile 没有任何 Profile。
var ErrNoProfile = errors.New("尚未配置任何服务器 Profile，请先执行 ucli login -s <服务端地址> -u <账号>")

// ErrNotFound 指定名称的 Profile 不存在。
var ErrNotFound = errors.New("Profile 不存在")

var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$`)

// ValidName Profile 名称只允许字母数字与 . _ -：方便补全、也不会混进路径分隔符。
func ValidName(name string) bool { return nameRe.MatchString(name) }

// Dir 返回 ucli 配置目录：UCLI_CONFIG_DIR 优先，否则取系统用户配置目录下的 ucli
// （Linux 即 ~/.config/ucli）。
func Dir() (string, error) {
	if d := strings.TrimSpace(os.Getenv(EnvDir)); d != "" {
		return filepath.Clean(d), nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("无法确定用户配置目录（可设置 %s）: %w", EnvDir, err)
	}
	return filepath.Join(base, "ucli"), nil
}

// DefaultPath 返回默认凭据文件路径。
func DefaultPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, fileName), nil
}

// Open 打开默认凭据仓库；文件不存在时按空仓库处理。
func Open() (*Store, error) {
	path, err := DefaultPath()
	if err != nil {
		return nil, err
	}
	return OpenAt(path)
}

// OpenAt 打开指定路径的凭据仓库；传入目录时取其下的 profiles.json。
func OpenAt(path string) (*Store, error) {
	if ext := filepath.Ext(path); ext != ".json" {
		path = filepath.Join(path, fileName)
	}
	s := &Store{path: path}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

// Path 凭据文件路径。
func (s *Store) Path() string { return s.path }

// load 从磁盘读取；文件不存在视为空仓库，文件损坏则报错而不是静默清空。
func (s *Store) load() error {
	s.data = fileData{Profiles: map[string]*Profile{}}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("读取凭据文件失败: %w", err)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	var data fileData
	if err := json.Unmarshal(raw, &data); err != nil {
		return fmt.Errorf("凭据文件 %s 已损坏，请手动修复或删除后重新 login: %w", s.path, err)
	}
	if data.Profiles == nil {
		data.Profiles = map[string]*Profile{}
	}
	// current 指向不存在的 Profile（例如被别的进程删了）时回落到第一个，避免整条命令链路卡死。
	if _, ok := data.Profiles[data.Current]; !ok {
		data.Current = ""
	}
	s.data = data
	return nil
}

// save 原子写回，权限 0600。
func (s *Store) save() error {
	if s.data.Profiles == nil {
		s.data.Profiles = map[string]*Profile{}
	}
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	// 先建 0700 的私有目录；AtomicWrite 内部的 MkdirAll 对已存在的目录是空操作。
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("创建配置目录失败: %w", err)
	}
	return fsutil.AtomicWrite(s.path, raw, 0o600)
}

// mutate 重读磁盘 → 修改 → 写回，串行化本进程内的并发写，也不覆盖其他进程刚写入的变化。
func (s *Store) mutate(fn func(*fileData) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return err
	}
	if err := fn(&s.data); err != nil {
		return err
	}
	return s.save()
}

// namesOf 返回 data 里的 Profile 名称（按字典序）。调用方负责加锁。
func namesOf(d *fileData) []string {
	names := make([]string, 0, len(d.Profiles))
	for name := range d.Profiles {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Names 返回全部 Profile 名称（按字典序）。
func (s *Store) Names() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return namesOf(&s.data)
}

// Get 读取指定 Profile。
func (s *Store) Get(name string) (Profile, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.data.Profiles[name]
	if !ok {
		return Profile{}, false
	}
	return *p, true
}

// Current 返回当前使用的 Profile；没有任何 Profile 时返回 ErrNoProfile。
func (s *Store) Current() (string, Profile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.data.Profiles) == 0 {
		return "", Profile{}, ErrNoProfile
	}
	// 未显式指定（或指向已删除的 Profile）时取字典序第一个。
	if _, ok := s.data.Profiles[s.data.Current]; !ok {
		s.data.Current = namesOf(&s.data)[0]
	}
	return s.data.Current, *s.data.Profiles[s.data.Current], nil
}

// Resolve 按 name 取 Profile；name 为空时取当前 Profile。
func (s *Store) Resolve(name string) (string, Profile, error) {
	if name == "" {
		return s.Current()
	}
	p, ok := s.Get(name)
	if !ok {
		available := strings.Join(s.Names(), ", ")
		if available == "" {
			return "", Profile{}, ErrNoProfile
		}
		return "", Profile{}, fmt.Errorf("Profile %q 不存在（可用: %s）", name, available)
	}
	return name, p, nil
}

// Use 切换当前 Profile。
func (s *Store) Use(name string) error {
	return s.mutate(func(d *fileData) error {
		if _, ok := d.Profiles[name]; !ok {
			return fmt.Errorf("Profile %q 不存在（可用: %s）", name, strings.Join(namesOf(d), ", "))
		}
		d.Current = name
		return nil
	})
}

// NormalizeURL 规范化服务端地址：补 http://、去末尾斜杠，并校验协议与主机。
func NormalizeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("服务端地址不能为空")
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("服务端地址 %q 无效", raw)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("服务端地址只支持 http:// 或 https://，实际为 %q", u.Scheme)
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawQuery = ""
	u.Fragment = ""
	return strings.TrimRight(u.String(), "/"), nil
}

// Add 新增或更新 Profile。服务端地址变化时清空旧令牌——令牌只对签发它的那台服务有效。
// name 为空时按主机名生成。
func (s *Store) Add(name, serverURL string) (string, error) {
	serverURL, err := NormalizeURL(serverURL)
	if err != nil {
		return "", err
	}
	if name == "" {
		name = DefaultName(serverURL)
	}
	if !ValidName(name) {
		return "", fmt.Errorf("Profile 名称 %q 非法：只允许字母数字与 . _ -，且以字母数字开头、不超过 32 字符", name)
	}
	err = s.mutate(func(d *fileData) error {
		prev, exists := d.Profiles[name]
		if !exists {
			d.Profiles[name] = &Profile{ServerURL: serverURL}
			// 第一个 Profile 自动设为当前使用。
			if d.Current == "" {
				d.Current = name
			}
			return nil
		}
		if prev.ServerURL != serverURL {
			prev.Token, prev.Expiry = "", 0
		}
		prev.ServerURL = serverURL
		return nil
	})
	return name, err
}

// NameOfURL 返回指向该服务端地址的 Profile 名（多个时取字典序第一个）；没有则返回空串。
func (s *Store) NameOfURL(serverURL string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, name := range namesOf(&s.data) {
		if p := s.data.Profiles[name]; p != nil && p.ServerURL == serverURL {
			return name
		}
	}
	return ""
}

// DefaultName 按服务端主机名生成 Profile 名称（非法字符替换为 -）。
func DefaultName(serverURL string) string {
	host := serverURL
	if u, err := url.Parse(serverURL); err == nil && u.Host != "" {
		host = u.Host
	}
	host = strings.ReplaceAll(host, ":", "-")
	var b strings.Builder
	for _, r := range strings.ToLower(host) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '_':
			b.WriteRune(r)
		default:
			if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
				b.WriteRune('-')
			}
		}
	}
	name := strings.Trim(b.String(), "-")
	if name == "" || len(name) > 32 {
		return "default"
	}
	return name
}

// Remove 删除 Profile。
func (s *Store) Remove(name string) error {
	return s.mutate(func(d *fileData) error {
		if _, ok := d.Profiles[name]; !ok {
			return fmt.Errorf("Profile %q 不存在", name)
		}
		delete(d.Profiles, name)
		if d.Current == name {
			d.Current = ""
		}
		return nil
	})
}

// SetToken 保存登录令牌与过期时间（Unix 毫秒）。
func (s *Store) SetToken(name, token string, expiry int64) error {
	return s.mutate(func(d *fileData) error {
		p, ok := d.Profiles[name]
		if !ok {
			return fmt.Errorf("Profile %q 不存在", name)
		}
		p.Token, p.Expiry = token, expiry
		return nil
	})
}

// ClearToken 清除登录令牌（退出登录 / 令牌失效）。
func (s *Store) ClearToken(name string) error {
	return s.SetToken(name, "", 0)
}
