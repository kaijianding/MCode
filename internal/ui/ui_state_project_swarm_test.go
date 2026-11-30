package mcodeui

import (
	"testing"
)

// TestProjectSwarmSelectionIsolationAndFallback 验证按项目记忆编排开关与子代理模型：
// 各项目记录互不覆盖，未记录的项目退回全局 last_swarm。
func TestProjectSwarmSelectionIsolationAndFallback(t *testing.T) {
	resetSceneScopedState(t)

	rememberSwarmEnabled("A", false)
	rememberSwarmBees("A", "codex", "o3", "")
	rememberSwarmEnabled("B", true)

	gotA := newThreadOptionsForProject("A", "claude", nil, nil)
	if gotA.SwarmEnabled {
		t.Fatalf("项目 A 的 SwarmEnabled 应为 false，got %+v", gotA)
	}
	if gotA.BeesProvider != "codex" || gotA.BeesModel != "o3" || gotA.BeesEffort != "" {
		t.Fatalf("项目 A 的 Bees 应为 codex/o3，got %+v", gotA)
	}

	gotB := newThreadOptionsForProject("B", "claude", nil, nil)
	if !gotB.SwarmEnabled {
		t.Fatalf("项目 B 的 SwarmEnabled 应为 true，got %+v", gotB)
	}

	// 项目 C 没有任何记录，应退回最后一次写入的全局 last_swarm。
	gotC := newThreadOptionsForProject("C", "claude", nil, nil)
	if !gotC.SwarmEnabled || gotC.BeesProvider != "codex" || gotC.BeesModel != "o3" {
		t.Fatalf("没有记录的项目 C 应退回全局 last_swarm（Enabled=true, Bees=codex/o3），got %+v", gotC)
	}

	// 全局开关再次变成 false 时，已记录 true 的项目 B 仍保留 true，未记录的项目 C 退回 false。
	rememberSwarmEnabled("D", false)
	if got := newThreadOptionsForProject("B", "claude", nil, nil); !got.SwarmEnabled {
		t.Fatalf("项目 B 的开关不应受项目 D 影响，got %+v", got)
	}
	if got := newThreadOptionsForProject("C", "claude", nil, nil); got.SwarmEnabled {
		t.Fatalf("项目 C 应随全局 last_swarm 退回 false，got %+v", got)
	}
}

// TestProjectSwarmSelectionLeadModelFallback 验证只记过编排、没记过模型的项目，
// 其主导模型仍退回全局 last_model。
func TestProjectSwarmSelectionLeadModelFallback(t *testing.T) {
	resetSceneScopedState(t)

	global := ModelSelection{Provider: "claude", Model: "sonnet", Effort: "medium"}
	setLastModelSelection(&global)
	defer setLastModelSelection(nil)

	rememberSwarmEnabled("P", false)
	rememberSwarmBees("P", "codex", "o3", "high")

	if sel, ok := loadProjectModelSelection("P"); ok {
		t.Fatalf("只记过编排的项目不应被当成已记过主导模型，got %+v", sel)
	}

	got := newThreadOptionsForProject("P", "codex", nil, nil)
	if got.Provider != global.Provider || got.Model != global.Model || got.Effort != global.Effort {
		t.Fatalf("只记过编排的项目主导模型应退回全局 last_model=%+v，got %+v", global, got)
	}
	if got.SwarmEnabled || got.BeesProvider != "codex" || got.BeesModel != "o3" || got.BeesEffort != "high" {
		t.Fatalf("项目的编排记录应生效，got %+v", got)
	}
}

// TestProjectSwarmSelectionPreservesProjectModelAcrossReload 验证先存项目模型再改编排开关时模型保留，
// 反之亦然；重置内存缓存后从磁盘读回，Swarm 与模型记录均完整保留。
func TestProjectSwarmSelectionPreservesProjectModelAcrossReload(t *testing.T) {
	path := resetSceneScopedState(t)

	wantModel := ModelSelection{Provider: "codex", Model: "gpt-5.5", Effort: "high", Fast: true}
	saveProjectModelSelection("A", wantModel)
	rememberSwarmEnabled("A", false)
	rememberSwarmBees("A", "claude", "sonnet", "low")

	// 反向顺序：先记编排再存模型，编排记录也应保留。
	rememberSwarmEnabled("B", false)
	saveProjectModelSelection("B", ModelSelection{Provider: "claude", Model: "opus"})

	waitUIStateWrites()
	clearLastSelectionGlobals()
	clearProjectModelBuckets()

	gotModel, ok := loadProjectModelSelection("A")
	if !ok || gotModel.Provider != wantModel.Provider || gotModel.Model != wantModel.Model ||
		gotModel.Effort != wantModel.Effort || gotModel.Fast != wantModel.Fast {
		t.Fatalf("重读磁盘后项目 A 模型记录丢失或改变，got %+v ok=%v, want %+v", gotModel, ok, wantModel)
	}
	gotSwarm, ok := loadProjectSwarmSelection("A")
	if !ok || gotSwarm.Enabled == nil || *gotSwarm.Enabled ||
		gotSwarm.Bees == nil || gotSwarm.Bees.Provider != "claude" || gotSwarm.Bees.Model != "sonnet" || gotSwarm.Bees.Effort != "low" {
		t.Fatalf("重读磁盘后项目 A 编排记录丢失或改变，got %+v ok=%v", gotSwarm, ok)
	}

	gotOptsA := newThreadOptionsForProject("A", "claude", nil, nil)
	if gotOptsA.Provider != wantModel.Provider || gotOptsA.Model != wantModel.Model ||
		gotOptsA.Effort != wantModel.Effort || gotOptsA.Fast != wantModel.Fast ||
		gotOptsA.SwarmEnabled || gotOptsA.BeesProvider != "claude" || gotOptsA.BeesModel != "sonnet" || gotOptsA.BeesEffort != "low" {
		t.Fatalf("重读磁盘后项目 A 新建会话选项不正确，got %+v", gotOptsA)
	}

	gotOptsB := newThreadOptionsForProject("B", "codex", nil, nil)
	if gotOptsB.Provider != "claude" || gotOptsB.Model != "opus" || gotOptsB.SwarmEnabled {
		t.Fatalf("重读磁盘后项目 B 模型或编排开关丢失，got %+v", gotOptsB)
	}

	file := mustReadUIStateFile(t, path)
	if entry, exists := file.ProjectModels["A"]; !exists || entry.Swarm == nil || entry.Provider != wantModel.Provider {
		t.Fatalf("ui-state.json 中 project_models[A] 未完整落盘，got %+v exists=%v", entry, exists)
	}
}
