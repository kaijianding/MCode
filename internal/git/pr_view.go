package git

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"mcode/internal/locale"
	"mcode/internal/providers/loginenv"
)

// prCommandTimeout 是单次 gh/glab 调用的超时：托管平台接口偶尔很慢，
// 但界面不该一直卡在「正在读取」上。
const prCommandTimeout = 20 * time.Second

// prDefaultListLimit 是未指定条数时列出的 PR/MR 数量。
const prDefaultListLimit = 30

// 检查汇总状态：由 statusCheckRollup / head_pipeline 归并出的四种取值。
const (
	prChecksNone    = "none"
	prChecksSuccess = "success"
	prChecksFailure = "failure"
	prChecksPending = "pending"
)

// PR 列表视图与当前账号角色常量。
const (
	PRViewAll         = "all"
	PRViewMine        = "mine"
	PRViewReview      = "review"
	PRRoleMaintainer  = "maintainer"
	PRRoleContributor = "contributor"
)

// PRListQuery 描述 PR/MR 列表的查询条件。
// 零值查询对应全部开放的 PR/MR（all + open + 默认条数）。
type PRListQuery struct {
	View  string // all / mine / review，为空视为 all
	State string // open / merged / closed，为空视为 open
	Limit int    // <=0 时使用默认条数
}

// PRSummary 是 PR/MR 列表里的一条摘要。
type PRSummary struct {
	Number         int       // 编号（GitLab 为 iid）
	Title          string    // 标题
	State          string    // 归一化后的状态：open / closed / merged / locked
	IsDraft        bool      // 是否草稿
	Author         string    // 作者登录名
	HeadBranch     string    // 源分支
	BaseBranch     string    // 目标分支
	URL            string    // 网页地址
	UpdatedAt      time.Time // 最后更新时间（解析不到时为零值）
	ReviewDecision string    // 评审结论：APPROVED / CHANGES_REQUESTED / REVIEW_REQUIRED，未知为空
	ChecksState    string    // CI 汇总：success / failure / pending / none
	Labels         []string  // 标签名
}

// PRCheck 是一条 CI 检查及其汇总后的状态（success / failure / pending）。
// URL 是检查详情或日志的网页地址，没有时为空。
type PRCheck struct {
	Name  string
	State string
	URL   string
}

// PRComment 是 PR/MR 下的一条评论。
type PRComment struct {
	Author    string
	Body      string
	CreatedAt time.Time
}

// PRDetail 是 PR/MR 详情：摘要之外还有正文、增删行数与检查、评论。
type PRDetail struct {
	PRSummary
	Mergeable    string // MERGEABLE / CONFLICTING / UNKNOWN，未知为空
	CrossRepo    bool   // 源分支来自 fork（跨仓库 PR/MR）
	Body         string
	Additions    int
	Deletions    int
	ChangedFiles int
	Checks       []PRCheck
	Comments     []PRComment
}

// ghPRListFields 是 gh pr list --json 请求的字段，详情在这些字段之上再加正文、行数与评论。
const ghPRListFields = "number,title,state,isDraft,author,headRefName,baseRefName,url,updatedAt,reviewDecision,statusCheckRollup,labels"

// ghPRViewFields 是 gh pr view --json 请求的字段。
const ghPRViewFields = ghPRListFields + ",body,additions,deletions,changedFiles,comments,mergeable,mergeStateStatus,isCrossRepository"

// PRList 按视图、状态与条数列出仓库的 PR/MR；零值查询等价于全部开放的 PR/MR（默认 30 条）。
// GitHub 走 gh pr list，GitLab 走 glab mr list -F json（该命令不接受条数参数，结果在这里截断）。
// 没有远端、平台不支持、CLI 缺失或未登录时返回中文错误。
func (r *Runner) PRList(ctx context.Context, root string, q PRListQuery) ([]PRSummary, error) {
	forge, err := r.prForge(ctx, root)
	if err != nil {
		return nil, err
	}
	args, err := prListArgs(forge, q)
	if err != nil {
		return nil, err
	}
	limit := q.Limit
	if limit <= 0 {
		limit = prDefaultListLimit
	}
	callCtx, cancel := context.WithTimeout(ctx, prCommandTimeout)
	defer cancel()

	switch forge {
	case ForgeGitHub:
		out, err := runForgeCLI(callCtx, root, "gh", args...)
		if err != nil {
			return nil, forgeCLIError("gh", locale.T("coreGitActionLoadPRList"), out, err)
		}
		return parseGHPRList(out)
	case ForgeGitLab:
		out, err := runForgeCLI(callCtx, root, "glab", args...)
		if err != nil {
			return nil, forgeCLIError("glab", locale.T("coreGitActionLoadMRList"), out, err)
		}
		items, err := parseGLabMRList(out)
		if err != nil {
			return nil, err
		}
		if len(items) > limit {
			items = items[:limit]
		}
		return items, nil
	default:
		return nil, ErrForgeUnsupported
	}
}

// prListArgs 构造按视图与状态查询 PR/MR 列表的 gh/glab 参数（不含可执行文件名）。
func prListArgs(forge Forge, q PRListQuery) ([]string, error) {
	view := q.View
	switch view {
	case "", PRViewAll:
		view = PRViewAll
	case PRViewMine, PRViewReview:
	default:
		return nil, errors.New(locale.T("coreGitUnsupportedPRView", "view", view))
	}
	state := q.State
	switch state {
	case "", "open":
		state = "open"
	case "merged", "closed":
	default:
		return nil, errors.New(locale.T("coreGitUnsupportedPRState", "state", state))
	}
	limit := q.Limit
	if limit <= 0 {
		limit = prDefaultListLimit
	}

	switch forge {
	case ForgeGitHub:
		args := []string{
			"pr", "list",
			"--state", state,
			"--limit", strconv.Itoa(limit),
			"--json", ghPRListFields,
		}
		switch view {
		case PRViewMine:
			args = append(args, "--author", "@me")
		case PRViewReview:
			args = append(args, "--search", "review-requested:@me draft:false")
		}
		return args, nil
	case ForgeGitLab:
		args := []string{"mr", "list", "-F", "json"}
		switch state {
		case "merged":
			args = append(args, "--merged")
		case "closed":
			args = append(args, "--closed")
		}
		switch view {
		case PRViewMine:
			args = append(args, "--author=@me")
		case PRViewReview:
			args = append(args, "--reviewer=@me", "--not-draft")
		}
		return args, nil
	default:
		return nil, ErrForgeUnsupported
	}
}

// PRViewerRole 查询当前登录账号在仓库中的角色（maintainer 或 contributor）。
// GitHub 通过 gh repo view 的 viewerPermission 判断，GitLab 通过 glab api projects/:id 判断。
func (r *Runner) PRViewerRole(ctx context.Context, root string) (string, error) {
	forge, err := r.prForge(ctx, root)
	if err != nil {
		return "", err
	}
	callCtx, cancel := context.WithTimeout(ctx, prCommandTimeout)
	defer cancel()

	switch forge {
	case ForgeGitHub:
		out, err := runForgeCLI(callCtx, root, "gh", "repo", "view", "--json", "viewerPermission")
		if err != nil {
			return "", forgeCLIError("gh", locale.T("coreGitActionReadRepoPerm"), out, err)
		}
		return parseGHViewerRole(out)
	case ForgeGitLab:
		out, err := runForgeCLI(callCtx, root, "glab", "api", "projects/:id")
		if err != nil {
			return "", forgeCLIError("glab", locale.T("coreGitActionReadProjPerm"), out, err)
		}
		return parseGLabViewerRole(out)
	default:
		return "", ErrForgeUnsupported
	}
}

// parseGHViewerRole 解析 gh repo view --json viewerPermission 的输出并映射为角色常量。
func parseGHViewerRole(out []byte) (string, error) {
	var doc struct {
		ViewerPermission *string `json:"viewerPermission"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		return "", fmt.Errorf("%s: %w", locale.T("coreGitParseGhRepoPermFailed"), err)
	}
	if doc.ViewerPermission == nil || strings.TrimSpace(*doc.ViewerPermission) == "" {
		return "", errors.New(locale.T("coreGitParseGhRepoPermMissing"))
	}
	switch strings.ToUpper(strings.TrimSpace(*doc.ViewerPermission)) {
	case "WRITE", "MAINTAIN", "ADMIN":
		return PRRoleMaintainer, nil
	default:
		return PRRoleContributor, nil
	}
}

// parseGLabViewerRole 解析 glab api projects/:id 的输出，取项目与分组访问级别较大值映射为角色常量。
func parseGLabViewerRole(out []byte) (string, error) {
	var doc struct {
		Permissions *struct {
			ProjectAccess *struct {
				AccessLevel *int `json:"access_level"`
			} `json:"project_access"`
			GroupAccess *struct {
				AccessLevel *int `json:"access_level"`
			} `json:"group_access"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		return "", fmt.Errorf("%s: %w", locale.T("coreGitParseGlabProjPermFailed"), err)
	}
	if doc.Permissions == nil {
		return "", errors.New(locale.T("coreGitParseGlabProjPermMissing"))
	}
	maxLevel := 0
	if doc.Permissions.ProjectAccess != nil && doc.Permissions.ProjectAccess.AccessLevel != nil {
		maxLevel = *doc.Permissions.ProjectAccess.AccessLevel
	}
	if doc.Permissions.GroupAccess != nil && doc.Permissions.GroupAccess.AccessLevel != nil {
		if *doc.Permissions.GroupAccess.AccessLevel > maxLevel {
			maxLevel = *doc.Permissions.GroupAccess.AccessLevel
		}
	}
	if maxLevel >= 30 {
		return PRRoleMaintainer, nil
	}
	return PRRoleContributor, nil
}

// PRForBranch 查询 head 分支为 branch 的最近一条 PR/MR（任意状态，含已合并）。
// branch 为空或没有匹配结果时返回 (nil, nil)。
func (r *Runner) PRForBranch(ctx context.Context, root, branch string) (*PRSummary, error) {
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return nil, nil
	}
	forge, err := r.prForge(ctx, root)
	if err != nil {
		return nil, err
	}
	args, err := prForBranchArgs(forge, branch)
	if err != nil {
		return nil, err
	}
	callCtx, cancel := context.WithTimeout(ctx, prCommandTimeout)
	defer cancel()

	switch forge {
	case ForgeGitHub:
		out, err := runForgeCLI(callCtx, root, "gh", args...)
		if err != nil {
			return nil, forgeCLIError("gh", locale.T("coreGitActionQueryBranchPR"), out, err)
		}
		items, err := parseGHPRList(out)
		if err != nil {
			return nil, err
		}
		return firstPRSummary(items), nil
	case ForgeGitLab:
		out, err := runForgeCLI(callCtx, root, "glab", args...)
		if err != nil {
			return nil, forgeCLIError("glab", locale.T("coreGitActionQueryBranchMR"), out, err)
		}
		items, err := parseGLabMRList(out)
		if err != nil {
			return nil, err
		}
		return firstPRSummary(items), nil
	default:
		return nil, ErrForgeUnsupported
	}
}

// prForBranchArgs 构造按源分支查询 PR/MR 列表（含已关闭与已合并）的 gh/glab 参数。
func prForBranchArgs(forge Forge, branch string) ([]string, error) {
	switch forge {
	case ForgeGitHub:
		return []string{
			"pr", "list",
			"--head", branch,
			"--state", "all",
			"--limit", "1",
			"--json", ghPRListFields,
		}, nil
	case ForgeGitLab:
		return []string{
			"mr", "list",
			"--source-branch", branch,
			"--all",
			"-F", "json",
		}, nil
	default:
		return nil, ErrForgeUnsupported
	}
}

// firstPRSummary 返回解析结果的第一条摘要指针；空切片返回 nil。
func firstPRSummary(items []PRSummary) *PRSummary {
	if len(items) == 0 {
		return nil
	}
	first := items[0]
	return &first
}

// PRDetail 读取单条 PR/MR 的详情；number 必须是正整数。
func (r *Runner) PRDetail(ctx context.Context, root string, number int) (PRDetail, error) {
	if number <= 0 {
		return PRDetail{}, errors.New(locale.T("coreGitInvalidPRNumber", "number", number))
	}
	forge, err := r.prForge(ctx, root)
	if err != nil {
		return PRDetail{}, err
	}
	callCtx, cancel := context.WithTimeout(ctx, prCommandTimeout)
	defer cancel()

	ref := strconv.Itoa(number)
	switch forge {
	case ForgeGitHub:
		out, err := runForgeCLI(callCtx, root, "gh", "pr", "view", ref, "--json", ghPRViewFields)
		if err != nil {
			return PRDetail{}, forgeCLIError("gh", locale.T("coreGitActionLoadPRDetail"), out, err)
		}
		return parseGHPRDetail(out)
	case ForgeGitLab:
		out, err := runForgeCLI(callCtx, root, "glab", "mr", "view", ref, "-F", "json")
		if err != nil {
			return PRDetail{}, forgeCLIError("glab", locale.T("coreGitActionLoadMRDetail"), out, err)
		}
		return parseGLabMRDetail(out)
	default:
		return PRDetail{}, ErrForgeUnsupported
	}
}

// prForge 读取 origin 远端并识别托管平台；没有远端或平台未知时返回中文错误。
func (r *Runner) prForge(ctx context.Context, root string) (Forge, error) {
	if r == nil {
		return ForgeUnknown, errors.New("git runner is nil")
	}
	remoteURL, err := r.RemoteURL(ctx, root)
	if err != nil || strings.TrimSpace(remoteURL) == "" {
		return ForgeUnknown, errors.New(locale.T("coreGitNoOriginRemote"))
	}
	forge := DetectForge(remoteURL)
	if forge == ForgeUnknown {
		return ForgeUnknown, errors.New(locale.T("coreGitUnsupportedForgeURL", "url", strings.TrimSpace(remoteURL)))
	}
	return forge, nil
}

// runForgeCLI 执行 gh/glab 并返回合并后的输出；CLI 未安装时直接返回中文错误。
func runForgeCLI(ctx context.Context, dir, tool string, args ...string) ([]byte, error) {
	if err := ensureForgeCLI(tool); err != nil {
		return nil, err
	}
	return defaultCommandExecutor(ctx, dir, tool, args...)
}

// ensureForgeCLI 检查 gh/glab 是否已安装（按登录 Shell 的 PATH 查找）。
func ensureForgeCLI(tool string) error {
	if _, err := loginenv.LookPath(tool); err == nil {
		return nil
	}
	switch tool {
	case "gh":
		return errors.New(locale.T("coreGitGhCLINotInstalled"))
	case "glab":
		return errors.New(locale.T("coreGitGlabCLINotInstalled"))
	}
	return errors.New(locale.T("coreGitToolNotInstalled", "tool", tool))
}

// forgeCLIError 把 gh/glab 的失败输出翻译成中文提示，其余情况保留原始输出摘要。
func forgeCLIError(tool, action string, out []byte, err error) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return errors.New(locale.T("coreGitForgeTimeout", "action", action))
	}
	text := strings.ToLower(string(out))
	switch {
	case strings.Contains(text, "auth login"), strings.Contains(text, "not logged in"),
		strings.Contains(text, "authentication required"), strings.Contains(text, "no oauth token"):
		return errors.New(locale.T("coreGitForgeNotLoggedIn", "tool", tool))
	case strings.Contains(text, "no such host"), strings.Contains(text, "could not resolve host"),
		strings.Contains(text, "connection refused"), strings.Contains(text, "network is unreachable"):
		return errors.New(locale.T("coreGitForgeNetworkError", "action", action, "detail", outputSummary(out)))
	case strings.Contains(text, "no git remotes"), strings.Contains(text, "not a git repository"):
		return errors.New(locale.T("coreGitNotValidRepoOrNoRemote"))
	}
	detail := outputSummary(out)
	if detail == "" {
		return fmt.Errorf("%s: %w", locale.T("coreGitForgeActionFailed", "action", action), err)
	}
	return fmt.Errorf("%s: %w: %s", locale.T("coreGitForgeActionFailed", "action", action), err, detail)
}

// ghAuthor 是 gh 输出里的作者对象。
type ghAuthor struct {
	Login string `json:"login"`
}

// ghLabel 是 gh 输出里的标签对象。
type ghLabel struct {
	Name string `json:"name"`
}

// ghCheck 是一条 statusCheckRollup 条目：CheckRun 用 name/status/conclusion，
// StatusContext 用 context/state，两者靠 __typename 区分。
type ghCheck struct {
	TypeName   string `json:"__typename"`
	Name       string `json:"name"`
	Context    string `json:"context"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	State      string `json:"state"`
	DetailsURL string `json:"detailsUrl"`
	TargetURL  string `json:"targetUrl"`
}

// ghComment 是 gh 输出里的一条评论。
type ghComment struct {
	Author    ghAuthor `json:"author"`
	Body      string   `json:"body"`
	CreatedAt string   `json:"createdAt"`
}

// ghPR 是 gh 输出的 PR 主体；列表与详情共用，详情多带正文、行数与评论字段。
type ghPR struct {
	Number            int         `json:"number"`
	Title             string      `json:"title"`
	State             string      `json:"state"`
	IsDraft           bool        `json:"isDraft"`
	Author            ghAuthor    `json:"author"`
	HeadRefName       string      `json:"headRefName"`
	BaseRefName       string      `json:"baseRefName"`
	URL               string      `json:"url"`
	UpdatedAt         string      `json:"updatedAt"`
	ReviewDecision    string      `json:"reviewDecision"`
	StatusCheckRollup []ghCheck   `json:"statusCheckRollup"`
	Labels            []ghLabel   `json:"labels"`
	Body              string      `json:"body"`
	Additions         int         `json:"additions"`
	Deletions         int         `json:"deletions"`
	ChangedFiles      int         `json:"changedFiles"`
	Mergeable         string      `json:"mergeable"`
	MergeStateStatus  string      `json:"mergeStateStatus"`
	IsCrossRepository bool        `json:"isCrossRepository"`
	Comments          []ghComment `json:"comments"`
}

// summary 把 gh 的 PR 主体折算成摘要。
func (p ghPR) summary() PRSummary {
	return PRSummary{
		Number:         p.Number,
		Title:          strings.TrimSpace(p.Title),
		State:          normalizePRState(p.State),
		IsDraft:        p.IsDraft,
		Author:         strings.TrimSpace(p.Author.Login),
		HeadBranch:     strings.TrimSpace(p.HeadRefName),
		BaseBranch:     strings.TrimSpace(p.BaseRefName),
		URL:            strings.TrimSpace(p.URL),
		UpdatedAt:      parseForgeTime(p.UpdatedAt),
		ReviewDecision: strings.TrimSpace(p.ReviewDecision),
		ChecksState:    summarizeCheckStates(ghCheckStates(p.StatusCheckRollup)),
		Labels:         ghLabelNames(p.Labels),
	}
}

// ghLabelNames 提取 gh 标签名列表，去掉空白并跳过空项。
func ghLabelNames(labels []ghLabel) []string {
	if len(labels) == 0 {
		return nil
	}
	raw := make([]string, len(labels))
	for i, l := range labels {
		raw[i] = l.Name
	}
	return normalizePRLabels(raw)
}

// normalizePRLabels 去掉每个标签首尾空白并跳过空项；结果为空时返回 nil。
func normalizePRLabels(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, s := range raw {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// parseGHPRList 解析 gh pr list --json 的输出。
func parseGHPRList(out []byte) ([]PRSummary, error) {
	var items []ghPR
	if err := json.Unmarshal(out, &items); err != nil {
		return nil, fmt.Errorf("%s: %w", locale.T("coreGitParseGhPRListFailed"), err)
	}
	summaries := make([]PRSummary, 0, len(items))
	for _, item := range items {
		summaries = append(summaries, item.summary())
	}
	return summaries, nil
}

// parseGHPRDetail 解析 gh pr view --json 的输出。
func parseGHPRDetail(out []byte) (PRDetail, error) {
	var item ghPR
	if err := json.Unmarshal(out, &item); err != nil {
		return PRDetail{}, fmt.Errorf("%s: %w", locale.T("coreGitParseGhPRViewFailed"), err)
	}
	mergeable := strings.ToUpper(item.Mergeable)
	if strings.EqualFold(item.MergeStateStatus, "DIRTY") {
		mergeable = "CONFLICTING"
	}
	return PRDetail{
		Mergeable:    mergeable,
		CrossRepo:    item.IsCrossRepository,
		PRSummary:    item.summary(),
		Body:         strings.TrimSpace(item.Body),
		Additions:    item.Additions,
		Deletions:    item.Deletions,
		ChangedFiles: item.ChangedFiles,
		Checks:       ghChecks(item.StatusCheckRollup),
		Comments:     ghComments(item.Comments),
	}, nil
}

// ghCheckStates 返回每条检查归一化后的状态，交给 summarizeCheckStates 汇总。
func ghCheckStates(checks []ghCheck) []string {
	if len(checks) == 0 {
		return nil
	}
	states := make([]string, 0, len(checks))
	for _, check := range checks {
		states = append(states, normalizeGHCheckState(check))
	}
	return states
}

// ghChecks 返回逐项检查的名称、归一化状态与详情链接，名称优先取 CheckRun 的 name，
// 其次 StatusContext 的 context；链接优先取 CheckRun 的 detailsUrl，其次 StatusContext 的 targetUrl。
func ghChecks(checks []ghCheck) []PRCheck {
	if len(checks) == 0 {
		return nil
	}
	items := make([]PRCheck, 0, len(checks))
	for _, check := range checks {
		name := strings.TrimSpace(check.Name)
		if name == "" {
			name = strings.TrimSpace(check.Context)
		}
		state := normalizeGHCheckState(check)
		if state == "" {
			state = prChecksPending
		}
		url := strings.TrimSpace(check.DetailsURL)
		if url == "" {
			url = strings.TrimSpace(check.TargetURL)
		}
		items = append(items, PRCheck{Name: name, State: state, URL: url})
	}
	return items
}

// normalizeGHCheckState 把一条检查的原始字段归一化成 success / failure / pending，
// 无法判断时返回空字符串（汇总时按「进行中」处理）。
func normalizeGHCheckState(check ghCheck) string {
	if strings.EqualFold(check.TypeName, "StatusContext") || (check.State != "" && check.Conclusion == "") {
		switch strings.ToUpper(strings.TrimSpace(check.State)) {
		case "SUCCESS":
			return prChecksSuccess
		case "PENDING", "EXPECTED":
			return prChecksPending
		case "FAILURE", "ERROR":
			return prChecksFailure
		}
		return ""
	}
	// CheckRun：未完成即进行中，完成后看 conclusion。
	if !strings.EqualFold(strings.TrimSpace(check.Status), "COMPLETED") {
		return prChecksPending
	}
	switch strings.ToUpper(strings.TrimSpace(check.Conclusion)) {
	case "SUCCESS", "NEUTRAL", "SKIPPED":
		return prChecksSuccess
	case "FAILURE", "TIMED_OUT", "CANCELLED", "ACTION_REQUIRED", "STARTUP_FAILURE", "STALE":
		return prChecksFailure
	}
	return ""
}

// summarizeCheckStates 把各条检查的状态汇总成 success / failure / pending / none：
// 任意一条失败即失败，其次任意一条（含未知）未完成即进行中，否则通过；没有检查时是 none。
// 纯函数，便于单测。
func summarizeCheckStates(states []string) string {
	if len(states) == 0 {
		return prChecksNone
	}
	pending := false
	success := false
	for _, state := range states {
		switch strings.ToLower(strings.TrimSpace(state)) {
		case prChecksFailure:
			return prChecksFailure
		case prChecksSuccess:
			success = true
		default:
			pending = true
		}
	}
	if pending {
		return prChecksPending
	}
	if success {
		return prChecksSuccess
	}
	return prChecksPending
}

// ghComments 把 gh 的评论折算成评论列表，跳过空正文。
func ghComments(comments []ghComment) []PRComment {
	if len(comments) == 0 {
		return nil
	}
	items := make([]PRComment, 0, len(comments))
	for _, comment := range comments {
		body := strings.TrimSpace(comment.Body)
		if body == "" {
			continue
		}
		items = append(items, PRComment{
			Author:    strings.TrimSpace(comment.Author.Login),
			Body:      body,
			CreatedAt: parseForgeTime(comment.CreatedAt),
		})
	}
	return items
}

// glabAuthor 是 glab 输出里的作者对象。
type glabAuthor struct {
	Username string `json:"username"`
	Name     string `json:"name"`
}

// glabPipeline 是 glab 输出里的流水线对象，只用到状态。
type glabPipeline struct {
	Status string `json:"status"`
}

// glabMR 是 glab 输出的 MR 主体；列表与详情共用，详情多带 description。
type glabMR struct {
	IID             int           `json:"iid"`
	Number          int           `json:"number"`
	Title           string        `json:"title"`
	State           string        `json:"state"`
	Draft           bool          `json:"draft"`
	WorkInProgress  bool          `json:"work_in_progress"`
	Author          glabAuthor    `json:"author"`
	SourceBranch    string        `json:"source_branch"`
	TargetBranch    string        `json:"target_branch"`
	WebURL          string        `json:"web_url"`
	UpdatedAt       string        `json:"updated_at"`
	Description     string        `json:"description"`
	SourceProjectID int           `json:"source_project_id"`
	TargetProjectID int           `json:"target_project_id"`
	HasConflicts    *bool         `json:"has_conflicts"`
	MergeStatus     string        `json:"merge_status"`
	HeadPipeline    *glabPipeline `json:"head_pipeline"`
	Labels          []string      `json:"labels"`
}

// summary 把 glab 的 MR 主体折算成摘要；glab 没有评审结论字段，留空。
func (m glabMR) summary() PRSummary {
	number := m.IID
	if number == 0 {
		number = m.Number
	}
	author := strings.TrimSpace(m.Author.Username)
	if author == "" {
		author = strings.TrimSpace(m.Author.Name)
	}
	checks := prChecksNone
	if m.HeadPipeline != nil {
		checks = normalizeGLabPipelineState(m.HeadPipeline.Status)
	}
	return PRSummary{
		Number:         number,
		Title:          strings.TrimSpace(m.Title),
		State:          normalizePRState(m.State),
		IsDraft:        m.Draft || m.WorkInProgress,
		Author:         author,
		HeadBranch:     strings.TrimSpace(m.SourceBranch),
		BaseBranch:     strings.TrimSpace(m.TargetBranch),
		URL:            strings.TrimSpace(m.WebURL),
		UpdatedAt:      parseForgeTime(m.UpdatedAt),
		ReviewDecision: "",
		ChecksState:    checks,
		Labels:         normalizePRLabels(m.Labels),
	}
}

// parseGLabMRList 解析 glab mr list -F json 的输出。
func parseGLabMRList(out []byte) ([]PRSummary, error) {
	var items []glabMR
	if err := json.Unmarshal(out, &items); err != nil {
		return nil, fmt.Errorf("%s: %w", locale.T("coreGitParseGlabMRListFailed"), err)
	}
	summaries := make([]PRSummary, 0, len(items))
	for _, item := range items {
		summaries = append(summaries, item.summary())
	}
	return summaries, nil
}

// parseGLabMRDetail 解析 glab mr view -F json 的输出。
// glab 不提供增删行数、逐项检查与评论，这些字段留空（不报错）。
func parseGLabMRDetail(out []byte) (PRDetail, error) {
	var item glabMR
	if err := json.Unmarshal(out, &item); err != nil {
		return PRDetail{}, fmt.Errorf("%s: %w", locale.T("coreGitParseGlabMRViewFailed"), err)
	}
	mergeable := ""
	switch strings.ToLower(item.MergeStatus) {
	case "can_be_merged":
		mergeable = "MERGEABLE"
	case "cannot_be_merged":
		mergeable = "CONFLICTING"
	case "":
	default:
		mergeable = "UNKNOWN"
	}
	if item.HasConflicts != nil {
		if *item.HasConflicts {
			mergeable = "CONFLICTING"
		} else if mergeable == "" {
			mergeable = "MERGEABLE"
		}
	}
	return PRDetail{
		Mergeable: mergeable,
		CrossRepo: item.SourceProjectID != 0 && item.TargetProjectID != 0 && item.SourceProjectID != item.TargetProjectID,
		PRSummary: item.summary(),
		Body:      strings.TrimSpace(item.Description),
	}, nil
}

// normalizeGLabPipelineState 把 GitLab 流水线状态归一化成 success / failure / pending / none。
func normalizeGLabPipelineState(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "":
		return prChecksNone
	case "success", "passed":
		return prChecksSuccess
	case "failed", "canceled", "cancelled":
		return prChecksFailure
	default:
		// created / waiting_for_resource / preparing / pending / running / manual / skipped 都算未完成
		return prChecksPending
	}
}

// normalizePRState 把各平台的状态归一化成 open / closed / merged / locked，未知时返回小写原文。
func normalizePRState(state string) string {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "open", "opened":
		return "open"
	case "merged":
		return "merged"
	case "closed":
		return "closed"
	case "locked":
		return "locked"
	default:
		return strings.ToLower(strings.TrimSpace(state))
	}
}

// parseForgeTime 解析 gh/glab 输出里的时间，解析不出来时返回零值（调用方按「无时间」处理）。
func parseForgeTime(raw string) time.Time {
	text := strings.TrimSpace(raw)
	if text == "" {
		return time.Time{}
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999 -0700 MST",
		"2006-01-02 15:04:05 -0700 MST",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
	} {
		if t, err := time.Parse(layout, text); err == nil {
			return t
		}
	}
	return time.Time{}
}
