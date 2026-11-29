package accounts

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"mcode/internal/fsutil"
	"mcode/internal/procattr"
	"mcode/internal/providers/agy/quota"
)

// Antigravity 官方客户端 OAuth 凭据常量。
const (
	OfficialClientID     = "1071006060591-tmhssin2h21lcre235vtolojh4g403ep.apps.googleusercontent.com"
	OfficialClientSecret = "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"

	DefaultAuthURL     = "https://accounts.google.com/o/oauth2/v2/auth"
	DefaultTokenURL    = "https://oauth2.googleapis.com/token"
	DefaultUserInfoURL = "https://www.googleapis.com/oauth2/v2/userinfo"

	OAuthScopes = "openid https://www.googleapis.com/auth/cloud-platform https://www.googleapis.com/auth/userinfo.email https://www.googleapis.com/auth/userinfo.profile https://www.googleapis.com/auth/cclog https://www.googleapis.com/auth/experimentsandconfigs"
)

// OAuthEndpoints 包含可注入的 OAuth 端点配置。
type OAuthEndpoints struct {
	AuthURL     string
	TokenURL    string
	UserInfoURL string
}

func (e OAuthEndpoints) withDefaults() OAuthEndpoints {
	if e.AuthURL == "" {
		e.AuthURL = DefaultAuthURL
	}
	if e.TokenURL == "" {
		e.TokenURL = DefaultTokenURL
	}
	if e.UserInfoURL == "" {
		e.UserInfoURL = DefaultUserInfoURL
	}
	return e
}

type accountResult struct {
	account Account
	err     error
}

// ErrReloginEmailMismatch 重新登录时授权的 Google 账号邮箱与目标账号已有邮箱不一致。
var ErrReloginEmailMismatch = errors.New("登录的 Google 账号与该账号不一致")

// LoginSession 封装单次登录授权的生命周期与交互通道。
type LoginSession struct {
	manager     *Manager
	targetID    string
	authURL     string
	state       string
	verifier    string
	redirectURI string
	cancel      context.CancelFunc
	sessionCtx  context.Context
	server      *http.Server
	resChan     chan accountResult
	once        sync.Once
}

// URL 返回浏览器打开的授权 URL。
func (s *LoginSession) URL() string {
	return s.authURL
}

// Cancel 主动取消当前登录流程并关闭本地监听服务器。
func (s *LoginSession) Cancel() {
	s.cancel()
	if s.server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.server.Shutdown(ctx)
	}
}

// Wait 阻塞等待登录结果或外部 context 取消。
func (s *LoginSession) Wait(ctx context.Context) (Account, error) {
	defer s.Cancel()
	select {
	case res := <-s.resChan:
		return res.account, res.err
	case <-ctx.Done():
		s.Cancel()
		return Account{}, ctx.Err()
	case <-s.sessionCtx.Done():
		s.Cancel()
		if errors.Is(s.sessionCtx.Err(), context.Canceled) {
			return Account{}, context.Canceled
		}
		return Account{}, errors.New("oauth login timeout (180s)")
	}
}

// Submit 支持通过备用通道手动提交授权码或完整回调 URL。
func (s *LoginSession) Submit(input string) error {
	raw := strings.TrimSpace(input)
	if raw == "" {
		return errors.New("empty auth input")
	}

	code := raw
	if strings.Contains(raw, "?") || strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil {
			return errors.New("invalid callback URL")
		}
		q := u.Query()
		if q.Get("state") != s.state {
			return errors.New("state mismatch")
		}
		code = q.Get("code")
		if code == "" {
			return errors.New("missing authorization code")
		}
	}

	go s.exchangeAndFinish(code)
	return nil
}

// exchangeAndFinish 兑换 token 并完成合并，仅执行一次。
func (s *LoginSession) exchangeAndFinish(code string) {
	s.once.Do(func() {
		acc, err := s.manager.exchangeTokenAndSave(s.sessionCtx, code, s.verifier, s.redirectURI, s.targetID)
		s.resChan <- accountResult{account: acc, err: err}
		if s.server != nil {
			go func() {
				time.Sleep(500 * time.Millisecond)
				_ = s.server.Close()
			}()
		}
	})
}

// LoginStart 启动本地 OAuth 回调监听并拉起浏览器，整体超时 180 秒。
func (m *Manager) LoginStart(ctx context.Context) (*LoginSession, error) {
	return m.LoginStartFor(ctx, "")
}

// LoginStartFor 启动本地 OAuth 回调监听并拉起浏览器，targetID 非空时将结果写回指定账号，整体超时 180 秒。
func (m *Manager) LoginStartFor(ctx context.Context, targetID string) (*LoginSession, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen local port: %w", err)
	}

	port := listener.Addr().(*net.TCPAddr).Port
	redirectURI := fmt.Sprintf("http://127.0.0.1:%d/oauth-callback", port)

	// 生成 PKCE 验证码与挑战码（S256）
	verifierBytes := make([]byte, 32)
	if _, err := rand.Read(verifierBytes); err != nil {
		_ = listener.Close()
		return nil, fmt.Errorf("generate verifier: %w", err)
	}
	verifier := base64.RawURLEncoding.EncodeToString(verifierBytes)
	h := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(h[:])

	// 生成随机 state
	stateBytes := make([]byte, 16)
	if _, err := rand.Read(stateBytes); err != nil {
		_ = listener.Close()
		return nil, fmt.Errorf("generate state: %w", err)
	}
	state := hex.EncodeToString(stateBytes)

	endpoints := m.opts.Endpoints.withDefaults()
	q := url.Values{}
	q.Set("client_id", OfficialClientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("response_type", "code")
	q.Set("scope", OAuthScopes)
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	q.Set("access_type", "offline")
	q.Set("prompt", "consent")

	authURL := endpoints.AuthURL + "?" + q.Encode()

	sessionCtx, cancel := context.WithTimeout(ctx, 180*time.Second)
	session := &LoginSession{
		manager:     m,
		targetID:    targetID,
		authURL:     authURL,
		state:       state,
		verifier:    verifier,
		redirectURI: redirectURI,
		cancel:      cancel,
		sessionCtx:  sessionCtx,
		resChan:     make(chan accountResult, 1),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/oauth-callback", func(w http.ResponseWriter, r *http.Request) {
		reqState := r.URL.Query().Get("state")
		reqCode := r.URL.Query().Get("code")
		reqErr := r.URL.Query().Get("error")

		if reqState != session.state {
			http.Error(w, "Security validation failed: State mismatch", http.StatusBadRequest)
			return
		}

		if reqErr != "" {
			http.Error(w, "OAuth authorization failed", http.StatusBadRequest)
			session.once.Do(func() {
				session.resChan <- accountResult{err: errors.New("oauth authorization denied")}
			})
			return
		}
		if reqCode == "" {
			http.Error(w, "Missing authorization code", http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html><body style=\"font-family:sans-serif;padding:30px;\"><h2>登录成功</h2><p>已成功获取授权，可以关闭此窗口并返回 MCode。</p></body></html>"))

		go session.exchangeAndFinish(reqCode)
	})

	server := &http.Server{Handler: mux}
	session.server = server

	go func() {
		_ = server.Serve(listener)
	}()
	go func() {
		<-sessionCtx.Done()
		_ = server.Close()
	}()

	// 通过 Opener 打开浏览器
	opener := m.opts.Opener
	if opener == nil {
		opener = openBrowser
	}
	if err := opener(authURL); err != nil {
		// 浏览器打开失败不阻塞会话，用户可通过 URL() 与 Submit() 备用通道手动完成
		_ = err
	}

	return session, nil
}

// openBrowser 按平台选择打开 URL 的系统命令；procattr.HideWindow 避免 Windows 上闪出控制台窗口。
func openBrowser(u string) error {
	switch goos {
	case "darwin":
		return procattr.HideWindow(exec.Command("/usr/bin/open", u)).Start()
	case "windows":
		return procattr.HideWindow(exec.Command("rundll32", "url.dll,FileProtocolHandler", u)).Start()
	default:
		return procattr.HideWindow(exec.Command("xdg-open", u)).Start()
	}
}

type tokenExchangeResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
	IDToken      string `json:"id_token"`
}

type userInfoResponse struct {
	Email string `json:"email"`
	Name  string `json:"name"`
}

// exchangeTokenAndSave 调用官方 token 端点兑换凭据，通过 userinfo 校验，并在锁保护下合并落盘。
func (m *Manager) exchangeTokenAndSave(ctx context.Context, code, verifier, redirectURI, targetID string) (Account, error) {
	endpoints := m.opts.Endpoints.withDefaults()
	client := m.opts.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}

	form := url.Values{}
	form.Set("client_id", OfficialClientID)
	form.Set("client_secret", OfficialClientSecret)
	form.Set("code", code)
	form.Set("grant_type", "authorization_code")
	form.Set("redirect_uri", redirectURI)
	form.Set("code_verifier", verifier)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoints.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return Account{}, fmt.Errorf("create token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := client.Do(req)
	if err != nil {
		return Account{}, fmt.Errorf("token exchange request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return Account{}, fmt.Errorf("token exchange failed with status %d: %s", resp.StatusCode, string(body))
	}

	var tr tokenExchangeResponse
	if err := json.NewDecoder(resp.Body).Decode(&tr); err != nil {
		return Account{}, fmt.Errorf("decode token exchange response: %w", err)
	}
	if tr.AccessToken == "" {
		return Account{}, errors.New("empty access token received")
	}

	// 调 userinfo 校验邮箱
	userInfo, err := m.fetchUserInfo(ctx, endpoints.UserInfoURL, tr.AccessToken)
	if err != nil {
		return Account{}, fmt.Errorf("userinfo validation failed: %w", err)
	}
	if userInfo.Email == "" {
		return Account{}, errors.New("no email found in userinfo response")
	}

	expiry := m.opts.Now().Add(time.Duration(tr.ExpiresIn) * time.Second)
	tokenFile := OAuthTokenFile{
		AuthMethod: "consumer",
		IDToken:    tr.IDToken,
		Token: OAuthTokenData{
			AccessToken:  tr.AccessToken,
			TokenType:    tr.TokenType,
			RefreshToken: tr.RefreshToken,
			Expiry:       expiry,
		},
	}

	if targetID == "" {
		return m.mergeAndSaveAccount(tokenFile, userInfo.Email, userInfo.Name)
	}
	return m.reloginSaveAccount(targetID, tokenFile, userInfo.Email, userInfo.Name)
}

func (m *Manager) fetchUserInfo(ctx context.Context, userInfoURL, accessToken string) (userInfoResponse, error) {
	client := m.opts.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, userInfoURL, nil)
	if err != nil {
		return userInfoResponse{}, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)

	resp, err := client.Do(req)
	if err != nil {
		return userInfoResponse{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return userInfoResponse{}, fmt.Errorf("userinfo failed with status %d: %s", resp.StatusCode, string(body))
	}

	var ui userInfoResponse
	if err := json.NewDecoder(resp.Body).Decode(&ui); err != nil {
		return userInfoResponse{}, err
	}
	return ui, nil
}

// mergeAndSaveAccount 在锁内将凭证落盘并更新索引。
// 若 email 存在则更新原账号（走 withTokenLock）并激活，杜绝重复新增；否则新建隔离账号目录、指纹与索引项。
func (m *Manager) mergeAndSaveAccount(tokenFile OAuthTokenFile, email, name string) (Account, error) {
	acc, err := m.mergeAndSaveAccountLocked(tokenFile, email, name)
	if err != nil {
		return Account{}, err
	}
	m.refreshQuotaAfterLogin(acc.ID)
	return acc, nil
}

func (m *Manager) mergeAndSaveAccountLocked(tokenFile OAuthTokenFile, email, name string) (Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// 检查是否已有相同 email 的账号
	for i, acc := range m.index.Accounts {
		if acc.ID != SystemAccountID && acc.Email != "" && strings.EqualFold(acc.Email, email) {
			// 防幽灵写入校验：账号存在于当前索引中，仅更新 token 文件并激活状态
			return m.updateAccountTokenLocked(i, tokenFile, "", name)
		}
	}

	// 新建隔离账号
	accountID := uuid.NewString()
	if err := m.setupAccountLayout(accountID); err != nil {
		return Account{}, fmt.Errorf("setup layout for %s: %w", accountID, err)
	}

	// 写入 token 文件（走 withTokenLock）
	writeErr := m.withTokenLock(accountID, func(tokenPath string) error {
		return atomicWriteJSON(tokenPath, tokenFile)
	})
	if writeErr != nil {
		return Account{}, fmt.Errorf("write initial token for %s: %w", accountID, writeErr)
	}

	devProfile := generateDeviceProfile()
	newAcc := Account{
		ID:            accountID,
		Email:         email,
		Name:          name,
		Label:         "",
		Status:        StatusActive,
		StatusReason:  "",
		On:            true,
		Order:         len(m.index.Accounts),
		Weight:        100,
		ProjectID:     "",
		Tier:          "",
		DeviceProfile: devProfile,
		Quota:         make(map[string]QuotaGroup),
		QuotaReadAt:   "",
		QuotaStale:    false,
		AddedAt:       m.opts.Now().UTC().Format(time.RFC3339),
	}

	m.index.Accounts = append(m.index.Accounts, newAcc)
	if err := m.saveIndexLocked(); err != nil {
		return Account{}, err
	}

	return newAcc, nil
}

// reloginSaveAccount 将重新登录拿到的凭证写回 targetID 对应的已有账号，不新建账号。
func (m *Manager) reloginSaveAccount(targetID string, tokenFile OAuthTokenFile, email, name string) (Account, error) {
	acc, err := m.reloginSaveAccountLocked(targetID, tokenFile, email, name)
	if err != nil {
		return Account{}, err
	}
	m.refreshQuotaAfterLogin(acc.ID)
	return acc, nil
}

func (m *Manager) reloginSaveAccountLocked(targetID string, tokenFile OAuthTokenFile, email, name string) (Account, error) {
	m.mu.Lock()
	idx := -1
	for i := range m.index.Accounts {
		if m.index.Accounts[i].ID == targetID {
			idx = i
			break
		}
	}
	if idx == -1 {
		m.mu.Unlock()
		return Account{}, ErrAccountGone
	}
	if targetID == SystemAccountID {
		m.mu.Unlock()
		return m.mergeAndSaveAccountLocked(tokenFile, email, name)
	}
	defer m.mu.Unlock()

	if m.index.Accounts[idx].Email != "" && !strings.EqualFold(m.index.Accounts[idx].Email, email) {
		return Account{}, ErrReloginEmailMismatch
	}
	return m.updateAccountTokenLocked(idx, tokenFile, email, name)
}

// updateAccountTokenLocked 在已持有 m.mu 的前提下把新 token 写回指定索引账号并激活状态。
func (m *Manager) updateAccountTokenLocked(idx int, tokenFile OAuthTokenFile, email, name string) (Account, error) {
	accID := m.index.Accounts[idx].ID
	writeErr := m.withTokenLock(accID, func(tokenPath string) error {
		return atomicWriteJSON(tokenPath, tokenFile)
	})
	if writeErr != nil {
		return Account{}, fmt.Errorf("write updated token: %w", writeErr)
	}

	m.index.Accounts[idx].Status = StatusActive
	m.index.Accounts[idx].StatusReason = ""
	if email != "" && m.index.Accounts[idx].Email == "" {
		m.index.Accounts[idx].Email = email
	}
	if name != "" && m.index.Accounts[idx].Name == "" {
		m.index.Accounts[idx].Name = name
	}
	if err := m.saveIndexLocked(); err != nil {
		return Account{}, err
	}
	return cloneAccount(m.index.Accounts[idx]), nil
}

// TerminalLogin 为备用终端登录预建一个待定账号的目录布局，返回隔离环境参数。
func (m *Manager) TerminalLogin() (id string, env []string, args []string, err error) {
	tempID := uuid.NewString()
	if err := m.setupAccountLayout(tempID); err != nil {
		return "", nil, nil, fmt.Errorf("setup terminal login layout: %w", err)
	}

	homeDir := m.accountHomeDir(tempID)
	env, args = isolatedAgyEnvArgs(homeDir)

	// 本机 agy --help 未提供类似 login 或 auth 的专门子命令，未登录时直接启动交互式 agy 会话即可触发认证，
	// 因此子命令留空，仅传递 --gemini_dir 隔离目录参数（由 isolatedAgyEnvArgs 一并给出）。
	return tempID, env, args, nil
}

// AdoptTerminalLogin 通过本地额度探针核验指定待定账号的登录态并采纳合并。
func (m *Manager) AdoptTerminalLogin(ctx context.Context, id string) (Account, error) {
	// 系统账号映射宿主机真实凭证，禁止通过本入口读取/采纳。
	if id == SystemAccountID {
		return Account{}, errors.New("cannot adopt terminal login for the system account")
	}
	if m.opts.QuotaProbe == nil {
		return Account{}, errors.New("agy: quota probe is not configured")
	}
	if !isolatedLoginAvailable(ctx, m.accountHomeDir(id)) {
		return Account{}, errors.New("未检测到 agy 登录，请先在终端用上方命令完成登录")
	}

	_, env, args, err := m.buildRuntimeEnv(id)
	if err != nil {
		return Account{}, fmt.Errorf("build terminal login env for %s: %w", id, err)
	}

	probeCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	res, err := m.opts.QuotaProbe(probeCtx, id, env, args, true)
	if err != nil {
		if errors.Is(err, ErrQuotaAuth) {
			return Account{}, fmt.Errorf("未检测到 agy 登录，请先在终端完成登录: %w", err)
		}
		return Account{}, fmt.Errorf("probe terminal login account %s: %w", id, err)
	}
	if strings.TrimSpace(res.Email) == "" {
		return Account{}, errors.New("no email found for terminal login account")
	}

	return m.adoptTerminalLoginLocked(id, res)
}

func (m *Manager) refreshQuotaAfterLogin(id string) {
	m.lastRefreshMu.Lock()
	delete(m.lastRefresh, id)
	m.lastRefreshMu.Unlock()
	if m.autoQuota.Load() {
		go func() {
			if err := m.RefreshQuota(context.Background(), id); err != nil {
				log.Printf("agy: async quota refresh for %s: %v", id, err)
			}
		}()
	}
}

func (m *Manager) adoptTerminalLoginLocked(id string, res quota.Result) (Account, error) {
	email := strings.TrimSpace(res.Email)
	name := strings.TrimSpace(res.Name)

	m.mu.Lock()
	defer m.mu.Unlock()

	// 检查是否已有相同 email 的账号
	for i, acc := range m.index.Accounts {
		if acc.ID != SystemAccountID && acc.Email != "" && strings.EqualFold(acc.Email, email) {
			existingID := acc.ID
			if err := m.copyTerminalCredentials(id, existingID); err != nil {
				return Account{}, fmt.Errorf("copy credentials to existing account %s: %w", existingID, err)
			}

			// 清理临时目录。仅当临时 id 与既有账号不同时才删除，避免重复采纳同一
			// 临时账号（existingID == id）时把已生效账号自己的隔离目录删掉。
			if existingID != id {
				_ = os.RemoveAll(m.accountDir(id))
			}

			m.index.Accounts[i].Status = StatusActive
			m.index.Accounts[i].StatusReason = ""
			if name != "" && m.index.Accounts[i].Name == "" {
				m.index.Accounts[i].Name = name
			}
			m.applyQuotaResultLocked(i, res)
			if err := m.saveIndexLocked(); err != nil {
				return Account{}, err
			}
			return cloneAccount(m.index.Accounts[i]), nil
		}
	}

	// id 已被其他账号占用（例如误传 system 或既有账号 id）时拒绝，避免索引出现重复 id。
	if _, exists := m.findAccountLocked(id); exists {
		return Account{}, fmt.Errorf("account id %s already exists", id)
	}

	// 转换为正式账号条目
	devProfile := generateDeviceProfile()
	newAcc := Account{
		ID:            id,
		Email:         email,
		Name:          name,
		Label:         "",
		Status:        StatusActive,
		StatusReason:  "",
		On:            true,
		Order:         len(m.index.Accounts),
		Weight:        100,
		ProjectID:     "",
		Tier:          "",
		DeviceProfile: devProfile,
		Quota:         make(map[string]QuotaGroup),
		QuotaReadAt:   "",
		QuotaStale:    false,
		AddedAt:       m.opts.Now().UTC().Format(time.RFC3339),
	}

	m.index.Accounts = append(m.index.Accounts, newAcc)
	idx := len(m.index.Accounts) - 1
	m.applyQuotaResultLocked(idx, res)
	if err := m.saveIndexLocked(); err != nil {
		return Account{}, err
	}

	return cloneAccount(m.index.Accounts[idx]), nil
}

func (m *Manager) copyTerminalCredentials(srcID, dstID string) error {
	srcKeychain := filepath.Join(m.accountHomeDir(srcID), "Library", "Keychains", "account.keychain-db")
	dstKeychain := filepath.Join(m.accountHomeDir(dstID), "Library", "Keychains", "account.keychain-db")
	dstLoginLink := filepath.Join(filepath.Dir(dstKeychain), "login.keychain-db")

	hasKeychain := false
	keychainData, err := os.ReadFile(srcKeychain)
	if err == nil {
		hasKeychain = true
		if srcID != dstID {
			if err := os.MkdirAll(filepath.Dir(dstKeychain), dirPerm0700); err != nil {
				return fmt.Errorf("create keychain dir: %w", err)
			}
			if err := fsutil.WriteFileAtomic(dstKeychain, keychainData, filePerm0600); err != nil {
				return fmt.Errorf("write keychain file: %w", err)
			}
		}
		if err := ensureKeychainSymlink(dstKeychain, dstLoginLink); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read terminal keychain: %w", err)
	}

	hasToken, err := m.copyTerminalTokenFile(srcID, dstID)
	if err != nil {
		return err
	}

	if !hasKeychain && !hasToken {
		return fmt.Errorf("no credentials found for terminal login account %s", srcID)
	}
	return nil
}

func ensureKeychainSymlink(targetPath, linkPath string) error {
	base := filepath.Base(targetPath)
	if target, err := os.Readlink(linkPath); err == nil && target == base {
		return nil
	}
	if _, err := os.Lstat(linkPath); err == nil {
		if rerr := os.Remove(linkPath); rerr != nil {
			return fmt.Errorf("remove existing keychain symlink: %w", rerr)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("lstat keychain symlink: %w", err)
	}
	if err := os.Symlink(base, linkPath); err != nil {
		return fmt.Errorf("symlink keychain: %w", err)
	}
	return nil
}

func (m *Manager) copyTerminalTokenFile(srcID, dstID string) (bool, error) {
	if srcID == dstID {
		var hasToken bool
		err := m.withTokenLock(srcID, func(tokenPath string) error {
			_, statErr := os.Stat(tokenPath)
			if statErr == nil {
				hasToken = true
				return nil
			}
			if errors.Is(statErr, os.ErrNotExist) {
				return nil
			}
			return statErr
		})
		return hasToken, err
	}

	var tokenData []byte
	var hasToken bool
	if err := m.withTokenLock(srcID, func(tokenPath string) error {
		data, readErr := os.ReadFile(tokenPath)
		if errors.Is(readErr, os.ErrNotExist) {
			return nil
		}
		if readErr != nil {
			return readErr
		}
		tokenData = data
		hasToken = true
		return nil
	}); err != nil {
		return false, fmt.Errorf("read terminal token: %w", err)
	}
	if !hasToken {
		return false, nil
	}

	if err := m.withTokenLock(dstID, func(tokenPath string) error {
		if err := os.MkdirAll(filepath.Dir(tokenPath), dirPerm0700); err != nil {
			return err
		}
		return fsutil.WriteFileAtomic(tokenPath, tokenData, filePerm0600)
	}); err != nil {
		return false, fmt.Errorf("write token file: %w", err)
	}
	return true, nil
}
