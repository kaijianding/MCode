package app

import (
	"context"
	"testing"

	"mcode/internal/config"
	"mcode/internal/kanban"
	"mcode/internal/remote/wire"
)

func TestDefaultProviderFollowsConfigChange(t *testing.T) {
	t.Setenv("MCODE_PROVIDER", "")

	ctx := context.Background()
	dataDir := t.TempDir()
	workDir := t.TempDir()

	cfg := config.Defaults()
	cfg.Models.Provider = "agy"
	cfg.Models.ProviderSelected = true
	if err := config.Save(dataDir, cfg); err != nil {
		t.Fatalf("config.Save 失败: %v", err)
	}

	application, err := Open(Options{
		DataDir:  dataDir,
		Provider: "memory",
		WorkDir:  workDir,
		Mode:     "agent",
	})
	if err != nil {
		t.Fatalf("Open 失败: %v", err)
	}
	defer application.Close()

	application.backend.RegisterHarness(&testMockHarness{kind: "agy"})
	application.backend.RegisterHarness(&testMockHarness{kind: "claude"})
	if err := application.backend.SetDefaultProvider("agy"); err != nil {
		t.Fatalf("SetDefaultProvider(agy) 失败: %v", err)
	}

	projectID := "77777777-7777-7777-7777-777777777777"
	application.backend.AddProject(wire.ProjectSummary{
		ID:   projectID,
		Name: "TestProject",
		Path: workDir,
	})

	startTaskSession := func(title string) string {
		t.Helper()
		tid, err := application.backend.StartSession(ctx, kanban.SessionRequest{
			ProjectID: projectID,
			Title:     title,
		})
		if err != nil {
			t.Fatalf("StartSession(%q) 失败: %v", title, err)
		}
		th, err := application.backend.GetThread(ctx, tid)
		if err != nil {
			t.Fatalf("GetThread(%q) 失败: %v", tid, err)
		}
		return th.Provider
	}

	if got := startTaskSession("initial"); got != "agy" {
		t.Fatalf("初始 StartSession provider = %q, 期望 agy", got)
	}

	cfg.Models.Provider = "claude"
	if err := config.Save(dataDir, cfg); err != nil {
		t.Fatalf("保存 claude 配置失败: %v", err)
	}
	application.Client().notifyConfigChanged()

	if got := startTaskSession("after-claude"); got != "claude" {
		t.Fatalf("修改 models.provider 后 StartSession provider = %q, 期望 claude", got)
	}

	cfg.Models.Provider = "pi"
	if err := config.Save(dataDir, cfg); err != nil {
		t.Fatalf("保存未注册 pi 配置失败: %v", err)
	}
	application.Client().notifyConfigChanged()

	if got := startTaskSession("after-unregistered-pi"); got != "claude" {
		t.Fatalf("改成未注册 pi 后 StartSession provider = %q, 期望仍为 claude", got)
	}
}

func TestDefaultProviderLockedDoesNotFollowConfigChange(t *testing.T) {
	t.Setenv("MCODE_PROVIDER", "")

	ctx := context.Background()
	dataDir := t.TempDir()
	workDir := t.TempDir()

	cfg := config.Defaults()
	cfg.Models.Provider = "agy"
	cfg.Models.ProviderSelected = true
	if err := config.Save(dataDir, cfg); err != nil {
		t.Fatalf("config.Save 失败: %v", err)
	}

	application, err := Open(Options{
		DataDir:        dataDir,
		Provider:       "memory",
		ProviderLocked: true,
		WorkDir:        workDir,
		Mode:           "agent",
	})
	if err != nil {
		t.Fatalf("Open 失败: %v", err)
	}
	defer application.Close()

	application.backend.RegisterHarness(&testMockHarness{kind: "agy"})
	application.backend.RegisterHarness(&testMockHarness{kind: "claude"})
	if err := application.backend.SetDefaultProvider("agy"); err != nil {
		t.Fatalf("SetDefaultProvider(agy) 失败: %v", err)
	}

	projectID := "88888888-8888-8888-8888-888888888888"
	application.backend.AddProject(wire.ProjectSummary{
		ID:   projectID,
		Name: "TestProjectLocked",
		Path: workDir,
	})

	cfg.Models.Provider = "claude"
	if err := config.Save(dataDir, cfg); err != nil {
		t.Fatalf("保存 claude 配置失败: %v", err)
	}
	application.Client().notifyConfigChanged()

	tid, err := application.backend.StartSession(ctx, kanban.SessionRequest{
		ProjectID: projectID,
		Title:     "locked-task",
	})
	if err != nil {
		t.Fatalf("StartSession 失败: %v", err)
	}
	th, err := application.backend.GetThread(ctx, tid)
	if err != nil {
		t.Fatalf("GetThread 失败: %v", err)
	}
	if th.Provider != "agy" {
		t.Fatalf("启动锁定 provider 时 StartSession provider = %q, 期望仍为 agy", th.Provider)
	}
}

func TestSyncDefaultProvider(t *testing.T) {
	runCase := func(t *testing.T, providerLocked bool, wantProvider string) {
		t.Helper()
		t.Setenv("MCODE_PROVIDER", "")

		ctx := context.Background()
		dataDir := t.TempDir()
		workDir := t.TempDir()

		cfg := config.Defaults()
		cfg.Models.Provider = "agy"
		cfg.Models.ProviderSelected = true
		if err := config.Save(dataDir, cfg); err != nil {
			t.Fatalf("config.Save 失败: %v", err)
		}

		application, err := Open(Options{
			DataDir:        dataDir,
			Provider:       "memory",
			ProviderLocked: providerLocked,
			WorkDir:        workDir,
			Mode:           "agent",
		})
		if err != nil {
			t.Fatalf("Open 失败: %v", err)
		}
		defer application.Close()

		application.backend.RegisterHarness(&testMockHarness{kind: "agy"})
		application.backend.RegisterHarness(&testMockHarness{kind: "claude"})
		if err := application.backend.SetDefaultProvider("agy"); err != nil {
			t.Fatalf("SetDefaultProvider(agy) 失败: %v", err)
		}

		projectID := "99999999-9999-9999-9999-999999999999"
		application.backend.AddProject(wire.ProjectSummary{
			ID:   projectID,
			Name: "TestSyncDefaultProvider",
			Path: workDir,
		})

		application.Client().SyncDefaultProvider("claude")

		tid, err := application.backend.StartSession(ctx, kanban.SessionRequest{
			ProjectID: projectID,
			Title:     "sync-task",
		})
		if err != nil {
			t.Fatalf("StartSession 失败: %v", err)
		}
		th, err := application.backend.GetThread(ctx, tid)
		if err != nil {
			t.Fatalf("GetThread 失败: %v", err)
		}
		if th.Provider != wantProvider {
			t.Fatalf("SyncDefaultProvider(claude) 后 StartSession provider = %q, 期望 %q", th.Provider, wantProvider)
		}
	}

	t.Run("unlocked", func(t *testing.T) {
		runCase(t, false, "claude")
	})
	t.Run("locked", func(t *testing.T) {
		runCase(t, true, "agy")
	})
}
