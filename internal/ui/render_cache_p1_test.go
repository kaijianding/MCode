package mcodeui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"mcode/internal/testenv"
)

func TestRenderCacheP1AttachNoSyncReadDirAndHitbox(t *testing.T) {
	testenv.TempHome(t)

	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "b.txt"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := newChatState(NewFakeClient())
	t.Cleanup(s.close)

	// 文件夹直接作为单个路径附件添加，不再递归扫描目录。
	s.addAttachmentFiles([]string{tmpDir})
	waitAttachmentFiles(t, s, 1, "")
	s.mu.Lock()
	gotDir := s.attachments[0]
	s.mu.Unlock()
	if !gotDir.ByPath || gotDir.SourcePath != tmpDir || gotDir.MimeType != directoryMimeType {
		t.Fatalf("expected folder path attachment, got %+v", gotDir)
	}

	// 验证附件删除与重试按钮热区尺寸均升级到 ControlSM 及以上（inline 与 overlay 两种形态）。
	s.mu.Lock()
	s.attachments = []composerAttachment{
		{
			LocalID:   "fail-file",
			Name:      "fail.txt",
			MimeType:  "text/plain",
			Size:      12,
			Err:       "上传失败",
			RetryData: []byte("hello"),
		},
		{
			LocalID:   "fail-img",
			Name:      "fail.png",
			MimeType:  "image/png",
			Size:      12,
			Err:       "上传失败",
			RetryData: []byte{0x89, 'P', 'N', 'G'},
		},
	}
	s.mu.Unlock()

	tt := composerTester(s)
	for _, label := range []string{
		"删除附件 fail.txt",
		"重试上传 fail.txt",
		"删除附件 fail.png",
		"重试上传 fail.png",
	} {
		waitFor(t, tt, func() bool {
			_, ok := tt.Find(label)
			return ok
		})
		rect, ok := tt.Find(label)
		if !ok {
			t.Fatalf("button %q not found", label)
		}
		if rect.W < ControlSM || rect.H < ControlSM {
			t.Fatalf("button %q hitbox (%vx%v) smaller than ControlSM (%v)", label, rect.W, rect.H, ControlSM)
		}
	}
}

func TestRenderCacheP1SortCacheInvalidatesOnChange(t *testing.T) {
	now := time.Now()

	// 1. 归档分组排序缓存
	clearArchiveGroupCache()
	t.Cleanup(clearArchiveGroupCache)
	projects := map[string]string{"p1": "Alpha", "p2": "Beta"}
	threads := []Thread{
		{ID: "th-1", ProjectID: "p1", Title: "旧会话", UpdatedAt: now.Add(-2 * time.Hour)},
		{ID: "th-2", ProjectID: "p1", Title: "新会话", UpdatedAt: now.Add(-time.Hour)},
	}
	g1 := archiveGroupByProject(threads, projects)
	g2 := archiveGroupByProject(threads, projects)
	archiveGroupCacheMu.Lock()
	archSorts := archiveGroupCacheSortCount
	archiveGroupCacheMu.Unlock()
	if archSorts != 1 || len(g1) != 1 || len(g2) != 1 || &g1[0] != &g2[0] {
		t.Fatalf("archive sort cache did not reuse output: sorts=%d", archSorts)
	}
	if g2[0].threads[0].ID != "th-2" {
		t.Fatalf("unexpected initial archive order: %+v", g2[0].threads)
	}
	threads[0].UpdatedAt = now // 修改旧会话时间戳使其跃居首位
	g3 := archiveGroupByProject(threads, projects)
	archiveGroupCacheMu.Lock()
	archSorts = archiveGroupCacheSortCount
	archiveGroupCacheMu.Unlock()
	if archSorts != 2 || g3[0].threads[0].ID != "th-1" {
		t.Fatalf("archive sort cache did not invalidate on update: sorts=%d first=%s", archSorts, g3[0].threads[0].ID)
	}
	threads = append(threads, Thread{ID: "th-3", ProjectID: "p2", Title: "新增组", UpdatedAt: now})
	g4 := archiveGroupByProject(threads, projects)
	if len(g4) != 2 || g4[1].name != "Beta" {
		t.Fatalf("archive sort cache did not invalidate on append: %+v", g4)
	}

	// 2. 自动化列表排序缓存
	clearAutomationFilterCache()
	t.Cleanup(clearAutomationFilterCache)
	autos := []Automation{
		{ID: "a1", Name: "B", Enabled: true, NextRunAt: now.Add(2 * time.Hour)},
		{ID: "a2", Name: "A", Enabled: true, NextRunAt: now.Add(time.Hour)},
	}
	f1 := filterAutomations(autos, "")
	f2 := filterAutomations(autos, "")
	automationFilterCacheMu.Lock()
	autoSorts := automationFilterCacheSortCount
	automationFilterCacheMu.Unlock()
	if autoSorts != 1 || len(f1) != 2 || len(f2) != 2 || &f1[0] != &f2[0] || f2[0].ID != "a2" {
		t.Fatalf("automation sort cache did not reuse output: sorts=%d first=%s", autoSorts, f2[0].ID)
	}
	autos[0].NextRunAt = now.Add(10 * time.Minute)
	f3 := filterAutomations(autos, "")
	automationFilterCacheMu.Lock()
	autoSorts = automationFilterCacheSortCount
	automationFilterCacheMu.Unlock()
	if autoSorts != 2 || f3[0].ID != "a1" {
		t.Fatalf("automation sort cache did not invalidate on update: sorts=%d first=%s", autoSorts, f3[0].ID)
	}

	// 3. 看板列表分组排序缓存
	clearKanbanListGroupsCache()
	t.Cleanup(clearKanbanListGroupsCache)
	tasks := []KanbanTask{
		{ID: "k1", Title: "旧任务", Status: "todo", UpdatedAt: now.Add(-2 * time.Hour)},
		{ID: "k2", Title: "新任务", Status: "todo", UpdatedAt: now.Add(-time.Hour)},
	}
	k1 := kanbanListGroups(tasks)
	k2 := kanbanListGroups(tasks)
	kanbanListGroupsCacheMu.Lock()
	kanbanSorts := kanbanListGroupsCacheSortCount
	kanbanListGroupsCacheMu.Unlock()
	if kanbanSorts != 1 || len(k1) != 1 || len(k2) != 1 || &k1[0] != &k2[0] || k2[0].tasks[0].ID != "k2" {
		t.Fatalf("kanban sort cache did not reuse output: sorts=%d", kanbanSorts)
	}
	tasks[0].UpdatedAt = now
	k3 := kanbanListGroups(tasks)
	kanbanListGroupsCacheMu.Lock()
	kanbanSorts = kanbanListGroupsCacheSortCount
	kanbanListGroupsCacheMu.Unlock()
	if kanbanSorts != 2 || k3[0].tasks[0].ID != "k1" {
		t.Fatalf("kanban sort cache did not invalidate on update: sorts=%d first=%s", kanbanSorts, k3[0].tasks[0].ID)
	}
	tasks = append(tasks, KanbanTask{ID: "k3", Title: "进行中", Status: "in_progress", UpdatedAt: now})
	k4 := kanbanListGroups(tasks)
	if len(k4) != 2 || k4[1].status != "in_progress" {
		t.Fatalf("kanban sort cache did not invalidate on append: %+v", k4)
	}

	// 4. 自动化运行历史排序缓存
	clearAutomationRunsCache()
	t.Cleanup(clearAutomationRunsCache)
	runs := []AutomationRun{
		{ID: "r1", Status: "succeeded", StartedAt: now.Add(-time.Hour)},
		{ID: "r2", Status: "running", StartedAt: now},
	}
	r1 := sortedAutomationRuns("auto-1", runs)
	r2 := sortedAutomationRuns("auto-1", runs)
	automationRunsCacheMu.Lock()
	runSorts := automationRunsCacheSortCount
	automationRunsCacheMu.Unlock()
	if runSorts != 1 || len(r1) != 2 || len(r2) != 2 || &r1[0] != &r2[0] || r2[0].ID != "r2" {
		t.Fatalf("automation runs sort cache did not reuse output: sorts=%d", runSorts)
	}
	runs[0].StartedAt = now.Add(time.Minute)
	runs[0].Status = "failed"
	r3 := sortedAutomationRuns("auto-1", runs)
	automationRunsCacheMu.Lock()
	runSorts = automationRunsCacheSortCount
	automationRunsCacheMu.Unlock()
	if runSorts != 2 || r3[0].ID != "r1" || r3[0].Status != "failed" {
		t.Fatalf("automation runs sort cache did not invalidate on update: sorts=%d first=%+v", runSorts, r3[0])
	}

	// 5. 模型选择分组排序缓存
	clearModelPickerCache()
	t.Cleanup(clearModelPickerCache)
	models := []modelPickerItem{
		{Key: "m1", ID: "gpt-4o", Name: "GPT-4o"},
		{Key: "m2", ID: "claude-3-7-sonnet", Name: "Claude 3.7 Sonnet"},
	}
	m1 := getSortedModelPickerSections("pop-1", models, "")
	m2 := getSortedModelPickerSections("pop-1", models, "")
	modelPickerCacheMu.Lock()
	modelSorts := modelPickerCacheSortCount
	modelPickerCacheMu.Unlock()
	if modelSorts != 1 || len(m1.sections) != 1 || len(m2.sections) != 1 || &m1.sections[0] != &m2.sections[0] {
		t.Fatalf("model picker sort cache did not reuse output: sorts=%d", modelSorts)
	}
	models[0].Checked = true
	m3 := getSortedModelPickerSections("pop-1", models, "")
	modelPickerCacheMu.Lock()
	modelSorts = modelPickerCacheSortCount
	modelPickerCacheMu.Unlock()
	if modelSorts != 2 || len(m3.sections) != 1 {
		t.Fatalf("model picker sort cache did not invalidate on item update: sorts=%d", modelSorts)
	}
}
