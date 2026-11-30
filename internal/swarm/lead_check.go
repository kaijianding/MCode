package swarm

import (
	"context"
	"strings"

	"mcode/internal/reviewcheck"
)

// LeadCheckCommand 读取主会话所在项目配置中的合并后检查命令（LeadCheckCommand），
// 去掉首尾空白后返回；workDir 为空或读取配置出错时返回空字符串。
func (m *Manager) LeadCheckCommand(ctx context.Context, leadThreadID, workDir string) string {
	if m == nil || strings.TrimSpace(workDir) == "" {
		return ""
	}
	if ctx == nil {
		ctx = context.Background()
	}
	rt := m.reviewProjectRuntime(ctx, leadThreadID, workDir)
	if strings.TrimSpace(rt.projectDir) == "" {
		return ""
	}
	var (
		cfg reviewcheck.ProjectConfig
		err error
	)
	if m.opts.ReviewProjectConfig != nil {
		cfg, err = m.opts.ReviewProjectConfig(rt.dataDir, rt.projectDir)
	} else {
		cfg, err = reviewcheck.LoadProjectConfig(rt.dataDir, rt.projectDir)
	}
	if err != nil {
		return ""
	}
	return strings.TrimSpace(cfg.LeadCheckCommand)
}
