package remote

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestAddProjectPathCaseInsensitiveOnWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows-only case-insensitive project path test")
	}

	hub := NewStreamHub(StreamHubOptions{Interval: time.Hour})
	defer hub.Close()

	backend := NewMemoryBackend(hub)
	defer backend.Close()

	ctx := context.Background()
	tempDir := t.TempDir()

	p1, err := backend.AddProjectPath(ctx, tempDir)
	if err != nil {
		t.Fatalf("AddProjectPath failed: %v", err)
	}

	altPath := filepath.ToSlash(tempDir)
	if len(altPath) >= 2 && altPath[1] == ':' {
		altPath = strings.ToLower(altPath[:1]) + altPath[1:]
	}

	p2, err := backend.AddProjectPath(ctx, altPath)
	if err != nil {
		t.Fatalf("AddProjectPath(%q) failed: %v", altPath, err)
	}
	if p2.ID != p1.ID {
		t.Fatalf("expected deduplicated project ID %q, got %q", p1.ID, p2.ID)
	}

	list, err := backend.ListProjects(ctx)
	if err != nil {
		t.Fatalf("ListProjects failed: %v", err)
	}
	if len(list.Projects) != 1 {
		t.Fatalf("expected 1 project, got %d", len(list.Projects))
	}
}

func TestAddProjectPathDedup(t *testing.T) {
	hub := NewStreamHub(StreamHubOptions{Interval: time.Hour})
	defer hub.Close()

	backend := NewMemoryBackend(hub)
	defer backend.Close()

	ctx := context.Background()
	tempDir := t.TempDir()

	p1, err := backend.AddProjectPath(ctx, tempDir)
	if err != nil {
		t.Fatalf("AddProjectPath failed: %v", err)
	}

	p2, err := backend.AddProjectPath(ctx, tempDir)
	if err != nil {
		t.Fatalf("AddProjectPath second time failed: %v", err)
	}
	if p2.ID != p1.ID {
		t.Fatalf("expected deduplicated project ID %q, got %q", p1.ID, p2.ID)
	}

	trailingSepPath := filepath.Clean(tempDir) + string(filepath.Separator)
	p3, err := backend.AddProjectPath(ctx, trailingSepPath)
	if err != nil {
		t.Fatalf("AddProjectPath(%q) failed: %v", trailingSepPath, err)
	}
	if p3.ID != p1.ID {
		t.Fatalf("expected deduplicated project ID %q for trailing separator path, got %q", p1.ID, p3.ID)
	}

	list, err := backend.ListProjects(ctx)
	if err != nil {
		t.Fatalf("ListProjects failed: %v", err)
	}
	if len(list.Projects) != 1 {
		t.Fatalf("expected 1 project, got %d", len(list.Projects))
	}
}
