package danmaku

import (
	"context"
	"crypto/rand"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

// TwitchOptions Twitch IRC WebSocket 弹幕采集配置（匿名可连，支持海外代理）。
type TwitchOptions struct {
	Channel  string
	ProxyURL string
}

// RunTwitch 连接 Twitch 公开匿名 IRC over WebSocket，持续采集频道聊天直到 ctx 取消。
func RunTwitch(ctx context.Context, opts TwitchOptions, onEvent func(Event)) error {
	ch := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(opts.Channel), "#"))
	if ch == "" {
		return fmt.Errorf("Twitch 弹幕采集缺少频道名")
	}

	errStreak := 0
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err := runTwitchOnce(ctx, ch, opts.ProxyURL, onEvent)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		errStreak++
		if errStreak == 1 || errStreak%5 == 0 {
			log.Printf("[DANMAKU][Twitch] 频道 %s 连接断开（第 %d 次，退避重连不影响录像）: %v", ch, errStreak, err)
		}
		if !sleepCtx(ctx, douyinDanmakuBackoff(errStreak)) {
			return ctx.Err()
		}
	}
}

func runTwitchOnce(ctx context.Context, channel, proxyRaw string, onEvent func(Event)) error {
	dialer := websocket.Dialer{
		HandshakeTimeout: 15 * time.Second,
		Proxy: func(req *http.Request) (*url.URL, error) {
			if strings.TrimSpace(proxyRaw) != "" {
				return url.Parse(strings.TrimSpace(proxyRaw))
			}
			return http.ProxyFromEnvironment(req)
		},
	}

	conn, _, err := dialer.DialContext(ctx, "wss://irc-ws.chat.twitch.tv:443", nil)
	if err != nil {
		return err
	}
	defer conn.Close()

	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-done:
		}
	}()

	nick := randomTwitchAnonNick()
	for _, cmd := range []string{
		"CAP REQ :twitch.tv/tags",
		"PASS SCHMOOPIIE",
		"NICK " + nick,
		"JOIN #" + channel,
	} {
		if err := conn.WriteMessage(websocket.TextMessage, []byte(cmd)); err != nil {
			return err
		}
	}

	for {
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Minute))
		_, raw, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		for _, line := range strings.Split(string(raw), "\r\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			if strings.HasPrefix(line, "PING") {
				pong := strings.Replace(line, "PING", "PONG", 1)
				_ = conn.WriteMessage(websocket.TextMessage, []byte(pong))
				continue
			}
			if ev, ok := parseTwitchIRCPrivmsg(line, time.Now().Unix()); ok && onEvent != nil {
				onEvent(ev)
			}
		}
	}
}

// parseTwitchIRCPrivmsg 解析单行 Twitch IRC PRIVMSG（支持带 @tags 与无 tags 形态）。
func parseTwitchIRCPrivmsg(line string, nowSec int64) (Event, bool) {
	rest := line
	displayName := ""

	if strings.HasPrefix(rest, "@") {
		sp := strings.IndexByte(rest, ' ')
		if sp < 0 {
			return Event{}, false
		}
		tags := rest[1:sp]
		rest = rest[sp+1:]
		for _, kv := range strings.Split(tags, ";") {
			if strings.HasPrefix(kv, "display-name=") {
				displayName = strings.TrimPrefix(kv, "display-name=")
				break
			}
		}
	}

	if !strings.HasPrefix(rest, ":") {
		return Event{}, false
	}
	idx := strings.Index(rest, " PRIVMSG ")
	if idx < 0 {
		return Event{}, false
	}
	prefix := rest[1:idx]
	if displayName == "" {
		if bang := strings.IndexByte(prefix, '!'); bang > 0 {
			displayName = prefix[:bang]
		} else {
			displayName = prefix
		}
	}

	after := rest[idx+len(" PRIVMSG "):]
	colon := strings.Index(after, " :")
	if colon < 0 {
		return Event{}, false
	}
	text := strings.TrimSpace(after[colon+2:])
	if text == "" {
		return Event{}, false
	}
	return Event{
		UnixSec: nowSec,
		Kind:    "chat",
		User:    strings.TrimSpace(displayName),
		Text:    text,
		Weight:  1.0,
	}, true
}

func randomTwitchAnonNick() string {
	n, err := rand.Int(rand.Reader, big.NewInt(90000))
	if err != nil {
		return "justinfan12345"
	}
	return fmt.Sprintf("justinfan%d", 10000+n.Int64())
}
