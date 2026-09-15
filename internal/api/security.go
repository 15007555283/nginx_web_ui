package api

import (
	"errors"
	"github.com/gin-gonic/gin"
	"sync"
	"time"
)

type attempts struct {
	count int
	until time.Time
}

func authLimit() gin.HandlerFunc {
	var mu sync.Mutex
	visits := map[string]attempts{}
	return func(c *gin.Context) {
		if c.Request.Method != "POST" || (c.FullPath() != "/api/auth/login" && c.FullPath() != "/api/auth/init") {
			c.Next()
			return
		}
		now := time.Now()
		mu.Lock()
		// ponytail: 低并发管理台使用单锁和有界 IP 表；高流量时再采用独立限流服务。
		for ip, v := range visits {
			if !now.Before(v.until) {
				delete(visits, ip)
			}
		}
		ip := c.ClientIP()
		v, exists := visits[ip]
		if !exists {
			v.until = now.Add(time.Minute)
		}
		blocked := v.count >= 20 || (!exists && len(visits) >= 10000)
		if !blocked {
			v.count++
			visits[ip] = v
		}
		mu.Unlock()
		if blocked {
			c.Header("Retry-After", "60")
			Fail(c, 429, "RATE_LIMITED", errors.New("登录尝试过于频繁，请稍后重试"))
			return
		}
		c.Next()
	}
}
