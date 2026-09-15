package update

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"nginx_web_ui/internal/config"
	"nginx_web_ui/internal/version"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func Command(args []string) error {
	flags := flag.NewFlagSet("update", flag.ContinueOnError)
	configPath := flags.String("config", "config.json", "现有 JSON 配置文件")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("用法: ./nginx_web_ui update [-config /path/config.json]")
	}
	if !Supported() {
		return errors.New("自动更新仅支持 Linux amd64/arm64")
	}
	// 更新命令通过 sudo 执行；运行中的 WebUI 只需保持原有权限。
	if os.Geteuid() != 0 {
		return errors.New("请使用 sudo ./nginx_web_ui update，以替换程序并重启服务")
	}
	path, err := filepath.Abs(*configPath)
	if err != nil {
		return err
	}
	if _, err = os.Stat(path); err != nil {
		return fmt.Errorf("读取现有配置: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(filepath.Dir(executable), ".nginx-web-ui-update.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return errors.New("已有更新命令正在运行")
	}
	status, err := Check(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("当前版本: %s，最新版本: %s\n", version.Version, status.Latest)
	if !status.Available {
		fmt.Println("当前已是最新版本，无需更新。")
		return nil
	}
	restart, err := runningService(ctx)
	if err != nil {
		return err
	}
	fmt.Println("正在下载并校验 GitHub Release…")
	if err = Install(ctx, status.Latest, path); err != nil {
		return err
	}
	if restart {
		if err = exec.CommandContext(ctx, "systemctl", "restart", "nginx-web-ui.service").Run(); err != nil {
			return fmt.Errorf("新程序已安装，但服务重启失败，请检查 systemctl status nginx-web-ui: %w", err)
		}
		if err = health(ctx, path); err != nil {
			return err
		}
		fmt.Println("更新完成，nginx-web-ui.service 已重启，健康检查通过。请重新登录。")
	} else {
		fmt.Println("更新完成，未检测到由本程序运行的 nginx-web-ui.service，请按原方式启动程序。")
	}
	return nil
}

// 只重启确实使用当前二进制的既有服务，避免影响同机其他部署。
func runningService(ctx context.Context) (bool, error) {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return false, nil
	}
	output, err := exec.CommandContext(ctx, "systemctl", "show", "nginx-web-ui.service", "--property=MainPID", "--value").Output()
	if err != nil {
		return false, nil
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(output)))
	if err != nil || pid == 0 {
		return false, nil
	}
	running, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	if err != nil {
		return false, fmt.Errorf("检查运行程序失败: %w", err)
	}
	current, err := os.Executable()
	if err != nil {
		return false, err
	}
	if strings.TrimSuffix(running, " (deleted)") != strings.TrimSuffix(current, " (deleted)") {
		return false, errors.New("nginx-web-ui.service 使用另一份程序，请在实际部署目录执行更新")
	}
	return true, nil
}

func health(ctx context.Context, path string) error {
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	host := cfg.Server.Host
	if host == "::" {
		host = "::1"
	}
	if host == "0.0.0.0" {
		host = "127.0.0.1"
	}
	endpoint := "http://" + net.JoinHostPort(host, strconv.Itoa(cfg.Server.Port)) + "/api/health"
	checkClient := &http.Client{Timeout: time.Second, Transport: &http.Transport{Proxy: nil}}
	defer checkClient.CloseIdleConnections()
	for i := 0; i < 20; i++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return err
		}
		resp, err := checkClient.Do(req)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	return errors.New("程序已替换，但健康检查未通过，请检查 nginx-web-ui.service 日志")
}
