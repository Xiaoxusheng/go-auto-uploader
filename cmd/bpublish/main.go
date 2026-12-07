// Command bpublish 用项目自带的 internal/bilibili 客户端上传单个视频并投稿。
//
// 用法：
//
//	bpublish -video <mp4> -cover <jpg> -title "..." -desc "..." -tag "a,b,c" \
//	         -tid 193 -copyright 1
//
// 凭据默认从同目录 config.json 的 bilibili 段读取（sessdata / bili_jct / dedeuserid），
// 也可用 -sessdata / -bili-jct / -dede-uid 覆盖。提交前先用 Nav 校验登录态，
// 并在上传前校验标签与转载来源（见 validateArchiveParams）。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"upload/internal/bilibili"
)

type credFile struct {
	Bilibili struct {
		Sessdata   string `json:"sessdata"`
		BiliJct    string `json:"bili_jct"`
		DedeUserID string `json:"dedeuserid"`
	} `json:"bilibili"`
}

func main() {
	var (
		video   = flag.String("video", "", "待上传视频路径")
		cover   = flag.String("cover", "", "封面图片路径（可空）")
		title   = flag.String("title", "", "稿件标题")
		desc    = flag.String("desc", "", "稿件简介")
		tag     = flag.String("tag", "", "标签，逗号分隔")
		tid     = flag.Int("tid", 193, "分区 ID")
		cp      = flag.Int("copyright", 1, "1=自制 2=转载")
		source  = flag.String("source", "", "转载来源（copyright=2 时必填）")
		dynamic = flag.String("dynamic", "", "同步动态")
		noRep   = flag.Bool("no-reprint", true, "声明禁止转载")
		cfgPath = flag.String("config", "config.json", "凭据来源 config.json")
		sess    = flag.String("sessdata", "", "覆盖 SESSDATA")
		jct     = flag.String("bili-jct", "", "覆盖 bili_jct")
		uid     = flag.String("dede-uid", "", "覆盖 DedeUserID")
		dryRun  = flag.Bool("dry-run", false, "只校验登录态与参数，不上传")
	)
	flag.Parse()

	if *video == "" || *title == "" {
		fmt.Fprintln(os.Stderr, "必须提供 -video 与 -title")
		os.Exit(2)
	}
	if _, err := os.Stat(*video); err != nil {
		fmt.Fprintf(os.Stderr, "视频不可读: %v\n", err)
		os.Exit(2)
	}

	s, j, u := *sess, *jct, *uid
	if s == "" || j == "" || u == "" {
		raw, err := os.ReadFile(*cfgPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "读取 %s 失败: %v\n", *cfgPath, err)
			os.Exit(2)
		}
		var cf credFile
		if err := json.Unmarshal(raw, &cf); err != nil {
			fmt.Fprintf(os.Stderr, "解析 config.json 失败: %v\n", err)
			os.Exit(2)
		}
		if s == "" {
			s = cf.Bilibili.Sessdata
		}
		if j == "" {
			j = cf.Bilibili.BiliJct
		}
		if u == "" {
			u = cf.Bilibili.DedeUserID
		}
	}
	if s == "" || j == "" || u == "" {
		fmt.Fprintln(os.Stderr, "缺少 B 站凭据（sessdata / bili_jct / dedeuserid）")
		os.Exit(2)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	c := bilibili.NewClient(s, j, u)

	info, err := c.Nav(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "登录态校验失败: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("登录态 OK：%s (mid=%d)\n", info.Uname, info.Mid)

	// 参数在上传前校验：B 站的硬性要求（至少一个标签；转载必须填来源）不满足时，
	// 要等整个视频传完才会被拒，白耗一次上传。
	if err := validateArchiveParams(*tag, *cp, *source); err != nil {
		fmt.Fprintln(os.Stderr, "参数不合法:", err)
		os.Exit(2)
	}
	if *cover != "" {
		if _, err := os.Stat(*cover); err != nil {
			fmt.Fprintf(os.Stderr, "封面不可读: %v\n", err)
			os.Exit(2)
		}
	}

	// dry-run 止步于此：封面与视频都不上传
	if *dryRun {
		fmt.Println("dry-run：登录态与参数校验通过，跳过封面、视频上传与投稿")
		return
	}

	coverURL := ""
	if *cover != "" {
		if coverURL, err = c.UploadCover(ctx, *cover); err != nil {
			fmt.Fprintf(os.Stderr, "封面上传失败: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("封面已上传:", coverURL)
	}

	start := time.Now()
	up, err := c.UploadVideo(ctx, *video, func(done, total int64) {
		if total > 0 && done%(8<<20) < (1<<20) {
			fmt.Printf("  上传 %d%% (%d/%d)\n", done*100/total, done, total)
		}
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "视频上传失败: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("视频已上传：file=%s biz_id=%d 用时=%s\n", up.Filename, up.BizID, time.Since(start).Truncate(time.Second))

	aid, bvid, err := c.SubmitArchive(ctx, bilibili.ArchiveParams{
		Title:         *title,
		Desc:          *desc,
		Tag:           *tag,
		Cover:         coverURL,
		Tid:           *tid,
		Copyright:     *cp,
		Source:        *source,
		Dynamic:       *dynamic,
		NoReprint:     *noRep,
		BizID:         up.BizID,
		VideoFilename: up.Filename,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "投稿失败: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("投稿成功：aid=%d bvid=%s\nhttps://www.bilibili.com/video/%s\n", aid, bvid, bvid)
	_ = filepath.Base
}

// validateArchiveParams 在动手上传前校验 B 站的硬性要求：
// 至少一个非空标签；版权只能是自制（1）或转载（2），转载必须填来源。
// 这些条件 B 站在最后一步 submit 才报错，不提前拦下就要白传一遍视频。
func validateArchiveParams(tag string, copyright int, source string) error {
	hasTag := false
	for _, s := range strings.FieldsFunc(tag, func(r rune) bool { return r == ',' || r == '，' }) {
		if strings.TrimSpace(s) != "" {
			hasTag = true
			break
		}
	}
	if !hasTag {
		return errors.New("-tag 必填（至少一个标签，逗号分隔）")
	}
	switch copyright {
	case 1:
	case 2:
		if strings.TrimSpace(source) == "" {
			return errors.New("-copyright 2（转载）必须提供 -source 转载来源")
		}
	default:
		return fmt.Errorf("-copyright 只能是 1（自制）或 2（转载），当前为 %d", copyright)
	}
	return nil
}
