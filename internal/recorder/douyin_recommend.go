package recorder

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

var (
	recorderURLRe            = regexp.MustCompile(`(?i)https?://[^\s,]+`)
	recommendURLRe           = regexp.MustCompile(`(?i)https?://[^\s,<>\[\]()]+`)
	errInvalidRecommendation = errors.New("无法识别抖音房间号，请复制完整的直播间地址")
	errMultipleRooms         = errors.New("链接包含多个直播间，请每行只粘贴一个直播间地址")
)

// 抖音推荐页的房间号只存在于查询参数中。名单读取与添加共用此解析，不需要网络。
func douyinRecommendationID(raw string) (string, error) {
	if !strings.Contains(raw, "live_web_rid") {
		return "", nil
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", errInvalidRecommendation
	}
	values, err := url.ParseQuery(u.RawQuery)
	ids, ok := values["live_web_rid"]
	if !ok && err == nil {
		return "", nil
	}
	if err != nil || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errInvalidRecommendation
	}
	switch strings.ToLower(u.Hostname()) {
	case "www.douyin.com", "douyin.com", "live.douyin.com", "m.douyin.com":
	default:
		return "", errInvalidRecommendation
	}
	if len(ids) != 1 || !isAllDigits(ids[0]) || len(ids[0]) > 20 || strings.Trim(ids[0], "0") == "" {
		return "", errInvalidRecommendation
	}
	// 避免地址路径和查询参数分别指向不同的直播间。
	pathID := strings.Trim(u.Path, "/")
	if strings.HasPrefix(pathID, "root/live/") || strings.HasPrefix(pathID, "live/") {
		pathID = pathID[strings.LastIndexByte(pathID, '/')+1:]
	}
	if isAllDigits(pathID) && pathID != ids[0] {
		return "", errMultipleRooms
	}
	return ids[0], nil
}

// 短链和其他平台沿用原有提取方式。推荐链接要在移除查询参数前转为标准地址。
func recorderAddURL(line string) (string, error) {
	// 地址栏有时省略协议。补齐后空路径仍按无效房间处理，不能把域名当房间号。
	bare := strings.TrimPrefix(line, "#")
	switch host, _, _ := strings.Cut(strings.ToLower(bare), "/"); host {
	case "douyin.com", "www.douyin.com", "live.douyin.com", "m.douyin.com":
		line = "https://" + bare
	}
	if strings.Contains(line, "live_web_rid") {
		links := recommendURLRe.FindAllString(line, -1)
		if len(links) == 0 {
			links = []string{strings.TrimPrefix(line, "#")}
		}
		var room string
		for _, link := range links {
			id, err := douyinRecommendationID(link)
			if err != nil {
				return "", err
			}
			if len(links) > 1 && (id == "" || (room != "" && id != room)) {
				return "", errMultipleRooms
			}
			room = id
		}
		if room != "" {
			return "https://live.douyin.com/" + room, nil
		}
	}
	if found := recorderURLRe.FindString(line); found != "" {
		return found, nil
	}
	return line, nil
}
