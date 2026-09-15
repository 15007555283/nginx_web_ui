package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
)

type Cloudflare struct {
	Enabled   *bool  `json:"enabled,omitempty"`
	AccountID string `json:"account_id"`
	Proxied   bool   `json:"proxied"`
	TTL       int    `json:"ttl"`
	APIToken  string `json:"api_token"`
	OriginIP  string `json:"origin_ip,omitempty"`
}

// 省略 enabled 时兼容 v1.0.1 的 Token 启用方式。
func (c Cloudflare) Active() bool {
	return c.APIToken != "" && (c.Enabled == nil || *c.Enabled)
}

type Config struct {
	UserAdmin  string     `json:"user_admin"`
	LocalMode  bool       `json:"local_mode"`
	PublicIP   string     `json:"public_ip"`
	Cloudflare Cloudflare `json:"cloudflare"`
	Server     struct {
		Host string `json:"host"`
		Port int    `json:"port"`
	} `json:"server"`
	Nginx struct {
		ConfigDir      string `json:"config_dir"`
		TestCommand    string `json:"test_command"`
		ReloadCommand  string `json:"reload_command"`
		RestartCommand string `json:"restart_command"`
		AutoReload     bool   `json:"auto_reload"`
		TimeoutSeconds int    `json:"timeout_seconds"`
	} `json:"nginx"`
	Storage struct {
		DBDir     string `json:"db_dir"`
		WWWRoot   string `json:"wwwroot"`
		UploadDir string `json:"upload_dir"`
		TmpDir    string `json:"tmp_dir"`
	} `json:"storage"`
	Session struct {
		ExpireHours int  `json:"expire_hours"`
		Secure      bool `json:"secure"`
	} `json:"session"`
	Upload struct {
		MaxSizeMB     int64 `json:"max_size_mb"`
		MaxFiles      int   `json:"max_files"`
		MaxExpandedMB int64 `json:"max_expanded_mb"`
	} `json:"upload"`
	Log struct {
		File string `json:"file"`
	} `json:"log"`
}

func Load(path string) (Config, error) {
	var c Config
	c.Cloudflare.Proxied = true
	c.Cloudflare.TTL = 1
	c.Nginx.TimeoutSeconds = 30
	c.Upload.MaxFiles = 10000
	c.Upload.MaxExpandedMB = 1024
	f, err := os.Open(path)
	if err != nil {
		return c, err
	}
	defer f.Close()
	d := json.NewDecoder(f)
	d.DisallowUnknownFields()
	if err = d.Decode(&c); err != nil {
		return c, fmt.Errorf("配置 JSON: %w", err)
	}
	if err = d.Decode(new(any)); err != io.EOF {
		return c, errors.New("配置包含多余内容")
	}
	if c.Server.Host == "" || c.Server.Port < 1 || c.Server.Port > 65535 || c.Session.ExpireHours < 1 || c.Session.ExpireHours > 8760 || c.Upload.MaxSizeMB < 1 || c.Upload.MaxSizeMB > 102400 || c.Upload.MaxExpandedMB < 1 || c.Upload.MaxExpandedMB > 102400 || c.Upload.MaxFiles < 1 || c.Nginx.TimeoutSeconds < 1 || c.Nginx.TimeoutSeconds > 3600 {
		return c, errors.New("配置中的地址、端口、有效期或限制无效")
	}
	for _, v := range []string{c.Nginx.TestCommand, c.Nginx.ReloadCommand, c.Nginx.RestartCommand} {
		if !c.LocalMode && (strings.TrimSpace(v) == "" || strings.ContainsAny(v, "\n\r;|&><`$\"'")) {
			return c, errors.New("Nginx 命令不能为空且不支持 Shell 语法")
		}
	}
	// 旧配置仍可读取 origin_ip，新配置以 public_ip 为准。
	if c.PublicIP == "" {
		c.PublicIP = c.Cloudflare.OriginIP
	}
	if c.Cloudflare.Enabled != nil && *c.Cloudflare.Enabled && strings.TrimSpace(c.Cloudflare.APIToken) == "" {
		return c, errors.New("启用 Cloudflare 时必须填写 api_token")
	}
	if c.Cloudflare.Active() && net.ParseIP(c.PublicIP) == nil {
		return c, errors.New("启用 Cloudflare 时必须填写有效的 public_ip")
	}
	if c.Cloudflare.TTL != 1 && (c.Cloudflare.TTL < 30 || c.Cloudflare.TTL > 86400) {
		return c, errors.New("Cloudflare ttl 必须为 1（自动）或 30–86400 秒；低于 60 秒仅适用于 Enterprise Zone")
	}
	base, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return c, err
	}
	// 本地模式使用独立目录，不读取或改写原有站点数据及系统 Nginx 目录。
	if c.LocalMode {
		root := filepath.Join(base, "data", "local")
		c.Nginx.ConfigDir = filepath.Join(root, "nginx")
		c.Storage.DBDir = filepath.Join(root, "db")
		c.Storage.WWWRoot = filepath.Join(root, "www")
		c.Storage.UploadDir = filepath.Join(root, "uploads")
		c.Storage.TmpDir = filepath.Join(root, "tmp")
		c.Log.File = filepath.Join(root, "logs", "nginx_web_ui.log")
	}
	paths := []*string{&c.Nginx.ConfigDir, &c.Storage.DBDir, &c.Storage.WWWRoot, &c.Storage.UploadDir, &c.Storage.TmpDir, &c.Log.File}
	for _, p := range paths {
		if strings.TrimSpace(*p) == "" || strings.ContainsAny(*p, "\r\n\x00") {
			return c, errors.New("存储路径不能为空")
		}
		if !filepath.IsAbs(*p) {
			*p = filepath.Join(base, *p)
		}
		*p = filepath.Clean(*p)
		if *p == string(filepath.Separator) {
			return c, errors.New("不能使用文件系统根目录")
		}
	}

	dirs := []string{c.Nginx.ConfigDir, c.Storage.DBDir, c.Storage.WWWRoot, c.Storage.UploadDir, c.Storage.TmpDir, filepath.Dir(c.Log.File)}
	for i, a := range dirs {
		for j, b := range dirs {
			if i != j && (a == b || strings.HasPrefix(a, b+string(filepath.Separator))) {
				return c, errors.New("配置、DB、站点、上传、临时和日志目录必须相互独立")
			}
		}
	}
	return c, nil
}
func (c Config) InitDirs() error {
	for _, p := range []string{c.Nginx.ConfigDir, c.Storage.DBDir, c.Storage.WWWRoot, c.Storage.UploadDir, c.Storage.TmpDir, filepath.Dir(c.Log.File)} {
		mode := os.FileMode(0700)
		if p == c.Storage.WWWRoot || p == c.Nginx.ConfigDir {
			mode = 0755
		}
		if err := os.MkdirAll(p, mode); err != nil {
			return fmt.Errorf("创建目录 %s: %w", p, err)

		}
		// macOS 的 /tmp 和 /var 等系统别名允许存在，末级工作目录不得是符号链接。
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("工作目录不能是符号链接: %s", p)
		}
	}
	return nil
}
