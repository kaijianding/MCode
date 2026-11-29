package accounts

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestCleanupOrphanAccountDirs(t *testing.T) {
	oldPrepare := prepareKeychain
	prepareKeychain = func(string) error { return nil }
	t.Cleanup(func() { prepareKeychain = oldPrepare })

	dataDir := t.TempDir()
	hostHome := t.TempDir()
	baseNow := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

	seedMgr, err := NewManager(Options{
		DataDir:  dataDir,
		HostHome: hostHome,
		Now:      func() time.Time { return baseNow },
	})
	if err != nil {
		t.Fatalf("seed NewManager failed: %v", err)
	}

	indexedAcc, err := seedMgr.mergeAndSaveAccount(OAuthTokenFile{
		AuthMethod: "oauth",
		Token: OAuthTokenData{
			AccessToken:  "access",
			TokenType:    "Bearer",
			RefreshToken: "refresh",
			Expiry:       baseNow.Add(time.Hour),
		},
	}, "indexed@example.com", "Indexed")
	if err != nil {
		t.Fatalf("mergeAndSaveAccount failed: %v", err)
	}

	accountsRoot := filepath.Join(dataDir, "agy-accounts")
	indexedDir := filepath.Join(accountsRoot, indexedAcc.ID)
	oldTime := baseNow.Add(-48 * time.Hour)
	if err := os.Chtimes(indexedDir, oldTime, oldTime); err != nil {
		t.Fatalf("chtimes indexedDir: %v", err)
	}

	oldOrphanID := uuid.NewString()
	oldOrphanDir := filepath.Join(accountsRoot, oldOrphanID)
	if err := os.MkdirAll(filepath.Join(oldOrphanDir, "home"), dirPerm0700); err != nil {
		t.Fatalf("mkdir oldOrphanDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(oldOrphanDir, "home", "dummy"), []byte("x"), filePerm0600); err != nil {
		t.Fatalf("write dummy in oldOrphanDir: %v", err)
	}
	orphanExpiredTime := baseNow.Add(-25 * time.Hour)
	if err := os.Chtimes(oldOrphanDir, orphanExpiredTime, orphanExpiredTime); err != nil {
		t.Fatalf("chtimes oldOrphanDir: %v", err)
	}

	recentOrphanID := uuid.NewString()
	recentOrphanDir := filepath.Join(accountsRoot, recentOrphanID)
	if err := os.MkdirAll(recentOrphanDir, dirPerm0700); err != nil {
		t.Fatalf("mkdir recentOrphanDir: %v", err)
	}
	recentTime := baseNow.Add(-23 * time.Hour)
	if err := os.Chtimes(recentOrphanDir, recentTime, recentTime); err != nil {
		t.Fatalf("chtimes recentOrphanDir: %v", err)
	}

	nonUUIDDir := filepath.Join(accountsRoot, "not-a-uuid-dir")
	if err := os.MkdirAll(nonUUIDDir, dirPerm0700); err != nil {
		t.Fatalf("mkdir nonUUIDDir: %v", err)
	}
	if err := os.Chtimes(nonUUIDDir, oldTime, oldTime); err != nil {
		t.Fatalf("chtimes nonUUIDDir: %v", err)
	}

	oldRegularFile := filepath.Join(accountsRoot, uuid.NewString())
	if err := os.WriteFile(oldRegularFile, []byte("keep"), filePerm0600); err != nil {
		t.Fatalf("write oldRegularFile: %v", err)
	}
	if err := os.Chtimes(oldRegularFile, oldTime, oldTime); err != nil {
		t.Fatalf("chtimes oldRegularFile: %v", err)
	}

	if _, err := NewManager(Options{
		DataDir:  dataDir,
		HostHome: hostHome,
		Now:      func() time.Time { return baseNow },
	}); err != nil {
		t.Fatalf("reload NewManager failed: %v", err)
	}

	if _, err := os.Stat(indexedDir); err != nil {
		t.Errorf("indexed account dir should be preserved, stat err=%v", err)
	}
	if _, err := os.Stat(oldOrphanDir); !os.IsNotExist(err) {
		t.Errorf("old orphan uuid dir should be removed, stat err=%v", err)
	}
	if _, err := os.Stat(recentOrphanDir); err != nil {
		t.Errorf("recent orphan uuid dir (<24h) should be preserved, stat err=%v", err)
	}
	if _, err := os.Stat(nonUUIDDir); err != nil {
		t.Errorf("old non-uuid dir should be preserved, stat err=%v", err)
	}
	if _, err := os.Stat(oldRegularFile); err != nil {
		t.Errorf("old regular file should be preserved, stat err=%v", err)
	}
}

func TestCleanupOrphanAccountDirsMissingIndex(t *testing.T) {
	oldPrepare := prepareKeychain
	prepareKeychain = func(string) error { return nil }
	t.Cleanup(func() { prepareKeychain = oldPrepare })

	dataDir := t.TempDir()
	hostHome := t.TempDir()
	baseNow := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

	oldOrphanDir := filepath.Join(dataDir, "agy-accounts", uuid.NewString())
	if err := os.MkdirAll(oldOrphanDir, dirPerm0700); err != nil {
		t.Fatalf("mkdir oldOrphanDir: %v", err)
	}
	oldTime := baseNow.Add(-48 * time.Hour)
	if err := os.Chtimes(oldOrphanDir, oldTime, oldTime); err != nil {
		t.Fatalf("chtimes oldOrphanDir: %v", err)
	}

	if _, err := NewManager(Options{
		DataDir:  dataDir,
		HostHome: hostHome,
		Now:      func() time.Time { return baseNow },
	}); err != nil {
		t.Fatalf("NewManager without index failed: %v", err)
	}

	if _, err := os.Stat(oldOrphanDir); err != nil {
		t.Errorf("old orphan dir should be preserved when index did not exist, stat err=%v", err)
	}
}
