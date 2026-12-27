package remote

import (
	"errors"
	"net/url"
	"strings"
)

// SameService 将协议、主机（忽略大小写）、归一化端口和部署路径一同视为凭据的使用范围。
func SameService(a, b string) bool {
	na, okA := normalizeServiceKey(a)
	nb, okB := normalizeServiceKey(b)
	if okA && okB {
		return na == nb
	}
	return strings.TrimRight(strings.TrimSpace(a), "/") == strings.TrimRight(strings.TrimSpace(b), "/")
}

func normalizeServiceKey(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	hostPort := host
	if strings.Contains(host, ":") {
		hostPort = "[" + host + "]"
	}
	if port != "" {
		hostPort += ":" + port
	}
	p := strings.TrimRight(u.EscapedPath(), "/")
	return scheme + "://" + hostPort + p, true
}

func validateService(server string) error {
	u, err := url.Parse(strings.TrimSpace(server))
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return errors.New("OpenList 地址必须是有效的 HTTP(S) 服务地址，不能包含账号、查询参数或片段")
	}
	return nil
}

// ValidateCredentialChange 阻止整包提交或增量更新把上一个服务的密码带到新地址。
func ValidateCredentialChange(oldServer, oldUser, oldPass, server, user, pass string) error {
	if SameService(oldServer, server) && oldUser == user {
		return nil
	}
	if server == "" && user == "" && pass == "" {
		return nil
	}
	if err := validateService(server); err != nil {
		return err
	}
	if oldPass != "" && pass == oldPass {
		return errors.New("更换 OpenList 服务或账号时请单独设置新密码，不能沿用旧密码")
	}
	if !SameService(oldServer, server) && (oldPass != "" || oldUser != "") && (strings.TrimSpace(user) == "" || pass == "") {
		return errors.New("更换 OpenList 服务时需要完整的新凭据")
	}
	return nil
}

// ResolveCheckCredentials 供控制台与 AI 预检共用，只有相同服务和账号允许回填密码。
func ResolveCheckCredentials(oldServer, oldUser, oldPass, server, user, pass string, admin bool) (string, string, string, error) {
	server = strings.TrimSpace(server)
	user = strings.TrimSpace(user)
	if server == "" {
		server = strings.TrimSpace(oldServer)
	}
	if err := validateService(server); err != nil {
		return "", "", "", err
	}
	if !SameService(oldServer, server) {
		if !admin || user == "" || pass == "" {
			return "", "", "", errors.New("检测其他 OpenList 服务需要管理员权限和完整的新凭据")
		}
	} else {
		if user == "" {
			user = oldUser
		}
		if user == oldUser && pass == "" {
			pass = oldPass
		}
	}
	if err := ValidateCredentialChange(oldServer, oldUser, oldPass, server, user, pass); err != nil {
		return "", "", "", err
	}
	return server, user, pass, nil
}
