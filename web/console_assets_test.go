package web

import (
	"bytes"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
	"testing"
)

func TestSingleConsoleFavicon(t *testing.T) {
	icons := regexp.MustCompile(`(?i)<link\s+[^>]*\brel=["'](?:shortcut\s+)?icon["'][^>]*>`).FindAllString(IndexHTML, -1)
	if len(icons) != 1 {
		t.Fatalf("控制台需要唯一的品牌图标，实际为 %d 个", len(icons))
	}
	href := regexp.MustCompile(`href="data:image/svg\+xml,([^"]+)"`).FindStringSubmatch(icons[0])
	if href == nil {
		t.Fatal("缺少离线 SVG 图标")
	}
	svg, err := url.PathUnescape(href[1])
	if err != nil {
		t.Fatal(err)
	}
	logo, err := os.ReadFile("logo.svg")
	if err != nil {
		t.Fatal(err)
	}
	if svg != strings.TrimSpace(strings.ReplaceAll(string(logo), "\r\n", "\n")) {
		t.Fatal("站点图标与 web/logo.svg 不一致，请重新执行 node web/console/sync-assets.mjs")
	}
}

// 从实际入口跟踪 Vite 产物。重建会改变文件名，漏带按需加载的模块则可能只在手机或打开动效时暴露。
func TestConsoleAssets(t *testing.T) {
	handler := VendorHandler()
	check := func(url string) []byte {
		t.Helper()
		data, err := vendorFS.ReadFile(strings.TrimPrefix(url, "/"))
		if err != nil {
			t.Fatalf("%s 未正确嵌入: %v", url, err)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
		if rec.Code != http.StatusOK || len(data) == 0 || !bytes.Equal(rec.Body.Bytes(), data) {
			t.Fatalf("%s 响应与嵌入资源不符: status=%d, body=%d, embedded=%d", url, rec.Code, rec.Body.Len(), len(data))
		}
		ct := rec.Header().Get("Content-Type")
		media, _, err := mime.ParseMediaType(ct)
		if err != nil {
			t.Fatalf("%s Content-Type 无效: %q", url, ct)
		}
		switch path.Ext(url) {
		case ".css":
			if media != "text/css" {
				t.Errorf("%s 样式表类型错误: %q", url, ct)
			}
		case ".js":
			if media != "text/javascript" && media != "application/javascript" {
				t.Errorf("%s 模块类型错误: %q", url, ct)
			}
		}
		return data
	}

	// 入口必须由浏览器作为 ES 模块和样式表加载，属性顺序不限。
	script := regexp.MustCompile(`<script\s[^>]*\bsrc\s*=\s*["'](/vendor/console/[^"']+\.js)["'][^>]*>`).FindStringSubmatch(IndexHTML)
	if script == nil || !regexp.MustCompile(`\btype\s*=\s*["']module["']`).MatchString(script[0]) {
		t.Fatal("index.html 缺少控制台模块入口")
	}
	style := regexp.MustCompile(`<link\s[^>]*\bhref\s*=\s*["'](/vendor/console/[^"']+\.css)["'][^>]*>`).FindStringSubmatch(IndexHTML)
	if style == nil || !regexp.MustCompile(`\brel\s*=\s*["']stylesheet["']`).MatchString(style[0]) {
		t.Fatal("index.html 缺少控制台样式表")
	}
	check(style[1])
	entry := check(script[1])
	imports := regexp.MustCompile(`\bimport\s*\(\s*["']([^"']+)["']`).FindAllSubmatch(entry, -1)
	if len(imports) == 0 {
		t.Fatalf("%s 缺少按需加载的模块", script[1])
	}
	for _, match := range imports {
		ref := string(match[1])
		if !strings.HasPrefix(ref, "./") || !strings.HasSuffix(ref, ".js") {
			t.Fatalf("%s 引用的模块应为本地相对路径: %q", script[1], ref)
		}
		check(path.Join(path.Dir(script[1]), ref))
	}
}
