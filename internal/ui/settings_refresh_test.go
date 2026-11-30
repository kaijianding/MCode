package mcodeui

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"mcode/internal/agentconf"
	"mcode/internal/testenv"
)

func TestSkillChangeResetsComposerSkillCache(t *testing.T) {
	testenv.TempHome(t)
	resetSkillCache()
	t.Cleanup(resetSkillCache)

	projectDir := t.TempDir()
	skillDir := filepath.Join(projectDir, ".agents", "skills", "demo-skill")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	skillPath := filepath.Join(skillDir, "SKILL.md")
	if err := os.WriteFile(skillPath, []byte("---\nname: demo-skill\ndescription: demo\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := newChatState(NewFakeClient())
	skills := waitSkillReady(t, s, projectDir)
	if len(skills) != 1 || skills[0].Name != "demo-skill" {
		t.Fatalf("预填充技能缓存失败，实际 %+v", skills)
	}

	skillCache.mu.Lock()
	_, cachedBefore := skillCache.entries[projectDir]
	skillCache.mu.Unlock()
	if !cachedBefore {
		t.Fatal("预期 skillCache 已包含当前项目缓存")
	}

	st := NewSettingsState(settingsTestDir(t), nil, nil)
	st.mu.Lock()
	st.agentConfProjectDir = projectDir
	sk := skills[0]
	st.skills = []agentconf.Skill{sk}
	st.mu.Unlock()

	applySkillEnabled(st, sk, false)

	st.mu.Lock()
	writeErr := st.agentConfWriteErr
	st.mu.Unlock()
	if writeErr != "" {
		t.Fatalf("applySkillEnabled 写盘失败：%s", writeErr)
	}

	skillCache.mu.Lock()
	entryCount := len(skillCache.entries)
	_, cachedAfter := skillCache.entries[projectDir]
	skillCache.mu.Unlock()
	if entryCount != 0 || cachedAfter {
		t.Fatalf("applySkillEnabled 后 skillCache 未失效：entries=%d cachedAfter=%v", entryCount, cachedAfter)
	}
}

func TestLoadAgentConfRescansAfterConcurrentChange(t *testing.T) {
	testenv.TempHome(t)
	origScanSkills, origScanMCP, origScanStaticAuth := scanSkills, scanMCP, scanStaticAuth
	t.Cleanup(func() {
		scanSkills = origScanSkills
		scanMCP = origScanMCP
		scanStaticAuth = origScanStaticAuth
	})

	projectDir := t.TempDir()
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	var scanCount atomic.Int32
	var mu sync.Mutex
	scannedDirs := make([]string, 0, 2)

	scanSkills = func(opts agentconf.Options) ([]agentconf.Skill, error) {
		mu.Lock()
		scannedDirs = append(scannedDirs, opts.ProjectDir)
		mu.Unlock()

		n := scanCount.Add(1)
		if n == 1 {
			close(firstStarted)
			select {
			case <-releaseFirst:
			case <-time.After(3 * time.Second):
			}
			return []agentconf.Skill{{Name: "first-skill"}}, nil
		}
		return []agentconf.Skill{{Name: "first-skill"}, {Name: "second-skill"}}, nil
	}
	scanMCP = func(agentconf.Options) ([]agentconf.MCPServer, error) { return nil, nil }
	scanStaticAuth = func(agentconf.Options) map[string]bool { return map[string]bool{} }

	st := NewSettingsState(settingsTestDir(t), nil, nil)
	st.loadAgentConf(projectDir)

	select {
	case <-firstStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("第一次扫描未启动")
	}

	// 首次扫描进行中再次触发扫描，应记录 agentConfReload 并在结束后补扫一次。
	st.loadAgentConf(projectDir)

	st.mu.Lock()
	reloadPending := st.agentConfReload
	st.mu.Unlock()
	if !reloadPending {
		t.Fatal("扫描进行中再次调用 loadAgentConf 应置位 agentConfReload")
	}

	close(releaseFirst)

	waitForAutoDormant(t, func() bool {
		st.mu.Lock()
		defer st.mu.Unlock()
		return scanCount.Load() == 2 && !st.agentConfLoading && !st.agentConfReload && len(st.skills) == 2
	})

	mu.Lock()
	dirs := append([]string(nil), scannedDirs...)
	mu.Unlock()
	if len(dirs) != 2 || dirs[0] != projectDir || dirs[1] != projectDir {
		t.Fatalf("补扫使用的项目目录不一致：%v", dirs)
	}
	st.mu.Lock()
	gotSkills := append([]agentconf.Skill(nil), st.skills...)
	st.mu.Unlock()
	if len(gotSkills) != 2 || gotSkills[1].Name != "second-skill" {
		t.Fatalf("第二次扫描结果未写入状态：%+v", gotSkills)
	}
}

func TestLoadAgentConfRescansWithRequestedProjectDir(t *testing.T) {
	testenv.TempHome(t)
	origScanSkills, origScanMCP, origScanStaticAuth := scanSkills, scanMCP, scanStaticAuth
	t.Cleanup(func() {
		scanSkills = origScanSkills
		scanMCP = origScanMCP
		scanStaticAuth = origScanStaticAuth
	})

	dirA := t.TempDir()
	dirB := t.TempDir()
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	var scanCount atomic.Int32
	var mu sync.Mutex
	scannedDirs := make([]string, 0, 2)

	scanSkills = func(opts agentconf.Options) ([]agentconf.Skill, error) {
		mu.Lock()
		scannedDirs = append(scannedDirs, opts.ProjectDir)
		mu.Unlock()

		if scanCount.Add(1) == 1 {
			close(firstStarted)
			select {
			case <-releaseFirst:
			case <-time.After(3 * time.Second):
			}
		}
		return nil, nil
	}
	scanMCP = func(agentconf.Options) ([]agentconf.MCPServer, error) { return nil, nil }
	scanStaticAuth = func(agentconf.Options) map[string]bool { return map[string]bool{} }

	st := NewSettingsState(settingsTestDir(t), nil, nil)
	st.loadAgentConf(dirA)

	select {
	case <-firstStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("第一次扫描未启动")
	}

	// 扫描进行中用另一个目录再次调用，结束后必须按该目录补扫。
	st.loadAgentConf(dirB)

	st.mu.Lock()
	reloadPending := st.agentConfReload
	reloadDir := st.agentConfReloadDir
	st.mu.Unlock()
	if !reloadPending || reloadDir != dirB {
		t.Fatalf("扫描进行中再次调用应记录补扫目录 %q，实际 reload=%v dir=%q", dirB, reloadPending, reloadDir)
	}

	close(releaseFirst)

	waitForAutoDormant(t, func() bool {
		st.mu.Lock()
		defer st.mu.Unlock()
		return scanCount.Load() == 2 && !st.agentConfLoading && !st.agentConfReload
	})

	mu.Lock()
	dirs := append([]string(nil), scannedDirs...)
	mu.Unlock()
	if len(dirs) != 2 || dirs[0] != dirA || dirs[1] != dirB {
		t.Fatalf("补扫使用的项目目录不一致：%v（期望 [%s %s]）", dirs, dirA, dirB)
	}
	st.mu.Lock()
	gotDir := st.agentConfProjectDir
	st.mu.Unlock()
	if gotDir != dirB {
		t.Fatalf("补扫完成后 agentConfProjectDir = %q，期望 %q", gotDir, dirB)
	}
}
