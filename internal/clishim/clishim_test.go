package clishim

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func setupInstallEnv(t *testing.T, home string, pathEnv string, privFn func(src, dst string) error) string {
	t.Helper()
	oldHome := userHomeDirFunc
	oldEnv := loginEnvFunc
	oldSysDir := systemBinDir
	oldPriv := runPrivileged

	fakeSysDir := filepath.Join(t.TempDir(), "usr-local-bin")
	userHomeDirFunc = func() (string, error) { return home, nil }
	loginEnvFunc = func() []string { return []string{"PATH=" + pathEnv} }
	systemBinDir = fakeSysDir
	if privFn != nil {
		runPrivileged = privFn
	} else {
		runPrivileged = func(src, dst string) error {
			t.Fatalf("unexpected runPrivileged call: src=%q dst=%q", src, dst)
			return nil
		}
	}
	t.Cleanup(func() {
		userHomeDirFunc = oldHome
		loginEnvFunc = oldEnv
		systemBinDir = oldSysDir
		runPrivileged = oldPriv
	})
	return fakeSysDir
}

func TestBundlePath(t *testing.T) {
	bundle, bin, ok := BundlePath("/Applications/MCode.app/Contents/MacOS/MCode")
	if !ok || bundle != "/Applications/MCode.app" || bin != "/Applications/MCode.app/Contents/MacOS/MCode" {
		t.Fatalf("BundlePath valid = (%q, %q, %v)", bundle, bin, ok)
	}

	for _, exe := range []string{
		"",
		"/usr/local/bin/mcode",
		"/Applications/MCode.app/Contents/MacOS/",
		"/Applications/MCode.app/Contents/MacOS/sub/MCode",
		"/Applications/.app/Contents/MacOS/MCode",
		"/Applications/MCode/Contents/MacOS/MCode",
	} {
		if b, p, ok := BundlePath(exe); ok {
			t.Fatalf("BundlePath(%q) = (%q, %q, true), want false", exe, b, p)
		}
	}
}

func TestPathHasDir(t *testing.T) {
	home := "/Users/alice"
	dir := "/Users/alice/.local/bin"

	for _, pathEnv := range []string{
		"~/.local/bin:/usr/bin",
		"$HOME/.local/bin:/usr/bin",
		"$HOME/.local/bin/:/usr/bin",
		"/usr/bin:/Users/alice/.local/bin/",
	} {
		if !pathHasDir(pathEnv, dir, home) {
			t.Fatalf("pathHasDir(%q, %q, %q) = false, want true", pathEnv, dir, home)
		}
	}

	for _, pathEnv := range []string{
		"",
		"/usr/local/bin:/usr/bin",
		"$HOME/.local/bin2",
		"$HOMEBREW_PREFIX/bin",
		"~other/.local/bin",
	} {
		if pathHasDir(pathEnv, dir, home) {
			t.Fatalf("pathHasDir(%q, %q, %q) = true, want false", pathEnv, dir, home)
		}
	}
}

func TestScriptExecForwardsCLIArgs(t *testing.T) {
	tmp := t.TempDir()
	bundle := filepath.Join(tmp, "X'q.app")
	macosDir := filepath.Join(bundle, "Contents", "MacOS")
	if err := os.MkdirAll(macosDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(macosDir, "MCode")
	fakeBin := "#!/bin/sh\nprintf '%s\\n' \"$@\"\n"
	if err := os.WriteFile(bin, []byte(fakeBin), 0o755); err != nil {
		t.Fatal(err)
	}

	script := Script(bundle, bin)
	lines := strings.Split(script, "\n")
	if len(lines) < 2 || lines[0] != "#!/bin/sh" || lines[1] != Marker {
		t.Fatalf("unexpected script header: %q", script)
	}

	shimPath := filepath.Join(tmp, "mcode")
	if err := os.WriteFile(shimPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	out, err := exec.Command("sh", shimPath, "models").CombinedOutput()
	if err != nil {
		t.Fatalf("sh models failed: %v\n%s", err, out)
	}
	if string(out) != "models\n" {
		t.Fatalf("models output = %q, want %q", string(out), "models\n")
	}

	out, err = exec.Command("sh", shimPath, "-p", "--model", "x", "hi").CombinedOutput()
	if err != nil {
		t.Fatalf("sh -p failed: %v\n%s", err, out)
	}
	if want := "-p\n--model\nx\nhi\n"; string(out) != want {
		t.Fatalf("-p output = %q, want %q", string(out), want)
	}
}

func TestInstallUserLocalBin(t *testing.T) {
	home := t.TempDir()
	setupInstallEnv(t, home, "~/.local/bin:/usr/bin", nil)

	exe := "/Applications/MCode.app/Contents/MacOS/MCode"
	target, err := Install(exe)
	if err != nil {
		t.Fatalf("Install failed: %v", err)
	}
	wantTarget := filepath.Join(home, ".local", "bin", "mcode")
	if target != wantTarget {
		t.Fatalf("target = %q, want %q", target, wantTarget)
	}

	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o755 {
		t.Fatalf("perm = %o, want 0755", perm)
	}

	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if want := Script("/Applications/MCode.app", exe); string(got) != want {
		t.Fatalf("content = %q, want %q", string(got), want)
	}

	// Reinstall over our own script should succeed.
	if target2, err := Install(exe); err != nil || target2 != wantTarget {
		t.Fatalf("reinstall = (%q, %v), want (%q, nil)", target2, err, wantTarget)
	}
}

func TestInstallRefusesForeignFileOrSymlink(t *testing.T) {
	exe := "/Applications/MCode.app/Contents/MacOS/MCode"

	t.Run("foreign regular file", func(t *testing.T) {
		home := t.TempDir()
		setupInstallEnv(t, home, "$HOME/.local/bin", nil)
		localBin := filepath.Join(home, ".local", "bin")
		if err := os.MkdirAll(localBin, 0o755); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(localBin, "mcode")
		orig := "#!/bin/sh\necho third-party\n"
		if err := os.WriteFile(target, []byte(orig), 0o755); err != nil {
			t.Fatal(err)
		}
		_, err := Install(exe)
		if err == nil || !strings.Contains(err.Error(), target) {
			t.Fatalf("Install error = %v, want error containing %q", err, target)
		}
		got, err := os.ReadFile(target)
		if err != nil || string(got) != orig {
			t.Fatalf("file modified: got=%q err=%v", string(got), err)
		}
	})

	t.Run("symlink", func(t *testing.T) {
		home := t.TempDir()
		setupInstallEnv(t, home, "$HOME/.local/bin", nil)
		localBin := filepath.Join(home, ".local", "bin")
		if err := os.MkdirAll(localBin, 0o755); err != nil {
			t.Fatal(err)
		}
		linkDst := filepath.Join(t.TempDir(), "real-bin")
		orig := Marker + "\n# symlink target\n"
		if err := os.WriteFile(linkDst, []byte(orig), 0o755); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(localBin, "mcode")
		if err := os.Symlink(linkDst, target); err != nil {
			t.Fatal(err)
		}
		_, err := Install(exe)
		if err == nil || !strings.Contains(err.Error(), target) {
			t.Fatalf("Install error = %v, want error containing %q", err, target)
		}
		if info, lerr := os.Lstat(target); lerr != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("symlink should remain intact: info=%v err=%v", info, lerr)
		}
		got, err := os.ReadFile(linkDst)
		if err != nil || string(got) != orig {
			t.Fatalf("symlink target modified: got=%q err=%v", string(got), err)
		}
	})
}

func TestInstallPrivilegedFallbackAndCancel(t *testing.T) {
	exe := "/Applications/MCode.app/Contents/MacOS/MCode"

	t.Run("copies via runPrivileged and removes temp file", func(t *testing.T) {
		home := t.TempDir()
		var gotSrc, gotDst string
		fakeSysDir := setupInstallEnv(t, home, "/usr/bin:/bin", func(src, dst string) error {
			gotSrc = src
			gotDst = dst
			data, err := os.ReadFile(src)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			return os.WriteFile(dst, data, 0o755)
		})

		target, err := Install(exe)
		if err != nil {
			t.Fatalf("Install failed: %v", err)
		}
		wantDst := filepath.Join(fakeSysDir, "mcode")
		if target != wantDst || gotDst != wantDst {
			t.Fatalf("target=%q gotDst=%q, want %q", target, gotDst, wantDst)
		}
		if _, err := os.Stat(gotSrc); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("temp file %q should be removed, stat err=%v", gotSrc, err)
		}
		got, err := os.ReadFile(target)
		if err != nil {
			t.Fatal(err)
		}
		if want := Script("/Applications/MCode.app", exe); string(got) != want {
			t.Fatalf("installed content = %q, want %q", string(got), want)
		}
	})

	t.Run("canceled returns ErrCanceled and removes temp file", func(t *testing.T) {
		home := t.TempDir()
		var gotSrc string
		setupInstallEnv(t, home, "/usr/bin:/bin", func(src, dst string) error {
			gotSrc = src
			return ErrCanceled
		})

		_, err := Install(exe)
		if !errors.Is(err, ErrCanceled) {
			t.Fatalf("Install error = %v, want ErrCanceled", err)
		}
		if _, statErr := os.Stat(gotSrc); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("temp file %q should be removed after cancel, stat err=%v", gotSrc, statErr)
		}
	})
}
