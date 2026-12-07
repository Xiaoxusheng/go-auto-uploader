package recorder

import (
	"encoding/json"
	"testing"
)

func TestParseLineBilibili(t *testing.T) {
	isP, platform, room, _, _, fl := ParseLine("https://live.bilibili.com/23058,主播:某主播,录屏:1,截屏:1")
	if isP || platform != "Bilibili" || room != "23058" || fl.Record != true {
		t.Fatalf("bilibili parse: isP=%v platform=%q room=%q flags=%+v", isP, platform, room, fl)
	}

	// b23.tv 短链识别为 Bilibili 平台（分享码即房间号字段，添加入口再解析为真实房间）
	_, platform, room, _, _, _ = ParseLine("https://b23.tv/1Xy2zAb")
	if platform != "Bilibili" || room == "" {
		t.Fatalf("b23.tv parse: platform=%q room=%q", platform, room)
	}
}

func TestParseLineTwitch(t *testing.T) {
	_, platform, room, _, _, _ := ParseLine("https://www.twitch.tv/SomeChannel,主播:老外")
	if platform != "Twitch" || room != "SomeChannel" {
		t.Fatalf("twitch parse: platform=%q room=%q", platform, room)
	}
}

func TestPickBilibiliQN(t *testing.T) {
	full := []int{80, 150, 250, 400, 10000}
	cases := []struct {
		quality string
		want    int
	}{
		{"uhd", 10000},
		{"hd", 250},
		{"sd", 150},
	}
	for _, c := range cases {
		if got := pickBilibiliQN(full, c.quality); got != c.want {
			t.Fatalf("pickBilibiliQN(%v, %q)=%d want %d", full, c.quality, got, c.want)
		}
	}

	// 无原画时 uhd 就近取最高档；目标档缺失时 sd 就近取最低档
	noOriginal := []int{150, 250, 400}
	if got := pickBilibiliQN(noOriginal, "uhd"); got != 400 {
		t.Fatalf("uhd fallback=%d want 400", got)
	}
	noTarget := []int{400, 250, 80}
	if got := pickBilibiliQN(noTarget, "sd"); got != 80 {
		t.Fatalf("sd fallback=%d want 80", got)
	}
}

func TestParseTwitchMasterPlaylist(t *testing.T) {
	master := `#EXTM3U
#EXT-X-VERSION:5
#EXT-X-STREAM-INF:BANDWIDTH=6517113,RESOLUTION=1920x1080,CODECS="avc1.64002A,mp4a.40.2",FRAME-RATE=60.000
https://video-weaver.a.hls.ttvnw.net/v1/playlist/high.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=1777965,RESOLUTION=1280x720,CODECS="avc1.64001F,mp4a.40.2",FRAME-RATE=60.000
https://video-weaver.b.hls.ttvnw.net/v1/playlist/mid.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=315972,RESOLUTION=640x360,CODECS="av01.0.04M.08,mp4a.40.2",FRAME-RATE=30.000
https://video-weaver.c.hls.ttvnw.net/v1/playlist/low.m3u8
`
	variants := parseTwitchMasterPlaylist(master)
	if len(variants) != 3 {
		t.Fatalf("variants=%d want 3", len(variants))
	}
	if variants[0].URL != "https://video-weaver.a.hls.ttvnw.net/v1/playlist/high.m3u8" {
		t.Fatalf("first variant=%q", variants[0].URL)
	}

	// pickTwitchVariant 只保留 h264 分档
	if got := pickTwitchVariant(variants, "uhd"); got != "https://video-weaver.a.hls.ttvnw.net/v1/playlist/high.m3u8" {
		t.Fatalf("uhd pick=%q", got)
	}
	if got := pickTwitchVariant(variants, "sd"); got != "https://video-weaver.b.hls.ttvnw.net/v1/playlist/mid.m3u8" {
		t.Fatalf("sd pick=%q (h264-only list)", got)
	}

	// 全部非 h264 时回退为原始列表
	hevcOnly := []twitchVariant{
		{Bandwidth: 6000000, Codecs: "hvc1.1.6.L150.90", URL: "https://weaver/h265-high.m3u8"},
		{Bandwidth: 1000000, Codecs: "hvc1.1.6.L90.90", URL: "https://weaver/h265-low.m3u8"},
	}
	if got := pickTwitchVariant(hevcOnly, "uhd"); got != "https://weaver/h265-high.m3u8" {
		t.Fatalf("hevc fallback pick=%q", got)
	}
}

func TestBilibiliNormalizeRoomID(t *testing.T) {
	if got := bilibiliNormalizeRoomID(" https://live.bilibili.com/h5/23058?spm=x "); got != "23058" {
		t.Fatalf("normalize full url=%q", got)
	}
	if got := bilibiliNormalizeRoomID("23058"); got != "23058" {
		t.Fatalf("normalize plain=%q", got)
	}
}

func TestTwitchStreamMetaUnmarshal(t *testing.T) {
	// GQL 响应带 data 包装层，缺层会把 user 解析成 nil 而误报「频道不存在」
	body := `{"data":{"user":{"login":"seoi1016","displayName":"정서이_","profileImageURL":"https://cdn.example/a.jpeg","stream":{"id":"1","type":"live","title":"t","viewersCount":755}}},"extensions":{}}`

	var meta twitchStreamMeta
	if err := json.Unmarshal([]byte(body), &meta); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if meta.Data.User == nil {
		t.Fatal("user 解析为 nil")
	}
	if meta.Data.User.DisplayName != "정서이_" || meta.Data.User.Stream == nil || meta.Data.User.Stream.Type != "live" {
		t.Fatalf("字段解析错误: %+v", meta.Data.User)
	}

	// 离线频道：user 存在但 stream 为 null
	offline := `{"data":{"user":{"login":"a","displayName":"A","stream":null}}}`
	var m2 twitchStreamMeta
	json.Unmarshal([]byte(offline), &m2)
	if m2.Data.User == nil || m2.Data.User.Stream != nil {
		t.Fatalf("离线频道解析错误: %+v", m2.Data.User)
	}
}

func TestTwitchAuthTokenExtraction(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"   ", ""},
		// 裸 OAuth Token
		{"95j2opi8z9ho69m1nglwt2z6b00s3o", "95j2opi8z9ho69m1nglwt2z6b00s3o"},
		// 整串 Cookie：自动提取 auth-token
		{
			"server_session_id=675bbbb6cc2b4f1d9a5525495f2781c8;auth-token=95j2opi8z9ho69m1nglwt2z6b00s3o;api_token=twilight.d4d8ec21e50147c09837d9ba0489ac04;unique_id=qJsm3Sgn4CZxywg2QSpCdbgOB4JmTg2B",
			"95j2opi8z9ho69m1nglwt2z6b00s3o",
		},
		// twilight-user JSON 里是 authToken（无连字符），不得误截
		{
			"twilight-user={%22authToken%22:%22aaabbb%22};auth-token=cccddd",
			"cccddd",
		},
		// k=v 形态但没有 auth-token：放弃登录态
		{"server_session_id=abc;experiment_overrides={}", ""},
	}

	for _, c := range cases {
		builtinCookies = &BuiltinCookieConfig{Twitch: c.in}
		if got := twitchAuthToken(); got != c.want {
			t.Fatalf("twitchAuthToken(%q)=%q want %q", c.in, got, c.want)
		}
	}
	builtinCookies = nil
}

func TestPickDouyinStreamURL(t *testing.T) {
	flv := map[string]string{
		"FULL_HD1": "https://flv.example/fhd.flv",
		"SD1":      "https://flv.example/sd.flv",
	}
	hls := map[string]string{
		"FULL_HD1": "https://hls.example/fhd.m3u8",
		"SD1":      "https://hls.example/sd.m3u8",
	}

	// hd 缺 HD1 时按降级链命中 FULL_HD1（不再随机遍历 map）
	if got := pickDouyinStreamURL(flv, hls, "hd", false); got != "https://flv.example/fhd.flv" {
		t.Fatalf("hd degrade = %q", got)
	}
	// 短时断流 preferHLS=true 时优先选 HLS
	if got := pickDouyinStreamURL(flv, hls, "hd", true); got != "https://hls.example/fhd.m3u8" {
		t.Fatalf("hd preferHLS = %q", got)
	}
	// 仅有 HLS 未知键时仍能确定性兜底
	onlyHLS := map[string]string{"Z_KEY": "https://hls/z.m3u8", "A_KEY": "https://hls/a.m3u8"}
	if got := pickDouyinStreamURL(nil, onlyHLS, "uhd", false); got != "https://hls/a.m3u8" {
		t.Fatalf("hls fallback = %q", got)
	}
}

func TestBilibiliOrderedHostsAndRotation(t *testing.T) {
	codec := &bilibiliCodec{
		BaseURL: "/live-bvc/123.flv?",
		URLInfo: []bilibiliURLInfo{
			{Host: "https://cn-mcdn-01.bilivideo.com", Extra: "k=mcdn"},
			{Host: "https://d1--cn-gotcha01.bilivideo.com", Extra: "k=g1"},
			{Host: "https://pcdn-02.bilivideo.com", Extra: "k=pcdn"},
			{Host: "https://d1--ov-gotcha05.bilivideo.com", Extra: "k=g5"},
		},
	}

	// mcdn/pcdn 降权后顺序应为: g1 → g5 → mcdn → pcdn
	if got := buildBilibiliStreamURLWithOffset(codec, 0); got != "https://d1--cn-gotcha01.bilivideo.com/live-bvc/123.flv?k=g1" {
		t.Fatalf("offset 0 = %q", got)
	}
	if got := buildBilibiliStreamURLWithOffset(codec, 1); got != "https://d1--ov-gotcha05.bilivideo.com/live-bvc/123.flv?k=g5" {
		t.Fatalf("offset 1 = %q", got)
	}
	if got := buildBilibiliStreamURLWithOffset(codec, 2); got != "https://cn-mcdn-01.bilivideo.com/live-bvc/123.flv?k=mcdn" {
		t.Fatalf("offset 2 = %q", got)
	}
	if got := buildBilibiliStreamURLWithOffset(codec, 4); got != "https://d1--cn-gotcha01.bilivideo.com/live-bvc/123.flv?k=g1" {
		t.Fatalf("offset wrap = %q", got)
	}
}

func TestSoopPickPreset(t *testing.T) {
	presets := []soopParsedPreset{
		{Name: "original", Res: 1080, BPS: 8000},
		{Name: "hd4k", Res: 1080, BPS: 6000},
		{Name: "hd", Res: 720, BPS: 3000},
		{Name: "sd", Res: 480, BPS: 1000},
	}
	if got := soopPickPreset(presets, "uhd"); got != "original" {
		t.Fatalf("uhd = %q want original", got)
	}
	if got := soopPickPreset(presets, "hd"); got != "hd" {
		t.Fatalf("hd = %q want hd (must not match hd4k)", got)
	}
	if got := soopPickPreset(presets, "sd"); got != "sd" {
		t.Fatalf("sd = %q want sd", got)
	}
}

func TestOverseasProxyPrecedence(t *testing.T) {
	oldCfg := *Config()
	defer SetConfig(&oldCfg)

	t.Setenv("HTTPS_PROXY", "http://env-proxy:8080")
	SetConfig(&BuiltinConfig{OverseasProxy: "socks5://cfg-proxy:1080"})
	if got := overseasProxyURL(); got != "socks5://cfg-proxy:1080" {
		t.Fatalf("配置优先应返回 cfg-proxy，实际 %q", got)
	}

	SetConfig(&BuiltinConfig{OverseasProxy: ""})
	if got := overseasProxyURL(); got != "http://env-proxy:8080" {
		t.Fatalf("留空应回退环境变量，实际 %q", got)
	}
}

func TestOnCookiesUpdatedResetsErrorsAndHealth(t *testing.T) {
	builtinCookieProbes.Store("Douyin", &cookieProbeState{consecutiveErrors: 12})
	builtinCookieHealth.Store("Douyin", CookieHealth{Platform: "Douyin", State: "suspect"})
	t.Cleanup(func() {
		builtinCookieProbes.Delete("Douyin")
		builtinCookieHealth.Delete("Douyin")
	})

	// 更新新 Cookie → 清零错误计数并转 unknown 待复检
	onCookiesUpdated(BuiltinCookieConfig{Douyin: "old"}, BuiltinCookieConfig{Douyin: "new"})
	stAny, _ := builtinCookieProbes.Load("Douyin")
	if stAny.(*cookieProbeState).consecutiveErrors != 0 {
		t.Fatal("更新 Cookie 后应清零连续错误计数")
	}
	hAny, ok := builtinCookieHealth.Load("Douyin")
	if !ok || hAny.(CookieHealth).State != "unknown" {
		t.Fatalf("更新后状态应重置为 unknown，实际 %+v", hAny)
	}

	// 清空 Cookie → 删除旧健康状态
	onCookiesUpdated(BuiltinCookieConfig{Douyin: "new"}, BuiltinCookieConfig{Douyin: ""})
	if _, ok := builtinCookieHealth.Load("Douyin"); ok {
		t.Fatal("清空 Cookie 后应移除健康告警")
	}
}
