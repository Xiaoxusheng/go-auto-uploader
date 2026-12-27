// Package uploader — Pipeline 负责单文件：可选转换 → 路径清洗 → 秒传 → PUT → 落账。
package uploader

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"time"

	"upload/internal/convert"
	"upload/internal/hashstore"
	"upload/internal/naming"
	"upload/internal/storage"
)

// Pipeline 上传编排依赖（由 app 注入）。
type Pipeline struct {
	SafeBaseDir string
	// SafeBaseDirFunc 动态返回远端安全前缀（热更新 remoteBasePath 时无需重启）；
	// 为 nil 或返回空串时回落 SafeBaseDir。
	SafeBaseDirFunc func() string
	ConvertMP4      func() bool
	FFmpegPath      func() string
	HashDB          *hashstore.Store
	// 每次任务固定服务、账号和路径，命中本地凭据还需确认远端内容。
	Server        string
	Account       string
	VerifyRemote  func(ctx context.Context, remotePath, digest string, size int64) bool
	CanUpload     func() bool
	History       *storage.HistoryStore
	Success       *storage.SuccessStore
	DirStatus     *storage.DirStatusStore
	MarkDirty     func()
	OnUpload      func(ctx context.Context, local, remotePath string, size int64) bool
	RecordSuccess func(remotePath, name string, size int64)
	Broadcast     func(typ string, payload any)

	// BeforeRemove 在删除源文件前询问调用方是否放行。
	//
	// 返回 false 表示调用方已认领该文件，后续清理由它负责 —— 高光切片需要读到
	// 原始录像才能产出，而「上传成功即删源」会让它永远读不到（上传流程在切片封口
	// 后一两分钟内就完成转换+上传+删除，高光的 3 分钟稳定期还没到）。
	// 为 nil 时一律允许删除，行为与历史一致。
	BeforeRemove func(path string) bool
}

// mayRemove 询问 BeforeRemove 是否允许删除该文件；未注入钩子时放行。
func (p *Pipeline) mayRemove(path string) bool {
	if p.BeforeRemove == nil {
		return true
	}
	return p.BeforeRemove(path)
}

// removeIfAllowed 删除一个本地文件，删除前先问钩子。
//
// 转换出来的 MP4 和被它替代的原 TS 都必须走这里：返回 false 表示文件已被
// 调用方（高光模块）认领或正在被它读取，删掉就换来一次「No such file」白跑，
// 后续清理由它负责。空路径直接跳过（未发生转换时没有原 TS 要收拾）。
func (p *Pipeline) removeIfAllowed(path string) {
	if path == "" || !p.mayRemove(path) {
		return
	}
	_ = os.Remove(path)
}

// IsTS / IsArtifact re-export convert helpers.
var (
	IsTS       = convert.IsTS
	IsArtifact = convert.IsArtifact
)

// effectiveSafeBaseDir 返回当前生效的远端安全上传前缀。
func (p *Pipeline) effectiveSafeBaseDir() string {
	if p.SafeBaseDirFunc != nil {
		if v := p.SafeBaseDirFunc(); v != "" {
			return v
		}
	}
	return p.SafeBaseDir
}

// PreparePath 将本地绝对路径映射为远端路径。
func (p *Pipeline) PreparePath(local, root string) (name, remotePath string, ok bool) {
	rel, err := filepath.Rel(root, local)
	if err != nil {
		return "", "", false
	}
	name = naming.CleanFileName(filepath.Base(rel))
	remotePath = naming.BuildRemotePath(p.effectiveSafeBaseDir(), filepath.Dir(rel), filepath.Base(rel))
	return name, remotePath, true
}

func (p *Pipeline) allowed(ctx context.Context) bool {
	return ctx.Err() == nil && (p.CanUpload == nil || p.CanUpload())
}

// Confirmed 旧版裸哈希、其他账号、其他上传目录和失效的远端副本均不放行删源。
func (p *Pipeline) Confirmed(ctx context.Context, remotePath, digest string, size int64) bool {
	return p.allowed(ctx) && p.HashDB != nil && p.VerifyRemote != nil &&
		p.HashDB.Exists(hashstore.UploadKey(p.Server, p.Account, remotePath, digest)) &&
		p.VerifyRemote(ctx, remotePath, digest, size) && p.allowed(ctx)
}

// 录制进程可能在上传期间恢复写入或替换文件，避免误删新的内容。
func unchanged(path string, snapshot os.FileInfo) bool {
	info, err := os.Stat(path)
	return err == nil && os.SameFile(info, snapshot) && info.Size() == snapshot.Size() && info.ModTime().Equal(snapshot.ModTime())
}

// HandleFile 完整处理一个本地文件。
func (p *Pipeline) HandleFile(ctx context.Context, path string, roots []string) {
	if !p.allowed(ctx) || convert.IsArtifact(path) {
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		log.Printf("[FILE][ERR] 无法获取文件状态 %s: %v", path, err)
		return
	}
	if info.Size() == 0 {
		log.Printf("[FILE][SKIP] 拦截到 0 字节死文件: %s", path)
		_ = os.Remove(path)
		return
	}

	var originalTS string
	originalInfo := info
	if p.ConvertMP4 != nil && p.ConvertMP4() && convert.IsTS(path) {
		ff := ""
		if p.FFmpegPath != nil {
			ff = p.FFmpegPath()
		}
		log.Printf("[CONVERT] 🎬 开始 TS→MP4 封装: %s (%.2f MB)", filepath.Base(path), float64(info.Size())/1024/1024)
		if mp4Path, cerr := convert.TSToMP4Context(ctx, path, ff); cerr == nil {
			originalTS = path
			path = mp4Path
			if ni, nerr := os.Stat(path); nerr == nil {
				info = ni
			} else {
				log.Printf("[CONVERT] 转换后无法读取 MP4，保留原 TS: %v", nerr)
				return
			}
		} else if errors.Is(cerr, convert.ErrMP4Exists) || !p.allowed(ctx) {
			log.Printf("[CONVERT] 本轮停止转封装，保留原 TS: %v", cerr)
			return
		} else {
			log.Printf("[CONVERT] ⚠️ 转换失败，将直接上传原 TS: %v", cerr)
		}
	}

	root := naming.DetectRoot(path, roots)
	if root == "" {
		log.Println("[SKIP][NO_ROOT_MATCH] 找不到匹配的根目录:", path)
		return
	}
	name, remotePath, ok := p.PreparePath(path, root)
	if !ok {
		return
	}

	hash := hashstore.FileHashContext(ctx, path)
	if hash == "" || !p.allowed(ctx) || !unchanged(path, info) {
		return
	}
	removeSources := func() {
		if !p.allowed(ctx) || !unchanged(path, info) {
			return
		}
		if originalTS != "" && unchanged(originalTS, originalInfo) {
			p.removeIfAllowed(originalTS)
		}
		if p.allowed(ctx) {
			p.removeIfAllowed(path)
		}
	}
	if p.Confirmed(ctx, remotePath, hash, info.Size()) {
		log.Println("[SKIP][HASH] 秒传触发:", path)
		if p.History != nil {
			p.History.Add(storage.HistoryRecord{
				UploadTime: time.Now().Format("2006-01-02 15:04:05"),
				Name:       name,
				Size:       info.Size(),
				LocalPath:  path,
				Remote:     remotePath,
				Status:     "success(秒传)",
			})
		}
		p.bumpDirInstant(root)
		if p.Broadcast != nil {
			p.Broadcast("taskDone", map[string]any{"status": "success", "size": info.Size()})
		}
		// MP4 与原 TS 都要先问高光：留一份就够，但谁在读就不能抽走。
		removeSources()
		return
	}

	if p.OnUpload == nil || !p.allowed(ctx) || !p.OnUpload(ctx, path, remotePath, info.Size()) || !p.allowed(ctx) || !unchanged(path, info) {
		return
	}

	if p.HashDB != nil {
		p.HashDB.Save(hashstore.UploadKey(p.Server, p.Account, remotePath, hash))
	}
	// 同秒传分支：MP4 与原 TS 都先问过高光再删。
	removeSources()
	if p.RecordSuccess != nil {
		p.RecordSuccess(remotePath, name, info.Size())
	}
	p.bumpDirUploaded(root, info.Size())
}

// bumpDirUploaded 真实上传完成：回收 Pending 名额，并累计该目录的
// UploadedFiles/UploadedSize —— 这一份流量是新产生的，理应计入。
func (p *Pipeline) bumpDirUploaded(root string, size int64) {
	p.completeInRoot(root, true, size)
}

// bumpDirInstant 秒传完成：远端已有同哈希内容，本次没有产生新流量，
// 且这份体积在当年真实上传时已经计过账 —— 只回收 Pending 名额，
// 不再重复累计。否则源文件一旦滞留（删源失败、高光认领），每轮扫描
// 都会把同一份体积原价再灌一遍（线上曾由此滚出 11.5TB 虚高累计）。
func (p *Pipeline) bumpDirInstant(root string) {
	p.completeInRoot(root, false, 0)
}

func (p *Pipeline) completeInRoot(root string, countUpload bool, size int64) {
	if p.DirStatus == nil {
		return
	}
	if ds, exists := p.DirStatus.Get(root); exists {
		ds.Mu.Lock()
		if ds.PendingFiles > 0 {
			ds.PendingFiles--
		}
		if countUpload {
			ds.UploadedFiles++
			ds.UploadedSize += size
		}
		ds.TotalFiles = ds.PendingFiles + ds.UploadedFiles
		ds.Mu.Unlock()
	}
	if p.MarkDirty != nil {
		p.MarkDirty()
	}
}

// DetectRoot re-export
func DetectRoot(path string, roots []string) string { return naming.DetectRoot(path, roots) }
