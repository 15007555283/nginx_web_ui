package deploy

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"nginx_web_ui/internal/config"
	"nginx_web_ui/internal/site"
	"os"
	"path"
	"path/filepath"
	"strings"
)

type Deployer struct{ Config config.Config }
type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if e := r.ctx.Err(); e != nil {
		return 0, e
	}
	return r.r.Read(p)
}
func safeName(name string) bool {
	if name == "" || strings.ContainsAny(name, "\\:\x00") || strings.HasPrefix(name, "/") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return false
		}
	}
	clean := path.Clean(name)
	return clean != "." && clean != ".." && !strings.HasPrefix(clean, "../")
}
func Extract(ctx context.Context, archive, dest string, maxFiles int, maxBytes int64) error {
	z, e := zip.OpenReader(archive)
	if e != nil {
		return fmt.Errorf("ZIP 无效: %w", e)
	}
	defer z.Close()
	if len(z.File) == 0 {
		return errors.New("ZIP 为空")
	}
	if len(z.File) > maxFiles {
		return errors.New("ZIP 文件数量超过限制")
	}
	var total int64
	seen := map[string]bool{}
	for _, f := range z.File {
		if e = ctx.Err(); e != nil {
			return e
		}
		if !safeName(f.Name) {
			return errors.New("ZIP 路径不安全")
		}
		mode := f.Mode()
		if !mode.IsRegular() && !mode.IsDir() {
			return errors.New("ZIP 包含符号链接或特殊文件")
		}
		clean := path.Clean(f.Name)
		if seen[clean] {
			return errors.New("ZIP 包含重复路径")
		}
		seen[clean] = true
		target := filepath.Join(dest, filepath.FromSlash(clean))
		if mode.IsDir() {
			if e = os.MkdirAll(target, 0755); e != nil {
				return e
			}
			continue
		}
		if f.UncompressedSize64 > uint64(maxBytes-total) {
			return errors.New("解压大小超过限制")
		}
		if e = os.MkdirAll(filepath.Dir(target), 0755); e != nil {
			return e
		}
		src, e := f.Open()
		if e != nil {
			return e
		}
		dst, e := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if e != nil {
			src.Close()
			return e
		}
		n, copyErr := io.Copy(dst, io.LimitReader(contextReader{ctx, src}, maxBytes-total+1))
		srcErr := src.Close()
		syncErr := dst.Sync()
		closeErr := dst.Close()
		if e = errors.Join(copyErr, srcErr, syncErr, closeErr); e != nil {
			return e
		}
		total += n
		if total > maxBytes {
			return errors.New("解压大小超过限制")
		}
	}
	return nil
}
func directoryState(target string) (bool, error) {
	info, e := os.Lstat(target)
	if errors.Is(e, os.ErrNotExist) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return false, errors.New("目标不是安全的普通目录")
	}
	return true, nil
}

// StageDelete 保留旧目录直到业务提交，避免配置或 JSON 失败时丢失网站文件。
func StageDelete(root, domain string) (func(bool) error, error) {
	if !site.ValidDomain(domain) {
		return nil, errors.New("无效站点目录")
	}
	target := filepath.Join(root, domain)
	exists, e := directoryState(target)
	if e != nil {
		return nil, e
	}
	if !exists {
		return func(bool) error { return nil }, nil
	}
	backup, e := os.MkdirTemp(root, ".removed-*")
	if e != nil {
		return nil, e
	}
	if e = os.Remove(backup); e != nil {
		return nil, e
	}
	if e = os.Rename(target, backup); e != nil {
		return nil, e
	}
	return func(commit bool) error {
		if commit {
			return os.RemoveAll(backup)
		}
		return os.Rename(backup, target)
	}, nil
}
func (d Deployer) Upload(ctx context.Context, domain string, src io.Reader) error {
	if !site.ValidDomain(domain) {
		return errors.New("无效站点目录")
	}
	limit := d.Config.Upload.MaxSizeMB << 20
	archive, e := os.CreateTemp(d.Config.Storage.UploadDir, "upload-*.zip")
	if e != nil {
		return e
	}
	defer cleanup(archive.Name())
	n, copyErr := io.Copy(archive, io.LimitReader(contextReader{ctx, src}, limit+1))
	closeErr := archive.Close()
	if e = errors.Join(copyErr, closeErr); e != nil {
		return e
	}
	if n > limit {
		return errors.New("ZIP 上传大小超过限制")
	}
	temp, e := os.MkdirTemp(d.Config.Storage.TmpDir, "extract-*")
	if e != nil {
		return e
	}
	defer cleanup(temp)
	if e = Extract(ctx, archive.Name(), temp, d.Config.Upload.MaxFiles, d.Config.Upload.MaxExpandedMB<<20); e != nil {
		return e
	}
	// 在正式目录所在文件系统准备替换目录，兼容 tmp_dir 和 wwwroot 分属不同磁盘。
	stage, e := os.MkdirTemp(d.Config.Storage.WWWRoot, ".deploy-*")
	if e != nil {
		return e
	}
	defer cleanup(stage)
	if e = os.CopyFS(stage, os.DirFS(temp)); e != nil {
		return e
	}
	if e = os.Chmod(stage, 0755); e != nil {
		return e
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	finish, e := StageDelete(d.Config.Storage.WWWRoot, domain)
	if e != nil {
		return e
	}
	target := filepath.Join(d.Config.Storage.WWWRoot, domain)
	if e = os.Rename(stage, target); e != nil {
		return errors.Join(e, finish(false))
	}
	if e = finish(true); e != nil {
		return fmt.Errorf("新文件已生效，但旧目录清理失败: %w", e)
	}
	return nil
}

// 仅清理由本次操作创建的随机临时路径，清理失败必须可追踪。
func cleanup(path string) {
	if e := os.RemoveAll(path); e != nil {
		log.Printf("临时资源清理失败 path=%s: %v", path, e)
	}
}
