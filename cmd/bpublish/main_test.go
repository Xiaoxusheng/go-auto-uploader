package main

import "testing"

// 上传前的本地校验：B 站的硬性要求不满足时，等整个视频传完才会被拒。
func TestValidateArchiveParams(t *testing.T) {
	cases := []struct {
		name      string
		tag       string
		copyright int
		source    string
		ok        bool
	}{
		{"自制 + 有标签", "舞蹈,直播", 1, "", true},
		{"转载 + 有来源", "舞蹈", 2, "https://example.com/x", true},
		{"中文逗号分隔的标签", "舞蹈，直播", 1, "", true},
		{"标签为空", "", 1, "", false},
		{"只有分隔符", " , ， ", 1, "", false},
		{"转载缺来源", "舞蹈", 2, "  ", false},
		{"版权取值非法", "舞蹈", 3, "", false},
		{"版权为 0", "舞蹈", 0, "", false},
	}
	for _, c := range cases {
		if err := validateArchiveParams(c.tag, c.copyright, c.source); (err == nil) != c.ok {
			t.Errorf("%s: validateArchiveParams 返回 %v，期望 ok=%v", c.name, err, c.ok)
		}
	}
}
