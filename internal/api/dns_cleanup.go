package api

import (
	"context"
	"errors"
	"time"

	"github.com/gin-gonic/gin"
	"nginx_web_ui/internal/audit"
	"nginx_web_ui/internal/cloudflare"
	"nginx_web_ui/internal/site"
)

// 调用方持有站点保存锁。远端失败时，本地删除已提交，清理记录保留供独立重试。
func (a *App) deleteFinalRedirect(c *gin.Context, s site.Site) {
	if c.Query("confirm_version") != s.UpdatedAt.Format(time.RFC3339Nano) {
		Fail(c, 409, "SITE_CHANGED", errors.New("站点已变更，请刷新后确认删除最后的路径和本地配置"))
		return
	}
	var pending *site.DNSCleanup
	if c.Query("delete_dns") == "true" && a.Config.Cloudflare.Active() {
		ip := a.Config.PublicIP
		if ip == "" {
			ip = a.Config.Cloudflare.OriginIP
		}
		pending = &site.DNSCleanup{OriginIP: ip, AccountID: a.Config.Cloudflare.AccountID}
	}
	c.Set("audit_action", "DELETE_SITE")
	c.Set("audit_target", s.PrimaryDomain)
	if err := a.Nginx.DeleteLocal(c.Request.Context(), s.ID, pending); err != nil {
		siteError(c, err)
		return
	}
	result := gin.H{"site_deleted": true, "dns_status": "skipped"}
	if pending != nil {
		s.PendingDNS = pending
		err := a.finishDNSCleanup(c.Request.Context(), s)
		entry := audit.Entry{User: current(c).Username, IP: c.ClientIP(), Action: "DELETE_CLOUDFLARE_DNS", Target: s.PrimaryDomain, Success: err == nil}
		if err != nil {
			entry.Error = err.Error()
			result["dns_status"], result["dns_error"] = "pending", err.Error()
		} else {
			result["dns_status"] = "deleted"
		}
		a.Audit.Record(entry)
	}
	OK(c, result)
}

func (a *App) finishDNSCleanup(ctx context.Context, s site.Site) error {
	cfg := a.Config.Cloudflare
	if !cfg.Active() {
		return errors.New("Cloudflare 未启用")
	}
	if cfg.AccountID != s.PendingDNS.AccountID {
		return errors.New("Cloudflare 账户配置已变更，请核对原账户后重试")
	}
	cfg.OriginIP = s.PendingDNS.OriginIP
	if err := cloudflare.New(cfg, cfg.OriginIP).Delete(ctx, s.PrimaryDomain); err != nil {
		return err
	}
	return a.Sites.FinishDNSCleanup(s.ID)
}

func (a *App) listDNSCleanups(c *gin.Context) {
	rows, err := a.Sites.DNSCleanups()
	if err != nil {
		siteError(c, err)
		return
	}
	items := make([]gin.H, 0, len(rows))
	for _, s := range rows {
		items = append(items, gin.H{"id": s.ID, "domain": s.PrimaryDomain})
	}
	OK(c, items)
}

func (a *App) retryDNSCleanup(c *gin.Context) {
	a.siteSaveMu.Lock()
	defer a.siteSaveMu.Unlock()
	rows, err := a.Sites.DNSCleanups()
	if err != nil {
		siteError(c, err)
		return
	}
	for _, s := range rows {
		if s.ID == c.Param("id") {
			c.Set("audit_target", s.PrimaryDomain)
			if err := a.finishDNSCleanup(c.Request.Context(), s); err != nil {
				Fail(c, 502, "CLOUDFLARE_DELETE_FAILED", err)
				return
			}
			OK(c, nil)
			return
		}
	}
	// 同一任务已经完成或域名已重新使用，重复点击不会再请求 Cloudflare。
	OK(c, nil)
}
