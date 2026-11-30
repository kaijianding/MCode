package remote

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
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

func TestAddProjectPathConcurrentSamePath(t *testing.T) {
	hub := NewStreamHub(StreamHubOptions{Interval: time.Hour})
	defer hub.Close()

	backend := NewMemoryBackend(hub)
	defer backend.Close()

	ctx := context.Background()
	tempDir := t.TempDir()

	const workers = 50
	ids := make([]string, workers)
	errs := make([]error, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(workers)

	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			<-start
			proj, err := backend.AddProjectPath(ctx, tempDir)
			ids[idx] = proj.ID
			errs[idx] = err
		}(i)
	}

	close(start)
	wg.Wait()

	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("goroutine %d AddProjectPath failed: %v", i, errs[i])
		}
		if ids[i] == "" {
			t.Fatalf("goroutine %d returned empty project ID", i)
		}
		if ids[i] != ids[0] {
			t.Fatalf("goroutine %d returned ID %q, expected %q", i, ids[i], ids[0])
		}
	}

	list, err := backend.ListProjects(ctx)
	if err != nil {
		t.Fatalf("ListProjects failed: %v", err)
	}
	cleanDir := filepath.Clean(tempDir)
	matched := 0
	for _, p := range list.Projects {
		if sameProjectPath(p.Path, cleanDir) {
			matched++
		}
	}
	if matched != 1 {
		t.Fatalf("expected 1 project with path %q, got %d (total %d)", cleanDir, matched, len(list.Projects))
	}
}
