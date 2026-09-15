package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"nginx_web_ui/internal/version"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

var tagPattern = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
var client = &http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 || req.URL.Scheme != "https" {
		return errors.New("拒绝不安全的下载重定向")
	}
	return nil
}}

type Release struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name string `json:"name"`
	} `json:"assets"`
}
type Status struct {
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	Available bool   `json:"available"`
	URL       string `json:"url"`
}

func newer(next, current string) bool {
	if !tagPattern.MatchString(next) {
		return false
	}
	if current == "dev" {
		return true
	}
	if !tagPattern.MatchString(current) {
		return false
	}
	a, b := strings.Split(next[1:], "."), strings.Split(current[1:], ".")
	for i := range a {
		// 十进制字符串比较避免版本号溢出。
		if len(a[i]) != len(b[i]) {
			return len(a[i]) > len(b[i])
		}
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}
func request(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "nginx-web-ui/"+version.Version)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GitHub 返回 HTTP %d，请稍后重试", resp.StatusCode)
	}
	return resp, nil
}
func latest(ctx context.Context) (Release, error) {
	var release Release
	resp, err := request(ctx, "https://api.github.com/repos/"+version.Repository+"/releases/latest")
	if err != nil {
		return release, err
	}
	defer resp.Body.Close()
	err = json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&release)
	if err != nil {
		return release, errors.New("GitHub Release 数据无效")
	}
	if release.Draft || release.Prerelease || !tagPattern.MatchString(release.Tag) {
		return release, errors.New("没有可用的正式版本")
	}
	return release, nil
}
func Check(ctx context.Context) (Status, error) {
	release, err := latest(ctx)
	if err != nil {
		return Status{}, err
	}
	return Status{Current: version.Version, Latest: release.Tag, Available: newer(release.Tag, version.Version), URL: "https://github.com/" + version.Repository + "/releases/tag/" + release.Tag}, nil
}
func Supported() bool {
	return runtime.GOOS == "linux" && (runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64")
}

func Install(ctx context.Context, tag, configPath string) error {
	if !Supported() {
		return errors.New("自动更新仅支持 Linux amd64/arm64")
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		return err
	}
	return install(ctx, tag, configPath, executable)
}

func install(ctx context.Context, tag, configPath, executable string) error {
	release, err := latest(ctx)
	if err != nil {
		return err
	}
	if tag != release.Tag || !newer(tag, version.Version) {
		return errors.New("版本信息已变化或没有新版本，请重新检查")
	}
	asset := "nginx_web_ui-linux-" + runtime.GOARCH
	haveBinary, haveSum := false, false
	for _, a := range release.Assets {
		if a.Name == asset {
			haveBinary = true
		}
		if a.Name == "SHA256SUMS" {
			haveSum = true
		}
	}
	if !haveBinary || !haveSum {
		return errors.New("Release 缺少当前平台程序或 SHA256SUMS")
	}
	base := "https://github.com/" + version.Repository + "/releases/download/" + tag + "/"
	resp, err := request(ctx, base+"SHA256SUMS")
	if err != nil {
		return err
	}
	sums, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	if err != nil {
		return err
	}
	expected, err := checksum(sums, asset)
	if err != nil {
		return err
	}
	candidate, err := os.CreateTemp(filepath.Dir(executable), ".nginx-web-ui-update-*")
	if err != nil {
		return err
	}
	defer os.Remove(candidate.Name())
	defer candidate.Close()
	resp, err = request(ctx, base+asset)
	if err != nil {
		return err
	}
	hash := sha256.New()
	count, err := io.Copy(io.MultiWriter(candidate, hash), io.LimitReader(resp.Body, (64<<20)+1))
	resp.Body.Close()
	if err != nil {
		return err
	}
	if count == 0 || count > 64<<20 {
		return errors.New("更新文件大小无效")
	}
	if hex.EncodeToString(hash.Sum(nil)) != expected {
		return errors.New("SHA256 校验失败，已取消更新")
	}
	if err = candidate.Chmod(0755); err != nil {
		return err
	}
	if err = candidate.Sync(); err != nil {
		return err
	}
	if err = candidate.Close(); err != nil {
		return err
	}
	checkCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(checkCtx, candidate.Name(), "-version").Output()
	if err != nil || strings.TrimSpace(string(out)) != tag {
		return errors.New("新程序版本或运行兼容性检查失败")
	}
	if err = exec.CommandContext(checkCtx, candidate.Name(), "-config", configPath, "-check-config").Run(); err != nil {
		return errors.New("新程序无法读取当前配置或 JSON 数据，已取消更新")
	}
	if err = os.Rename(candidate.Name(), executable); err != nil {
		return err
	}
	return nil
}
func checksum(data []byte, asset string) (string, error) {
	found := ""
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || strings.TrimPrefix(fields[1], "*") != asset {
			continue
		}
		decoded, err := hex.DecodeString(fields[0])
		if err != nil || len(decoded) != sha256.Size || found != "" {
			return "", errors.New("SHA256SUMS 格式无效")
		}
		found = strings.ToLower(fields[0])
	}
	if found == "" {
		return "", errors.New("SHA256SUMS 中没有当前平台文件")
	}
	return found, nil
}
