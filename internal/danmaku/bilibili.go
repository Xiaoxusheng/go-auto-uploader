package danmaku

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

// BilibiliOptions B 站弹幕 WebSocket 采集配置。
type BilibiliOptions struct {
	RoomID     int64
	Cookie     string
	HTTPClient *http.Client
}

const (
	biliOpHeartbeat     uint32 = 2
	biliOpNormalMessage uint32 = 5
	biliOpAuth          uint32 = 7
)

// RunBilibili 连接 B 站弹幕 WS（protover=2 zlib 压缩），断线自动退避重连直至 ctx 取消。
func RunBilibili(ctx context.Context, opts BilibiliOptions, onEvent func(Event)) error {
	if opts.RoomID <= 0 {
		return fmt.Errorf("B站弹幕采集缺少有效 room_id")
	}
	cli := opts.HTTPClient
	if cli == nil {
		cli = &http.Client{Timeout: 15 * time.Second}
	}

	errStreak := 0
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err := runBilibiliOnce(ctx, cli, opts, onEvent)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		errStreak++
		if errStreak == 1 || errStreak%5 == 0 {
			log.Printf("[DANMAKU][Bilibili] 房间 %d 连接断开（第 %d 次，退避重连不影响录像）: %v", opts.RoomID, errStreak, err)
		}
		if !sleepCtx(ctx, douyinDanmakuBackoff(errStreak)) {
			return ctx.Err()
		}
	}
}

func runBilibiliOnce(ctx context.Context, cli *http.Client, opts BilibiliOptions, onEvent func(Event)) error {
	wsURL, token, err := fetchBilibiliDanmuServer(ctx, cli, opts.RoomID, opts.Cookie)
	if err != nil {
		return err
	}

	headers := http.Header{}
	headers.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36")
	headers.Set("Origin", "https://live.bilibili.com")
	if opts.Cookie != "" {
		headers.Set("Cookie", opts.Cookie)
	}

	dialer := websocket.Dialer{HandshakeTimeout: 15 * time.Second}
	conn, _, err := dialer.DialContext(ctx, wsURL, headers)
	if err != nil {
		return err
	}
	defer conn.Close()

	// ctx 取消时主动关连接打断 ReadMessage 阻塞
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-done:
		}
	}()

	authBody, _ := json.Marshal(map[string]any{
		"uid":      0,
		"roomid":   opts.RoomID,
		"protover": 2,
		"platform": "web",
		"type":     2,
		"key":      token,
	})
	if err := conn.WriteMessage(websocket.BinaryMessage, encodeBilibiliPacket(biliOpAuth, authBody)); err != nil {
		return err
	}

	// 心跳协程：每 30 秒发送一次 op=2 心跳包
	hbCtx, hbCancel := context.WithCancel(ctx)
	defer hbCancel()
	hbErrCh := make(chan error, 1)
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-hbCtx.Done():
				return
			case <-ticker.C:
				_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if werr := conn.WriteMessage(websocket.BinaryMessage, encodeBilibiliPacket(biliOpHeartbeat, []byte("[object Object]"))); werr != nil {
					hbErrCh <- werr
					return
				}
			}
		}
	}()

	for {
		select {
		case herr := <-hbErrCh:
			return herr
		default:
		}
		_ = conn.SetReadDeadline(time.Now().Add(70 * time.Second))
		_, raw, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		events := decodeBilibiliPackets(raw)
		if onEvent != nil {
			for _, ev := range events {
				onEvent(ev)
			}
		}
	}
}

func fetchBilibiliDanmuServer(ctx context.Context, cli *http.Client, roomID int64, cookie string) (string, string, error) {
	apiURL := fmt.Sprintf("https://api.live.bilibili.com/xlive/web-room/v1/index/getDanmuInfo?id=%d&type=0", roomID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36")
	req.Header.Set("Referer", "https://live.bilibili.com/")
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	resp, err := cli.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return "", "", err
	}
	var out struct {
		Code int `json:"code"`
		Data struct {
			Token    string `json:"token"`
			HostList []struct {
				Host    string `json:"host"`
				WssPort int    `json:"wss_port"`
			} `json:"host_list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", "", err
	}
	if out.Code != 0 {
		return "", "", fmt.Errorf("getDanmuInfo code=%d", out.Code)
	}
	wsURL := "wss://broadcastlv.chat.bilibili.com:443/sub"
	if len(out.Data.HostList) > 0 && out.Data.HostList[0].Host != "" {
		h := out.Data.HostList[0]
		port := h.WssPort
		if port <= 0 {
			port = 443
		}
		wsURL = fmt.Sprintf("wss://%s:%d/sub", h.Host, port)
	}
	return wsURL, out.Data.Token, nil
}

func encodeBilibiliPacket(op uint32, body []byte) []byte {
	totalLen := uint32(16 + len(body))
	buf := make([]byte, totalLen)
	binary.BigEndian.PutUint32(buf[0:4], totalLen)
	binary.BigEndian.PutUint16(buf[4:6], 16)
	binary.BigEndian.PutUint16(buf[6:8], 1)
	binary.BigEndian.PutUint32(buf[8:12], op)
	binary.BigEndian.PutUint32(buf[12:16], 1)
	copy(buf[16:], body)
	return buf
}

// decodeBilibiliPackets 解析一帧 B 站弹幕 WS 二进制数据（支持明文 JSON 与 protover=2 zlib 嵌套多子包）。
func decodeBilibiliPackets(raw []byte) []Event {
	var out []Event
	nowSec := time.Now().Unix()

	var parse func(data []byte, depth int)
	parse = func(data []byte, depth int) {
		if depth > 4 {
			return
		}
		off := 0
		for off+16 <= len(data) {
			pktLen := int(binary.BigEndian.Uint32(data[off : off+4]))
			hdrLen := int(binary.BigEndian.Uint16(data[off+4 : off+6]))
			ver := binary.BigEndian.Uint16(data[off+6 : off+8])
			op := binary.BigEndian.Uint32(data[off+8 : off+12])
			if pktLen < 16 || hdrLen < 16 || hdrLen > pktLen || off+pktLen > len(data) {
				break
			}
			body := data[off+hdrLen : off+pktLen]
			off += pktLen
			if op != biliOpNormalMessage {
				continue
			}
			switch ver {
			case 0:
				if ev, ok := parseBilibiliJSONEvent(body, nowSec); ok {
					out = append(out, ev)
				}
			case 2:
				zr, err := zlib.NewReader(bytes.NewReader(body))
				if err != nil {
					continue
				}
				unpacked, err := io.ReadAll(io.LimitReader(zr, maxDanmakuDecompressBytes))
				_ = zr.Close()
				if err == nil && len(unpacked) > 0 {
					parse(unpacked, depth+1)
				}
			}
		}
	}

	parse(raw, 0)
	return out
}

func parseBilibiliJSONEvent(body []byte, nowSec int64) (Event, bool) {
	var msg struct {
		Cmd  string            `json:"cmd"`
		Info []json.RawMessage `json:"info"`
		Data struct {
			UName    string `json:"uname"`
			GiftName string `json:"giftName"`
			Num      int    `json:"num"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &msg); err != nil {
		return Event{}, false
	}

	switch {
	case strings.HasPrefix(msg.Cmd, "DANMU_MSG"):
		if len(msg.Info) < 3 {
			return Event{}, false
		}
		var text string
		if json.Unmarshal(msg.Info[1], &text) != nil {
			return Event{}, false
		}
		text = strings.TrimSpace(text)
		if text == "" {
			return Event{}, false
		}
		var user string
		var userArr []json.RawMessage
		if json.Unmarshal(msg.Info[2], &userArr) == nil && len(userArr) >= 2 {
			_ = json.Unmarshal(userArr[1], &user)
		}
		return Event{
			UnixSec: nowSec,
			Kind:    "chat",
			User:    strings.TrimSpace(user),
			Text:    text,
			Weight:  1.0,
		}, true
	case msg.Cmd == "SEND_GIFT":
		if msg.Data.GiftName == "" {
			return Event{}, false
		}
		num := msg.Data.Num
		if num <= 0 {
			num = 1
		}
		return Event{
			UnixSec: nowSec,
			Kind:    "gift",
			User:    strings.TrimSpace(msg.Data.UName),
			Text:    fmt.Sprintf("[礼物] 送出 %s ×%d", msg.Data.GiftName, num),
			Weight:  1.5,
		}, true
	default:
		return Event{}, false
	}
}
