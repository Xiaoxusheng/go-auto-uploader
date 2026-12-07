package danmaku

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	defaultDouyinIMFetchEndpoint = "https://live.douyin.com/webcast/im/fetch/"
	defaultDouyinDanmakuUA       = "Mozilla/5.0 (Windows NT 10.0; WOW64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/116.0.5845.97 Safari/537.36 Core/1.116.567.400 QQBrowser/19.7.6764.400"
	maxDanmakuDecompressBytes    = 8 << 20 // 8MB 解压硬上限，防止畸形包内存膨胀
)

// DouyinOptions 抖音旁路弹幕采集配置。
// 走 /webcast/im/fetch/ HTTP 增量拉取（复用仓库既有 a_bogus 签名 + Protobuf wire 解码），
// 无需外部 Node/Python 签名服务，单 Go 二进制开箱即用。
type DouyinOptions struct {
	RoomID     string // 抖音真实数字 room_id（来自 enter 接口 data.data[0].id_str）
	Cookie     string // 抖音 Cookie（用户配置或动态 ttwid）
	UserAgent  string
	SignABogus func(params, ua string) string
	HTTPClient *http.Client
	Endpoint   string // 留空默认 live.douyin.com/webcast/im/fetch/（测试可替换）
}

type douyinFetchResp struct {
	Events        []Event
	Cursor        string
	InternalExt   string
	FetchInterval time.Duration
}

// RunDouyin 持续拉取抖音直播间弹幕与礼物，直到 ctx 被取消。
// 所有网络/风控错误均在内部退避消化，绝不向调用方传播阻塞或崩溃。
func RunDouyin(ctx context.Context, opts DouyinOptions, onEvent func(Event)) error {
	roomID := strings.TrimSpace(opts.RoomID)
	if roomID == "" {
		return fmt.Errorf("抖音弹幕采集缺少真实 room_id")
	}
	endpoint := strings.TrimSpace(opts.Endpoint)
	if endpoint == "" {
		endpoint = defaultDouyinIMFetchEndpoint
	}
	ua := strings.TrimSpace(opts.UserAgent)
	if ua == "" {
		ua = defaultDouyinDanmakuUA
	}
	cli := opts.HTTPClient
	if cli == nil {
		cli = &http.Client{Timeout: 15 * time.Second}
	}

	userUniqueID := randomDouyinUID()
	cursor := ""
	internalExt := ""
	lastRTT := int64(0)
	errStreak := 0

	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		params := url.Values{}
		params.Set("aid", "6383")
		params.Set("app_name", "douyin_web")
		params.Set("browser_language", "zh-CN")
		params.Set("browser_name", "Chrome")
		params.Set("browser_online", "true")
		params.Set("browser_platform", "Win32")
		params.Set("browser_version", "116.0.0.0")
		params.Set("compress", "gzip")
		params.Set("cursor", cursor)
		params.Set("device_platform", "web")
		params.Set("did_rule", "3")
		params.Set("endpoint", "live_pc")
		params.Set("fetch_rule", "1")
		params.Set("identity", "audience")
		params.Set("internal_ext", internalExt)
		params.Set("last_rtt", strconv.FormatInt(lastRTT, 10))
		params.Set("live_id", "1")
		params.Set("need_persist_msg_count", "15")
		params.Set("resp_content_type", "protobuf")
		params.Set("room_id", roomID)
		params.Set("support_wrds", "1")
		params.Set("user_unique_id", userUniqueID)
		params.Set("version_code", "180800")
		params.Set("webcast_sdk_version", "1.0.14-beta.0")

		query := params.Encode()
		fullURL := endpoint + "?" + query
		if opts.SignABogus != nil {
			fullURL += "&a_bogus=" + url.QueryEscape(opts.SignABogus(query, ua))
		}

		reqStart := time.Now()
		resp, err := fetchDouyinIMOnce(ctx, cli, fullURL, ua, opts.Cookie)
		lastRTT = time.Since(reqStart).Milliseconds()

		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			errStreak++
			if errStreak == 1 || errStreak%10 == 0 {
				log.Printf("[DANMAKU][Douyin] 房间 %s 拉取弹幕受阻（第 %d 次，静默退避不影响录像）: %v", roomID, errStreak, err)
			}
			backoff := douyinDanmakuBackoff(errStreak)
			if !sleepCtx(ctx, backoff) {
				return ctx.Err()
			}
			continue
		}

		errStreak = 0
		if resp.Cursor != "" {
			cursor = resp.Cursor
		}
		if resp.InternalExt != "" {
			internalExt = resp.InternalExt
		}
		if onEvent != nil {
			for _, ev := range resp.Events {
				onEvent(ev)
			}
		}

		wait := resp.FetchInterval
		if wait < 1500*time.Millisecond {
			wait = 1500 * time.Millisecond
		}
		if wait > 5*time.Second {
			wait = 5 * time.Second
		}
		if !sleepCtx(ctx, wait) {
			return ctx.Err()
		}
	}
}

func fetchDouyinIMOnce(ctx context.Context, cli *http.Client, reqURL, ua, cookie string) (*douyinFetchResp, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Referer", "https://live.douyin.com/")
	req.Header.Set("Origin", "https://live.douyin.com")
	req.Header.Set("Accept", "application/x-protobuf, */*")
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}

	httpResp, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer httpResp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(httpResp.Body, maxDanmakuDecompressBytes))
	if err != nil {
		return nil, err
	}
	if httpResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", httpResp.StatusCode)
	}
	if len(body) == 0 {
		return nil, fmt.Errorf("空响应（可能触发风控或需登录 Cookie）")
	}
	return decodeDouyinResponse(body)
}

// decodeDouyinResponse 解码抖音 /webcast/im/fetch/ 返回的 Protobuf Response（支持自动 Gzip 解压）。
func decodeDouyinResponse(raw []byte) (*douyinFetchResp, error) {
	payload := raw
	if len(payload) >= 2 && payload[0] == 0x1f && payload[1] == 0x8b {
		gr, err := gzip.NewReader(bytes.NewReader(payload))
		if err != nil {
			return nil, fmt.Errorf("gzip 解压失败: %w", err)
		}
		defer gr.Close()
		decompressed, err := io.ReadAll(io.LimitReader(gr, maxDanmakuDecompressBytes))
		if err != nil {
			return nil, fmt.Errorf("gzip 读取失败: %w", err)
		}
		payload = decompressed
	}

	out := &douyinFetchResp{}
	nowSec := time.Now().Unix()

	err := walkProto(payload, func(f wireField) error {
		switch f.Num {
		case 1: // repeated Message messagesList
			if f.Type != 2 {
				return nil
			}
			if ev, ok := decodeDouyinMessage(f.Bytes, nowSec); ok {
				out.Events = append(out.Events, ev)
			}
		case 2: // string cursor
			if f.Type == 2 {
				out.Cursor = string(f.Bytes)
			}
		case 3: // uint64 fetchInterval (ms)
			if f.Type == 0 && f.Varint > 0 {
				out.FetchInterval = time.Duration(f.Varint) * time.Millisecond
			}
		case 5: // string internalExt
			if f.Type == 2 {
				out.InternalExt = string(f.Bytes)
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("Protobuf 解包失败: %w", err)
	}
	return out, nil
}

func decodeDouyinMessage(msgBytes []byte, nowSec int64) (Event, bool) {
	var method string
	var payload []byte
	if err := walkProto(msgBytes, func(f wireField) error {
		if f.Num == 1 && f.Type == 2 {
			method = string(f.Bytes)
		} else if f.Num == 2 && f.Type == 2 {
			payload = f.Bytes
		}
		return nil
	}); err != nil || len(payload) == 0 {
		return Event{}, false
	}

	switch method {
	case "WebcastChatMessage":
		return decodeDouyinChatMessage(payload, nowSec)
	case "WebcastGiftMessage":
		return decodeDouyinGiftMessage(payload, nowSec)
	default:
		return Event{}, false
	}
}

// WebcastChatMessage: field 2 = User (nickName=field 3), field 3 = content (string)
func decodeDouyinChatMessage(payload []byte, nowSec int64) (Event, bool) {
	var user, content string
	_ = walkProto(payload, func(f wireField) error {
		switch f.Num {
		case 2:
			if f.Type == 2 {
				user = decodeDouyinUserNick(f.Bytes)
			}
		case 3:
			if f.Type == 2 {
				content = string(f.Bytes)
			}
		}
		return nil
	})
	content = strings.TrimSpace(content)
	if content == "" {
		return Event{}, false
	}
	return Event{
		UnixSec: nowSec,
		Kind:    "chat",
		User:    user,
		Text:    content,
		Weight:  1.0,
	}, true
}

// WebcastGiftMessage: field 5 = repeatCount, field 6 = comboCount, field 7 = User, field 15 = GiftStruct (name=field 16)
func decodeDouyinGiftMessage(payload []byte, nowSec int64) (Event, bool) {
	var user, giftName string
	var combo, repeat uint64
	_ = walkProto(payload, func(f wireField) error {
		switch f.Num {
		case 5:
			if f.Type == 0 {
				repeat = f.Varint
			}
		case 6:
			if f.Type == 0 {
				combo = f.Varint
			}
		case 7:
			if f.Type == 2 {
				user = decodeDouyinUserNick(f.Bytes)
			}
		case 15:
			if f.Type == 2 {
				giftName = decodeDouyinGiftName(f.Bytes)
			}
		}
		return nil
	})
	count := combo
	if count == 0 {
		count = repeat
	}
	if count == 0 {
		count = 1
	}
	if giftName == "" {
		giftName = "礼物"
	}
	return Event{
		UnixSec: nowSec,
		Kind:    "gift",
		User:    user,
		Text:    fmt.Sprintf("[礼物] 送出 %s ×%d", giftName, count),
		Weight:  1.5,
	}, true
}

func decodeDouyinUserNick(userBytes []byte) string {
	var nick string
	_ = walkProto(userBytes, func(f wireField) error {
		if f.Num == 3 && f.Type == 2 {
			nick = string(f.Bytes)
		}
		return nil
	})
	return strings.TrimSpace(nick)
}

func decodeDouyinGiftName(giftBytes []byte) string {
	var name string
	_ = walkProto(giftBytes, func(f wireField) error {
		// GiftStruct 标准 schema 中 name 位于 field 16
		if f.Num == 16 && f.Type == 2 && utf8.Valid(f.Bytes) {
			name = string(f.Bytes)
		}
		return nil
	})
	return strings.TrimSpace(name)
}

func douyinDanmakuBackoff(streak int) time.Duration {
	d := 5 * time.Second
	for i := 1; i < streak && d < 60*time.Second; i++ {
		d *= 2
	}
	if d > 60*time.Second {
		d = 60 * time.Second
	}
	return d
}

func randomDouyinUID() string {
	// 生成 19 位随机数字字符串作为匿名会话 user_unique_id
	max := new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil)
	n, err := rand.Int(rand.Reader, max)
	if err != nil {
		return fmt.Sprintf("7%018d", time.Now().UnixNano()%1_000_000_000_000_000_000)
	}
	return fmt.Sprintf("7%018d", n.Int64())
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
