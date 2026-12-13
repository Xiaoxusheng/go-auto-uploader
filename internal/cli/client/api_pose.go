package client

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
)

// ErrNoClip 服务端找不到指定的训练切片。
var ErrNoClip = errors.New("未找到该训练切片")

// PoseSummary 训练进度总览与最近一次重定标结果。
func (c *Client) PoseSummary(ctx context.Context) (*PoseSummary, error) {
	var s PoseSummary
	if err := c.Get(ctx, "/api/v1/pose_training/summary", nil, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// PoseLive 实时入池过程：当前处理片、最近完成、队列余量与日志尾。
func (c *Client) PoseLive(ctx context.Context) (*PoseLive, error) {
	var live PoseLive
	if err := c.Get(ctx, "/api/v1/pose_training/live", nil, &live); err != nil {
		return nil, err
	}
	return &live, nil
}

// PoseClipPage 片池分页响应（新入池在前）。
type PoseClipPage struct {
	Total  int        `json:"total"`
	Offset int        `json:"offset"`
	Items  []PoseClip `json:"items"`
}

// maxPoseClipLimit 服务端对片池分页的上限（api/http/pose_training.go）。
const maxPoseClipLimit = 100

// PoseClips 分页检索片池。q 为切片名子串，空表示不过滤。
func (c *Client) PoseClips(ctx context.Context, offset, limit int, q string) (*PoseClipPage, error) {
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 || limit > maxPoseClipLimit {
		limit = 20
	}
	query := url.Values{}
	query.Set("offset", strconv.Itoa(offset))
	query.Set("limit", strconv.Itoa(limit))
	if q != "" {
		query.Set("q", q)
	}
	var page PoseClipPage
	if err := c.Get(ctx, "/api/v1/pose_training/clips", query, &page); err != nil {
		return nil, err
	}
	return &page, nil
}

// PoseClip 单片的预标段与每 8 秒窗姿态特征。
func (c *Client) PoseClip(ctx context.Context, clip string) (*PoseClipDetail, error) {
	var d PoseClipDetail
	if err := c.Get(ctx, "/api/v1/pose_training/clip", url.Values{"clip": {clip}}, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

// PoseApplyBest 一键把重定标最优三阈值写进生产门配置。
// 姿态门未启用时服务端回 409。
func (c *Client) PoseApplyBest(ctx context.Context) (*PoseApplyResult, error) {
	var out PoseApplyResult
	if err := c.Post(ctx, "/api/v1/pose_training/apply_best", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PoseAutoApply 开关「自动应用重定标最优」，返回最新状态。
func (c *Client) PoseAutoApply(ctx context.Context, enable bool) (*PoseApplyState, error) {
	var out struct {
		ApplyState PoseApplyState `json:"apply_state"`
	}
	if err := c.Post(ctx, "/api/v1/pose_training/auto_apply", map[string]bool{"enable": enable}, &out); err != nil {
		return nil, err
	}
	return &out.ApplyState, nil
}

// PoseThumb 取训练片的某一帧（JPEG）。idx 为 0 基帧序号，nil 表示取中间帧。
func (c *Client) PoseThumb(ctx context.Context, clip string, idx *int) ([]byte, error) {
	query := url.Values{"clip": {clip}}
	if idx != nil {
		query.Set("idx", strconv.Itoa(*idx))
	}
	return c.GetRaw(ctx, "/api/v1/pose_training/thumb", query)
}

// FormatThumbError 把缩略图接口的错误换成更好懂的提示。
func FormatThumbError(err error) error {
	var ae *APIError
	if errors.As(err, &ae) && (ae.Status == 404 || ae.Message == "无缩略图" || ae.Message == "无帧") {
		return fmt.Errorf("%w: %s", ErrNoClip, ae.Message)
	}
	return err
}
