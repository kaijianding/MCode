package quota

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"mcode/internal/procattr"
)

const (
	localSummaryPath    = "/exa.language_server_pb.LanguageServerService/RetrieveUserQuotaSummary"
	localUserStatusPath = "/exa.language_server_pb.LanguageServerService/GetUserStatus"
	// csrfHeader 是 agy 1.6.1 起本地 language_server 要求的请求头，缺了返回 401。
	csrfHeader = "X-Codeium-Csrf-Token"
)

var procRoot = "/proc"

var defaultLocalHTTPClient = &http.Client{
	Transport: &http.Transport{
		// agy 本地 language_server 仅监听 127.0.0.1 并使用自签证书，
		// LocalClient 只连接 127.0.0.1 回环地址，因此跳过证书校验。
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	},
}

// ListenPorts 查询指定根 pid 当前在本地监听的 TCP 端口（去重）。
// shortcut: 只查根 pid（Homebrew 包装脚本用 exec，pid 不变）；Linux 读 /proc/<pid>/{fd,net}，macOS 用 lsof，Windows 用 netstat（Linux/Windows 未实测）。
func ListenPorts(ctx context.Context, pid int) ([]int, error) {
	if pid <= 0 {
		return nil, fmt.Errorf("agy: invalid pid %d", pid)
	}
	if runtime.GOOS == "linux" {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return listenPortsFromProcDir(procRoot, pid)
	}
	if runtime.GOOS == "windows" {
		cmd := procattr.HideWindow(exec.CommandContext(ctx, "netstat", "-ano", "-p", "TCP"))
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("netstat pid %d: %w", pid, err)
		}
		return parseNetstatPorts(string(out), pid), nil
	}

	cmd := procattr.HideWindow(exec.CommandContext(ctx, "lsof", "-nP", "-a", "-iTCP", "-sTCP:LISTEN", "-p", strconv.Itoa(pid)))
	out, err := cmd.Output()
	ports := parseLsofPorts(string(out))
	if err != nil {
		// lsof 在没有匹配的监听套接字时退出码为 1 且 stdout 为空，属于正常未就绪状态。
		if len(ports) == 0 && len(bytes.TrimSpace(out)) == 0 {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
				return nil, nil
			}
		}
		return nil, fmt.Errorf("lsof pid %d: %w", pid, err)
	}
	return ports, nil
}

func listenPortsFromProcDir(root string, pid int) ([]int, error) {
	pidDir := filepath.Join(root, strconv.Itoa(pid))
	inodes, err := readProcSocketInodes(filepath.Join(pidDir, "fd"))
	if err != nil {
		return nil, fmt.Errorf("proc fd pid %d: %w", pid, err)
	}
	if len(inodes) == 0 {
		return nil, nil
	}

	var ports []int
	seen := make(map[int]struct{})
	for _, name := range []string{"tcp", "tcp6"} {
		data, err := os.ReadFile(filepath.Join(pidDir, "net", name))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("proc net/%s pid %d: %w", name, pid, err)
		}
		for _, port := range parseProcNetTCPListenPorts(string(data), inodes) {
			if _, dup := seen[port]; !dup {
				seen[port] = struct{}{}
				ports = append(ports, port)
			}
		}
	}
	return ports, nil
}

func readProcSocketInodes(fdDir string) (map[string]struct{}, error) {
	entries, err := os.ReadDir(fdDir)
	if err != nil {
		return nil, err
	}
	inodes := make(map[string]struct{})
	for _, entry := range entries {
		target, err := os.Readlink(filepath.Join(fdDir, entry.Name()))
		if err != nil {
			if errors.Is(err, os.ErrPermission) {
				return nil, err
			}
			continue
		}
		if strings.HasPrefix(target, "socket:[") && strings.HasSuffix(target, "]") {
			inode := target[len("socket:[") : len(target)-1]
			if inode != "" {
				inodes[inode] = struct{}{}
			}
		}
	}
	return inodes, nil
}

func parseProcNetTCPListenPorts(content string, inodes map[string]struct{}) []int {
	if len(inodes) == 0 {
		return nil
	}
	var ports []int
	seen := make(map[int]struct{})
	for _, line := range strings.Split(content, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 10 {
			continue
		}
		if !strings.EqualFold(fields[3], "0A") {
			continue
		}
		if _, ok := inodes[fields[9]]; !ok {
			continue
		}
		addrHex, portHex, ok := strings.Cut(fields[1], ":")
		if !ok || !isProcLoopbackOrWildcardAddr(addrHex) {
			continue
		}
		port64, err := strconv.ParseInt(portHex, 16, 32)
		if err != nil || port64 <= 0 || port64 > 65535 {
			continue
		}
		port := int(port64)
		if _, dup := seen[port]; !dup {
			seen[port] = struct{}{}
			ports = append(ports, port)
		}
	}
	return ports
}

func isProcLoopbackOrWildcardAddr(addrHex string) bool {
	switch strings.ToUpper(addrHex) {
	case "0100007F", "00000000", "00000000000000000000000001000000", "00000000000000000000000000000000":
		return true
	default:
		return false
	}
}

func parseLsofPorts(output string) []int {
	var ports []int
	seen := make(map[int]struct{})
	for _, line := range strings.Split(output, "\n") {
		if !strings.Contains(line, "(LISTEN)") {
			continue
		}
		fields := strings.Fields(line)
		for i, f := range fields {
			if f == "(LISTEN)" && i > 0 {
				if port, ok := parseAddrPort(fields[i-1]); ok {
					if _, dup := seen[port]; !dup {
						seen[port] = struct{}{}
						ports = append(ports, port)
					}
				}
				break
			}
		}
	}
	sort.Ints(ports)
	return ports
}

func parseNetstatPorts(output string, pid int) []int {
	targetPID := strconv.Itoa(pid)
	var ports []int
	seen := make(map[int]struct{})
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		proto := strings.ToUpper(fields[0])
		if proto != "TCP" && proto != "TCPV6" {
			continue
		}
		if !strings.EqualFold(fields[3], "LISTENING") || fields[4] != targetPID {
			continue
		}
		if port, ok := parseAddrPort(fields[1]); ok {
			if _, dup := seen[port]; !dup {
				seen[port] = struct{}{}
				ports = append(ports, port)
			}
		}
	}
	sort.Ints(ports)
	return ports
}

func parseAddrPort(addr string) (int, bool) {
	idx := strings.LastIndexByte(addr, ':')
	if idx < 0 || idx+1 >= len(addr) {
		return 0, false
	}
	port, err := strconv.Atoi(addr[idx+1:])
	if err != nil || port <= 0 || port > 65535 {
		return 0, false
	}
	return port, true
}

// LocalClient 通过本地 agy 进程的 127.0.0.1 language_server 接口查询额度。
type LocalClient struct {
	HTTPClient *http.Client
	// DaemonDir 是 agy 写 cli_<port>.json 的目录，里面有端口对应的 csrfToken。
	// 为空时按 HOME/.gemini/antigravity-cli/daemon 解析，隔离账号的 HOME 在 env 里。
	DaemonDir string
	// Env 提供 HOME，用于定位 DaemonDir；为空时用 os.UserHomeDir。
	Env []string
}

func (c *LocalClient) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return defaultLocalHTTPClient
}

type localSummaryResp struct {
	Response *summaryResp      `json:"response"`
	Groups   []rawSummaryGroup `json:"groups"`
}

func (r localSummaryResp) groups() []rawSummaryGroup {
	if len(r.Groups) > 0 {
		return r.Groups
	}
	if r.Response != nil {
		return r.Response.Groups
	}
	return nil
}

type localUserStatusResp struct {
	UserStatus struct {
		Email                  string `json:"email"`
		Name                   string `json:"name"`
		CascadeModelConfigData struct {
			ClientModelConfigs []struct {
				ModelID   string        `json:"modelId"`
				Label     string        `json:"label"`
				QuotaInfo *rawQuotaInfo `json:"quotaInfo"`
			} `json:"clientModelConfigs"`
		} `json:"cascadeModelConfigData"`
		UserTier struct {
			Name string `json:"name"`
		} `json:"userTier"`
		PlanStatus struct {
			PlanInfo struct {
				PlanName string `json:"planName"`
			} `json:"planInfo"`
		} `json:"planStatus"`
	} `json:"userStatus"`
}

// Fetch 按端口逐个尝试 HTTPS 再尝试 HTTP，依次调用 RetrieveUserQuotaSummary 与 GetUserStatus。
func (c *LocalClient) Fetch(ctx context.Context, ports []int) (Result, error) {
	if len(ports) == 0 {
		return Result{}, errors.New("agy: no local listening ports")
	}

	summaryReqBody := []byte(`{"forceRefresh":true}`)
	var workingBase string
	var sumResp localSummaryResp
	var lastErr error

	for _, port := range ports {
		if port <= 0 || port > 65535 {
			continue
		}
		for _, scheme := range []string{"https", "http"} {
			baseURL := fmt.Sprintf("%s://127.0.0.1:%d", scheme, port)
			status, body, err := c.postConnect(ctx, baseURL+localSummaryPath, summaryReqBody)
			if err != nil {
				lastErr = err
				continue
			}
			if fErr := checkForbiddenBody(body); fErr != nil {
				return Result{}, fErr
			}
			if status != http.StatusOK {
				lastErr = fmt.Errorf("RetrieveUserQuotaSummary status %d: %s", status, string(body))
				continue
			}
			if err := json.Unmarshal(body, &sumResp); err != nil {
				lastErr = fmt.Errorf("unmarshal RetrieveUserQuotaSummary: %w", err)
				continue
			}
			workingBase = baseURL
			break
		}
		if workingBase != "" {
			break
		}
	}

	if workingBase == "" {
		if lastErr != nil {
			return Result{}, lastErr
		}
		return Result{}, errors.New("agy: failed to reach local quota endpoint")
	}

	userStatusReq := []byte(`{"metadata":{"ideName":"antigravity","extensionName":"antigravity","ideVersion":"unknown","locale":"en"}}`)
	status, body, err := c.postConnect(ctx, workingBase+localUserStatusPath, userStatusReq)
	if err != nil {
		return Result{}, err
	}
	if fErr := checkForbiddenBody(body); fErr != nil {
		return Result{}, fErr
	}
	if status != http.StatusOK {
		return Result{}, fmt.Errorf("GetUserStatus status %d: %s", status, string(body))
	}

	var statusResp localUserStatusResp
	if err := json.Unmarshal(body, &statusResp); err != nil {
		return Result{}, fmt.Errorf("unmarshal GetUserStatus: %w", err)
	}

	modelsParsed := make(map[string]modelQuota)
	for _, cfg := range statusResp.UserStatus.CascadeModelConfigData.ClientModelConfigs {
		if cfg.ModelID == "" || !cfg.QuotaInfo.hasFraction() {
			continue
		}
		modelsParsed[cfg.ModelID] = modelQuota{
			usedPercent: calcUsedPercent(cfg.QuotaInfo.fraction()),
			resetAt:     parseResetTime(cfg.QuotaInfo.reset()),
		}
	}

	tier := strings.TrimSpace(statusResp.UserStatus.UserTier.Name)
	if tier == "" {
		tier = strings.TrimSpace(statusResp.UserStatus.PlanStatus.PlanInfo.PlanName)
	}

	return Result{
		Email:  strings.TrimSpace(statusResp.UserStatus.Email),
		Name:   strings.TrimSpace(statusResp.UserStatus.Name),
		Tier:   tier,
		Groups: buildQuotaGroups(sumResp.groups(), modelsParsed),
	}, nil
}

func (c *LocalClient) postConnect(ctx context.Context, url string, body []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	if token := c.csrfToken(portFromURL(url)); token != "" {
		req.Header.Set(csrfHeader, token)
	}

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, err
	}
	return resp.StatusCode, respBody, nil
}

// portFromURL 取出请求地址的端口；地址不带端口时返回 0。
func portFromURL(rawURL string) int {
	u, err := url.Parse(rawURL)
	if err != nil {
		return 0
	}
	port, _ := strconv.Atoi(u.Port())
	return port
}

// csrfToken 读 agy daemon 发现文件里该端口的 csrfToken。
// agy 1.6.1 起本地接口没有这个头就返回 401，额度刷新会退到不含档位的 `agy usage`。
func (c *LocalClient) csrfToken(port int) string {
	if port <= 0 {
		return ""
	}
	dir := c.DaemonDir
	if dir == "" {
		home := envValue(c.Env, "HOME")
		if home == "" {
			home, _ = os.UserHomeDir()
		}
		if home == "" {
			return ""
		}
		dir = filepath.Join(home, ".gemini", "antigravity-cli", "daemon")
	}
	data, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("cli_%d.json", port)))
	if err != nil {
		return ""
	}
	var disc struct {
		CSRFToken string `json:"csrfToken"`
	}
	if err := json.Unmarshal(data, &disc); err != nil {
		return ""
	}
	return strings.TrimSpace(disc.CSRFToken)
}

func envValue(env []string, key string) string {
	prefix := key + "="
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			return entry[len(prefix):]
		}
	}
	return ""
}
