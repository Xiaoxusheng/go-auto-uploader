package recorder

import "testing"

func TestRecommendationPaste(t *testing.T) {
	const direct = "https://live.douyin.com/900000000002"
	const link = "https://www.douyin.com/?live_web_rid=900000000002&recommend=1"
	for _, line := range []string{link, link[8:], "【主播】 " + link, "[" + link + "](" + link + ")"} {
		if got, err := recorderAddURL(line); err != nil || got != direct {
			t.Errorf("推荐页解析错误 %q, %v", got, err)
		}
	}
	if _, err := recorderAddURL("[" + link + "](https://www.douyin.com/?live_web_rid=900000000001)"); err == nil {
		t.Error("同一行指向不同直播间时应拒绝")
	}
}

func TestRecommendationRoomID(t *testing.T) {
	const rid = "900000000002"
	for _, link := range []string{
		"https://www.douyin.com/?live_web_rid=900000000002&recommend=1",
		"https://douyin.com?recommend=1&live_web_rid=900000000002#player",
		"douyin.com/?live_web_rid=900000000002&recommend=1",
		"www.douyin.com/?live_web_rid=900000000002&recommend=1附带分享文字",
		"https://WWW.DOUYIN.COM/?live_web_rid=%3900000000002",
		"https://live.douyin.com/900000000002",
	} {
		t.Run(link, func(t *testing.T) {
			if got := ExtractRoomID(link); got != rid {
				t.Fatalf("got %q, want %q", got, rid)
			}
			paused, platform, id, name, _, flags := ParseLine("#" + link + ",主播:备注,录屏:1,截屏:0")
			if !paused || platform != "Douyin" || id != rid || name != "备注" || !flags.Record || flags.Screenshot {
				t.Fatalf("名单解析错误 %v %s %s %s %+v", paused, platform, id, name, flags)
			}
		})
	}
}

func TestRecommendationInvalid(t *testing.T) {
	for _, link := range []string{
		"https://www.douyin.com/?live_web_rid=",
		"https://www.douyin.com/?live_web_rid=123abc",
		"https://www.douyin.com/?live_web_rid=1&live_web_rid=2",
		"https://www.douyin.com/?live_web_rid=%xx",
		"https://live.douyin.com/123?live_web_rid=456",
		"https://www.douyin.com.evil.invalid/123?live_web_rid=456",
		"https://www.douyin.com@evil.invalid/123?live_web_rid=456",
	} {
		if got := ExtractRoomID(link); got != "" {
			t.Errorf("无效链接 %q 被误识别为 %q", link, got)
		}
	}
}
