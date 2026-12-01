//go:build darwin || linux

package scripts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 假工具链：把每次调用记到 CHECK_LOG，行为由环境变量控制。
const fakeGo = `#!/usr/bin/env bash
printf '%s %s\n' "$(basename "$0")" "$*" >> "$CHECK_LOG"
if [[ "${1:-}" == "list" ]]; then
    if [[ "$*" == *"-f "* ]]; then
        printf 'mcode/internal/a 1\nmcode/internal/ui 1\nmcode/scripts 0\nmcode/build.noindex/stage0/seed 1\nmcode/dist/darwin-arm64/mcode.app/Contents/Resources 1\n'
        if [[ -n "${CHECK_EXTRA_PKGS:-}" ]]; then
            printf '%s\n' "$CHECK_EXTRA_PKGS"
        fi
    else
        printf 'mcode/internal/a\nmcode/internal/ui\nmcode/build.noindex/stage0/seed\nmcode/dist/darwin-arm64/mcode.app/Contents/Resources\n'
    fi
    exit 0
fi
if [[ "${1:-}" == "test" ]]; then
    list_mode=0
    run_pattern=""
    prev=""
    for arg in "$@"; do
        if [[ "$prev" == "-run" ]]; then
            run_pattern="$arg"
            prev=""
            continue
        fi
        case "$arg" in
        -list)
            list_mode=1
            ;;
        -run)
            prev="-run"
            ;;
        -run=*)
            run_pattern="${arg#-run=}"
            ;;
        esac
    done
    if [[ $list_mode -eq 1 ]]; then
        if [[ -n "${CHECK_TEST_LIST:-}" ]]; then
            printf '%s\n' "$CHECK_TEST_LIST"
        else
            printf 'TestAlpha\nTestBeta\nTestGamma\nTestDelta\nTestEpsilon\nBenchmarkUI\nok  \tmcode/internal/ui\t0.001s\n'
        fi
        exit 0
    fi
    if [[ -n "$run_pattern" && -n "${CHECK_UI_FAIL:-}" && "$run_pattern" == *"$CHECK_UI_FAIL"* ]]; then
        if [[ -z "${CHECK_FAIL_PKG:-}" || " $* " == *" $CHECK_FAIL_PKG "* ]]; then
            echo "FAIL: $CHECK_UI_FAIL"
            exit 1
        fi
    fi
fi
exit 0
`

const fakeGofmt = `#!/usr/bin/env bash
printf '%s %s\n' "$(basename "$0")" "$*" >> "$CHECK_LOG"
printf '%s' "${CHECK_GOFMT_OUTPUT:-}"
exit 0
`

// fakeGit 必须输出至少一个文件：macOS 的 xargs 遇到空输入时不执行命令，
// 原来的假 git 什么都不输出，gofmt 用例就从未真正调用过假 gofmt。
const fakeGit = `#!/usr/bin/env bash
printf '%s %s\n' "$(basename "$0")" "$*" >> "$CHECK_LOG"
case "${1:-}" in
ls-files)
    if [[ " $* " == *" --others "* ]]; then
        if [[ -n "${CHECK_GIT_UNTRACKED:-}" ]]; then
            printf '%s\n' "$CHECK_GIT_UNTRACKED"
        fi
    else
        printf 'a.go\0'
    fi
    ;;
merge-base)
    if [[ "${CHECK_GIT_MERGE_BASE_FAIL:-0}" == "1" ]]; then
        exit 1
    fi
    printf '%s\n' "${CHECK_GIT_MERGE_BASE:-abc123}"
    ;;
diff)
    if [[ "${CHECK_GIT_DIFF_FAIL:-0}" == "1" ]]; then
        exit 1
    fi
    if [[ -n "${CHECK_GIT_DIFF:-}" ]]; then
        printf '%s\n' "$CHECK_GIT_DIFF"
    fi
    ;;
esac
exit 0
`

const fakeWebTool = `#!/usr/bin/env bash
printf '%s %s\n' "$(basename "$0")" "$*" >> "$CHECK_LOG"
exit 0
`

type checkFixture struct {
	root  string
	log   string
	bin   string
	envvs []string
}

// newCheckFixture 在临时目录里搭一个假仓库根：真实的 check.sh 加假工具链，
// 只验证脚本的编排逻辑，不跑真正的构建和测试。
func newCheckFixture(t *testing.T) *checkFixture {
	t.Helper()
	root := t.TempDir()

	scriptsDir := filepath.Join(root, "scripts")
	if err := os.MkdirAll(scriptsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile("check.sh")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scriptsDir, "check.sh"), script, 0o755); err != nil {
		t.Fatal(err)
	}
	// 依赖规则检查是独立脚本，这里用总返回成功的替身。
	if err := os.WriteFile(filepath.Join(scriptsDir, "check-deps.sh"), []byte("#!/usr/bin/env bash\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "internal", "ui"), 0o755); err != nil {
		t.Fatal(err)
	}

	bin := filepath.Join(root, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"go": fakeGo, "gofmt": fakeGofmt, "git": fakeGit} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	return &checkFixture{
		root: root,
		log:  filepath.Join(root, "check.log"),
		bin:  bin,
	}
}

// run 跑一遍 check.sh，返回合并输出、日志行和退出错误。
func (f *checkFixture) run(t *testing.T, extra map[string]string) (string, []string, error) {
	t.Helper()
	args := append([]string{filepath.Join(f.root, "scripts", "check.sh")}, f.envvs...)
	cmd := exec.Command("bash", args...)
	env := append(os.Environ(),
		"PATH="+f.bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"CHECK_LOG="+f.log,
	)
	for k := range extra {
		env = append(env, k+"="+extra[k])
	}
	cmd.Env = env
	output, err := cmd.CombinedOutput()
	return string(output), f.lines(), err
}

func (f *checkFixture) lines() []string {
	data, _ := os.ReadFile(f.log)
	var lines []string
	for _, line := range strings.Split(string(data), "\n") {
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func setupFakeWeb(t *testing.T, f *checkFixture) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(f.root, "web", "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"npx", "npm"} {
		if err := os.WriteFile(filepath.Join(f.bin, name), []byte(fakeWebTool), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func extractShardPattern(t *testing.T, line string) string {
	t.Helper()
	idx := strings.Index(line, "-run ")
	if idx == -1 {
		t.Fatalf("UI 分片调用缺少 -run: %s", line)
	}
	fields := strings.Fields(line[idx+len("-run "):])
	if len(fields) == 0 {
		t.Fatalf("UI 分片 -run 缺少参数: %s", line)
	}
	return fields[0]
}

func TestCheckScriptExcludesBuildOutput(t *testing.T) {
	t.Parallel()
	f := newCheckFixture(t)
	_, lines, err := f.run(t, nil)
	if err != nil {
		t.Fatalf("check.sh 应当成功退出: %v\n%s", err, strings.Join(lines, "\n"))
	}

	for _, line := range lines {
		isNonUITest := strings.HasPrefix(line, "go test ") && !strings.Contains(line, "./internal/ui")
		if strings.HasPrefix(line, "go vet") || isNonUITest {
			if !strings.Contains(line, "mcode/internal/a") {
				t.Fatalf("检查命令缺少有效包: %s", line)
			}
		}
		if (strings.Contains(line, "build.noindex") || strings.Contains(line, "mcode/dist/")) &&
			strings.HasPrefix(line, "go ") && !strings.HasPrefix(line, "go list") {
			t.Fatalf("打包产物包不应参与检查: %s", line)
		}
		if strings.Contains(line, "-race") {
			t.Fatalf("未传 --race 时不应跑 race: %s", line)
		}
	}

	var sawBuild, sawVet, sawTest bool
	listCalls := 0
	for _, line := range lines {
		if strings.HasPrefix(line, "go list ") {
			listCalls++
		}
		if strings.HasPrefix(line, "go build") && strings.Contains(line, "mcode/internal/a") {
			if strings.Contains(line, "mcode/scripts") {
				t.Fatalf("仅含测试文件的包不应传入 go build: %s", line)
			}
			sawBuild = true
		}
		if strings.HasPrefix(line, "go vet") && strings.Contains(line, "mcode/internal/a") && strings.Contains(line, "mcode/scripts") {
			sawVet = true
		}
		if strings.HasPrefix(line, "go test") && strings.Contains(line, "mcode/internal/a") && strings.Contains(line, "mcode/scripts") {
			sawTest = true
		}
	}
	if listCalls != 1 {
		t.Fatalf("预期仅调用 1 次 go list，实际 %d:\n%s", listCalls, strings.Join(lines, "\n"))
	}
	if !sawBuild || !sawVet || !sawTest {
		t.Fatalf("缺少 go build、go vet 或 go test 调用:\n%s", strings.Join(lines, "\n"))
	}
}

func TestCheckScriptRaceFlag(t *testing.T) {
	t.Parallel()
	f := newCheckFixture(t)
	f.envvs = []string{"--race"}
	_, lines, err := f.run(t, nil)
	if err != nil {
		t.Fatalf("check.sh --race 应当成功退出: %v\n%s", err, strings.Join(lines, "\n"))
	}

	for _, line := range lines {
		if strings.Contains(line, "test") && strings.Contains(line, "-race") {
			return
		}
	}
	t.Fatalf("缺少带 -race 的 go test 调用:\n%s", strings.Join(lines, "\n"))
}

func TestCheckScriptStopsOnGofmtDiff(t *testing.T) {
	t.Parallel()
	f := newCheckFixture(t)
	output, lines, err := f.run(t, map[string]string{"CHECK_GOFMT_OUTPUT": "bad.go\n"})
	if err == nil {
		t.Fatal("gofmt 有差异时应当非零退出")
	}

	if !strings.Contains(output, "bad.go") {
		t.Fatalf("未报告未格式化文件:\n%s", output)
	}
	for _, line := range lines {
		if strings.HasPrefix(line, "go build") {
			t.Fatalf("gofmt 失败后不应继续构建: %s", line)
		}
	}
}

func TestCheckScriptRunsMygoVet(t *testing.T) {
	t.Parallel()
	f := newCheckFixture(t)
	output, lines, err := f.run(t, nil)
	if err != nil {
		t.Fatalf("check.sh 应当成功退出: %v\n%s", err, strings.Join(lines, "\n"))
	}

	if !strings.Contains(output, "==> mygo vet") {
		t.Fatalf("缺少 mygo vet 步骤输出:\n%s", output)
	}
	for _, line := range lines {
		if line == "go run github.com/egoist/mygo/cmd/mygo vet ." {
			return
		}
	}
	t.Fatalf("缺少 mygo vet 调用:\n%s", strings.Join(lines, "\n"))
}

func TestCheckScriptGoTestTimeout(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("check.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`go test -timeout 300s $COUNT_FLAG "${test_pkgs[@]}"`,
		`go test -timeout 300s $COUNT_FLAG -run "^(${shards[$i]})$" "$pkg_path"`,
	} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("check.sh 缺少预期超时配置 %q", want)
		}
	}
}

func TestCheckScriptShardsUITests(t *testing.T) {
	t.Parallel()
	f := newCheckFixture(t)
	output, lines, err := f.run(t, map[string]string{"MCODE_UI_SHARDS": "4"})
	if err != nil {
		t.Fatalf("check.sh 应当成功退出: %v\n%s\n%s", err, output, strings.Join(lines, "\n"))
	}

	var goTestLines []string
	var uiListLines []string
	var shardPatterns []string
	for _, line := range lines {
		if !strings.HasPrefix(line, "go test ") {
			continue
		}
		if strings.Contains(line, "./internal/ui") {
			if strings.Contains(line, " -list ") {
				uiListLines = append(uiListLines, line)
			} else {
				shardPatterns = append(shardPatterns, extractShardPattern(t, line))
			}
			continue
		}
		goTestLines = append(goTestLines, line)
	}

	if len(goTestLines) != 1 {
		t.Fatalf("预期恰好 1 条其他包的 go test 调用，实际 %d: %v", len(goTestLines), goTestLines)
	}
	if !strings.Contains(goTestLines[0], "mcode/internal/a") || strings.Contains(goTestLines[0], "mcode/internal/ui") {
		t.Fatalf("其他包的 go test 应包含 mcode/internal/a 且不包含 mcode/internal/ui: %s", goTestLines[0])
	}
	if len(uiListLines) != 1 {
		t.Fatalf("预期恰好 1 条 UI list 调用，实际 %d: %v", len(uiListLines), uiListLines)
	}

	if len(shardPatterns) != 4 {
		t.Fatalf("预期 4 个分片调用，实际 %d: %v", len(shardPatterns), shardPatterns)
	}

	counts := map[string]int{}
	for _, pat := range shardPatterns {
		if !strings.HasPrefix(pat, "^(") || !strings.HasSuffix(pat, ")$") {
			t.Fatalf("分片 -run 格式异常: %s", pat)
		}
		inner := strings.TrimSuffix(strings.TrimPrefix(pat, "^("), ")$")
		for _, name := range strings.Split(inner, "|") {
			counts[name]++
		}
	}

	wantTests := []string{"TestAlpha", "TestBeta", "TestGamma", "TestDelta", "TestEpsilon"}
	for _, name := range wantTests {
		if counts[name] != 1 {
			t.Fatalf("测试 %s 应恰好出现在 1 个分片中，实际 %d 次 (patterns=%v)", name, counts[name], shardPatterns)
		}
	}
	if counts["BenchmarkUI"] != 0 {
		t.Fatalf("BenchmarkUI 不应出现在任何分片中 (patterns=%v)", shardPatterns)
	}

	fFail := newCheckFixture(t)
	failOut, _, failErr := fFail.run(t, map[string]string{"MCODE_UI_SHARDS": "4", "CHECK_UI_FAIL": "TestBeta"})
	if failErr == nil {
		t.Fatalf("设置 CHECK_UI_FAIL 时 check.sh 应当非零退出:\n%s", failOut)
	}
	if !strings.Contains(failOut, "FAIL: TestBeta") {
		t.Fatalf("失败时应打印失败分片日志:\n%s", failOut)
	}
}

func TestCheckScriptRaceSkipsNonRaceAndShardsUI(t *testing.T) {
	t.Parallel()
	f := newCheckFixture(t)
	f.envvs = []string{"--race"}
	output, lines, err := f.run(t, map[string]string{"MCODE_UI_SHARDS": "4"})
	if err != nil {
		t.Fatalf("check.sh --race 应当成功退出: %v\n%s\n%s", err, output, strings.Join(lines, "\n"))
	}

	var goTestLines []string
	var uiListLines []string
	var uiShardLines []string
	var shardPatterns []string
	for _, line := range lines {
		if !strings.HasPrefix(line, "go test ") {
			continue
		}
		if strings.Contains(line, "./internal/ui") {
			if strings.Contains(line, " -list ") {
				uiListLines = append(uiListLines, line)
			} else {
				uiShardLines = append(uiShardLines, line)
				shardPatterns = append(shardPatterns, extractShardPattern(t, line))
			}
			continue
		}
		goTestLines = append(goTestLines, line)
	}

	if len(goTestLines) != 1 {
		t.Fatalf("--race 模式预期只跑 1 轮非 UI 包 go test，实际 %d: %v", len(goTestLines), goTestLines)
	}
	if !strings.Contains(goTestLines[0], "-race") || !strings.Contains(goTestLines[0], "mcode/internal/a") || strings.Contains(goTestLines[0], "mcode/internal/ui") {
		t.Fatalf("--race 模式下非 UI 包 go test 参数异常: %s", goTestLines[0])
	}
	if len(uiListLines) != 1 {
		t.Fatalf("--race 模式下预期 1 条 UI list 调用，实际 %d: %v", len(uiListLines), uiListLines)
	}
	if len(shardPatterns) != 4 {
		t.Fatalf("--race 模式下预期 4 个 UI 分片，实际 %d: %v", len(shardPatterns), shardPatterns)
	}
	for _, line := range uiShardLines {
		if !strings.Contains(line, " -race ") {
			t.Fatalf("--race 模式下 UI 分片缺少 -race: %s", line)
		}
	}
	if !strings.Contains(output, "ok  \tmcode/internal/ui (4 shards, 5 tests)") {
		t.Fatalf("输出缺少 UI 分片汇总行:\n%s", output)
	}
}

func TestCheckScriptDefaultUIShardClamp(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("check.sh")
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	start := strings.Index(src, "resolve_ui_shards()")
	if start == -1 {
		t.Fatal("check.sh 缺少 resolve_ui_shards 函数")
	}
	end := strings.Index(src[start:], "\nUI_SHARD_COUNT=")
	if end == -1 {
		t.Fatal("check.sh 缺少 UI_SHARD_COUNT 赋值")
	}
	fnBody := src[start : start+end]
	for _, want := range []string{
		`MCODE_UI_SHARDS`,
		`cpu_count / 2`,
		`(( shards < 4 ))`,
		`(( shards > 6 ))`,
	} {
		if !strings.Contains(fnBody, want) {
			t.Fatalf("resolve_ui_shards 缺少预期逻辑 %q:\n%s", want, fnBody)
		}
	}

	cases := []struct {
		name      string
		ncpu      string
		override  string
		wantShard string
	}{
		{name: "low_ncpu_clamped_to_4", ncpu: "6", wantShard: "4 shards"},
		{name: "8_ncpu_gives_4", ncpu: "8", wantShard: "4 shards"},
		{name: "10_ncpu_gives_5", ncpu: "10", wantShard: "5 shards"},
		{name: "16_ncpu_clamped_to_6", ncpu: "16", wantShard: "6 shards"},
		{name: "env_override_preserved", ncpu: "16", override: "3", wantShard: "3 shards"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newCheckFixture(t)
			fakeSysctl := "#!/usr/bin/env bash\nprintf '%s\\n' \"${CHECK_FAKE_NCPU:-8}\"\n"
			if err := os.WriteFile(filepath.Join(f.bin, "sysctl"), []byte(fakeSysctl), 0o755); err != nil {
				t.Fatal(err)
			}
			output, lines, err := f.run(t, map[string]string{
				"CHECK_FAKE_NCPU": tc.ncpu,
				"MCODE_UI_SHARDS": tc.override,
			})
			if err != nil {
				t.Fatalf("check.sh 应当成功退出: %v\n%s\n%s", err, output, strings.Join(lines, "\n"))
			}
			wantLine := "ok  \tmcode/internal/ui (" + tc.wantShard + ", 5 tests)"
			if !strings.Contains(output, wantLine) {
				t.Fatalf("预期输出包含 %q，实际:\n%s", wantLine, output)
			}
		})
	}
}

func TestCheckScriptChangedSkipsWeb(t *testing.T) {
	t.Parallel()
	f := newCheckFixture(t)
	setupFakeWeb(t, f)
	f.envvs = []string{"--changed"}
	output, lines, err := f.run(t, map[string]string{
		"CHECK_GIT_DIFF": "internal/a.go",
	})
	if err != nil {
		t.Fatalf("check.sh --changed 应当成功退出: %v\n%s\n%s", err, output, strings.Join(lines, "\n"))
	}
	if !strings.Contains(output, "web/ 无改动，跳过前端检查") {
		t.Fatalf("预期输出跳过前端提示，实际:\n%s", output)
	}
	for _, line := range lines {
		if strings.HasPrefix(line, "npx ") || strings.HasPrefix(line, "npm ") {
			t.Fatalf("web/ 无改动时不应执行前端命令: %s", line)
		}
	}
}

func TestCheckScriptChangedRunsWebOnWebChange(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		env  map[string]string
	}{
		{
			name: "diff_web",
			env:  map[string]string{"CHECK_GIT_DIFF": "internal/a.go\nweb/src/App.tsx"},
		},
		{
			name: "untracked_web",
			env:  map[string]string{"CHECK_GIT_UNTRACKED": "web/src/new.ts"},
		},
		{
			name: "merge_base_fail_fallback",
			env:  map[string]string{"CHECK_GIT_MERGE_BASE_FAIL": "1"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newCheckFixture(t)
			setupFakeWeb(t, f)
			f.envvs = []string{"--changed"}
			output, lines, err := f.run(t, tc.env)
			if err != nil {
				t.Fatalf("check.sh --changed 应当成功退出: %v\n%s\n%s", err, output, strings.Join(lines, "\n"))
			}
			if strings.Contains(output, "web/ 无改动，跳过前端检查") {
				t.Fatalf("应执行前端检查，不应打印跳过提示:\n%s", output)
			}
			var sawTsc, sawNpmTest bool
			for _, line := range lines {
				if line == "npx tsc --noEmit" {
					sawTsc = true
				}
				if line == "npm test --silent" {
					sawNpmTest = true
				}
			}
			if !sawTsc || !sawNpmTest {
				t.Fatalf("缺少前端检查命令 (npx=%v, npm=%v):\n%s", sawTsc, sawNpmTest, strings.Join(lines, "\n"))
			}
		})
	}
}

func TestCheckScriptFullUsesCount1(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		args       []string
		wantCount1 bool
	}{
		{name: "full", args: nil, wantCount1: true},
		{name: "full_race", args: []string{"--race"}, wantCount1: true},
		{name: "changed", args: []string{"--changed"}, wantCount1: false},
		{name: "changed_race", args: []string{"--changed", "--race"}, wantCount1: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newCheckFixture(t)
			f.envvs = tc.args
			output, lines, err := f.run(t, map[string]string{"MCODE_UI_SHARDS": "4"})
			if err != nil {
				t.Fatalf("check.sh %v 应当成功退出: %v\n%s\n%s", tc.args, err, output, strings.Join(lines, "\n"))
			}
			testCalls := 0
			for _, line := range lines {
				if !strings.HasPrefix(line, "go test ") || strings.Contains(line, " -list ") {
					continue
				}
				testCalls++
				hasCount1 := strings.Contains(line, " -count=1 ")
				if tc.wantCount1 && !hasCount1 {
					t.Fatalf("全量模式下 go test 缺少 -count=1: %s", line)
				}
				if !tc.wantCount1 && hasCount1 {
					t.Fatalf("--changed 模式下 go test 不应带 -count=1: %s", line)
				}
			}
			if testCalls != 5 {
				t.Fatalf("预期 5 条 go test 执行调用 (1 非 UI + 4 UI 分片)，实际 %d:\n%s", testCalls, strings.Join(lines, "\n"))
			}
		})
	}
}

func TestCheckScriptShardsAppAndRemoteTests(t *testing.T) {
	t.Parallel()
	extraPkgs := "mcode/internal/app 1\nmcode/internal/remote 1"

	f := newCheckFixture(t)
	output, lines, err := f.run(t, map[string]string{
		"CHECK_EXTRA_PKGS": extraPkgs,
		"MCODE_UI_SHARDS":  "4",
	})
	if err != nil {
		t.Fatalf("check.sh 应当成功退出: %v\n%s\n%s", err, output, strings.Join(lines, "\n"))
	}

	var unshardedLines []string
	shardCounts := map[string]int{}
	listCounts := map[string]int{}
	for _, line := range lines {
		if !strings.HasPrefix(line, "go test ") {
			continue
		}
		matchedSharded := false
		for _, pkgPath := range []string{"./internal/ui", "./internal/app", "./internal/remote"} {
			if strings.Contains(line, pkgPath) {
				matchedSharded = true
				if strings.Contains(line, " -list ") {
					listCounts[pkgPath]++
				} else {
					shardCounts[pkgPath]++
					_ = extractShardPattern(t, line)
				}
				break
			}
		}
		if !matchedSharded {
			unshardedLines = append(unshardedLines, line)
		}
	}

	if len(unshardedLines) != 1 {
		t.Fatalf("预期恰好 1 条未分片包 go test 调用，实际 %d: %v", len(unshardedLines), unshardedLines)
	}
	for _, excluded := range []string{"mcode/internal/ui", "mcode/internal/app", "mcode/internal/remote"} {
		if strings.Contains(unshardedLines[0], excluded) {
			t.Fatalf("未分片包 go test 不应包含 %s: %s", excluded, unshardedLines[0])
		}
	}
	for _, pkgPath := range []string{"./internal/app", "./internal/remote"} {
		if listCounts[pkgPath] != 1 {
			t.Fatalf("%s 预期 1 次 -list 调用，实际 %d", pkgPath, listCounts[pkgPath])
		}
		if shardCounts[pkgPath] != 3 {
			t.Fatalf("%s 默认预期 3 个分片，实际 %d", pkgPath, shardCounts[pkgPath])
		}
	}
	for _, want := range []string{
		"ok  \tmcode/internal/ui (4 shards, 5 tests)",
		"ok  \tmcode/internal/app (3 shards, 5 tests)",
		"ok  \tmcode/internal/remote (3 shards, 5 tests)",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("输出缺少分片汇总 %q:\n%s", want, output)
		}
	}

	fOverride := newCheckFixture(t)
	overrideOut, _, overrideErr := fOverride.run(t, map[string]string{
		"CHECK_EXTRA_PKGS":   extraPkgs,
		"MCODE_UI_SHARDS":    "4",
		"MCODE_OTHER_SHARDS": "2",
	})
	if overrideErr != nil {
		t.Fatalf("设置 MCODE_OTHER_SHARDS=2 时应当成功: %v\n%s", overrideErr, overrideOut)
	}
	for _, want := range []string{
		"ok  \tmcode/internal/app (2 shards, 5 tests)",
		"ok  \tmcode/internal/remote (2 shards, 5 tests)",
	} {
		if !strings.Contains(overrideOut, want) {
			t.Fatalf("输出缺少覆盖分片数汇总 %q:\n%s", want, overrideOut)
		}
	}

	fBad := newCheckFixture(t)
	badOut, _, badErr := fBad.run(t, map[string]string{
		"MCODE_OTHER_SHARDS": "0",
	})
	if badErr == nil {
		t.Fatalf("MCODE_OTHER_SHARDS=0 时应当非零退出:\n%s", badOut)
	}

	fFail := newCheckFixture(t)
	failOut, _, failErr := fFail.run(t, map[string]string{
		"CHECK_EXTRA_PKGS": extraPkgs,
		"MCODE_UI_SHARDS":  "4",
		"CHECK_UI_FAIL":    "TestBeta",
		"CHECK_FAIL_PKG":   "./internal/app",
	})
	if failErr == nil {
		t.Fatalf("internal/app 分片失败时应当非零退出:\n%s", failOut)
	}
	if !strings.Contains(failOut, "==> internal/app 分片") || !strings.Contains(failOut, "FAIL: TestBeta") {
		t.Fatalf("internal/app 分片失败时应打印对应包分片日志:\n%s", failOut)
	}
}

func TestCheckWeightedShards(t *testing.T) {
	t.Parallel()
	f := newCheckFixture(t)
	weights := strings.Join([]string{
		"# 注释与空行应当忽略",
		"",
		"./internal/ui TestHeavyA 5.00",
		"./internal/ui TestHeavyB 4.00",
		"./internal/ui TestHeavyC 3.00",
		"./internal/ui TestMedA 2.00",
		"./internal/ui TestMedB 1.50",
		"./internal/ui TestStaleRemoved 9.99",
		"./internal/app TestLight1 99.00",
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(f.root, "scripts", "test_weights.txt"), []byte(weights), 0o644); err != nil {
		t.Fatal(err)
	}

	testList := strings.Join([]string{
		"TestLight1",
		"TestHeavyC",
		"TestLight2",
		"TestHeavyA",
		"TestMedB",
		"TestHeavyB",
		"TestMedA",
		"TestLight3",
		"BenchmarkUI",
		"ok  \tmcode/internal/ui\t0.001s",
	}, "\n")

	output, lines, err := f.run(t, map[string]string{
		"MCODE_UI_SHARDS": "3",
		"CHECK_TEST_LIST": testList,
	})
	if err != nil {
		t.Fatalf("check.sh 应当成功退出: %v\n%s\n%s", err, output, strings.Join(lines, "\n"))
	}

	var shardPatterns []string
	for _, line := range lines {
		if strings.HasPrefix(line, "go test ") && strings.Contains(line, "./internal/ui") && !strings.Contains(line, " -list ") {
			shardPatterns = append(shardPatterns, extractShardPattern(t, line))
		}
	}
	if len(shardPatterns) != 3 {
		t.Fatalf("预期 3 个 UI 分片调用，实际 %d: %v", len(shardPatterns), shardPatterns)
	}

	counts := map[string]int{}
	shardOf := map[string]int{}
	for idx, pat := range shardPatterns {
		if !strings.HasPrefix(pat, "^(") || !strings.HasSuffix(pat, ")$") {
			t.Fatalf("分片 -run 格式异常: %s", pat)
		}
		inner := strings.TrimSuffix(strings.TrimPrefix(pat, "^("), ")$")
		for _, name := range strings.Split(inner, "|") {
			counts[name]++
			shardOf[name] = idx
		}
	}

	wantTests := []string{
		"TestHeavyA", "TestHeavyB", "TestHeavyC",
		"TestMedA", "TestMedB",
		"TestLight1", "TestLight2", "TestLight3",
	}
	for _, name := range wantTests {
		if counts[name] != 1 {
			t.Fatalf("测试 %s 应恰好出现在 1 个分片中，实际 %d 次 (patterns=%v)", name, counts[name], shardPatterns)
		}
	}
	for _, ignored := range []string{"TestStaleRemoved", "BenchmarkUI"} {
		if counts[ignored] != 0 {
			t.Fatalf("%s 不应出现在任何分片中 (patterns=%v)", ignored, shardPatterns)
		}
	}

	heavyShards := map[int]string{}
	for _, name := range []string{"TestHeavyA", "TestHeavyB", "TestHeavyC"} {
		s := shardOf[name]
		if prev, dup := heavyShards[s]; dup {
			t.Fatalf("重测试 %s 与 %s 分到了同一分片 %d (patterns=%v)", prev, name, s, shardPatterns)
		}
		heavyShards[s] = name
	}
	if shardOf["TestMedA"] != shardOf["TestHeavyC"] {
		t.Fatalf("TestMedA 应补入最轻重测试 TestHeavyC 所在分片 (patterns=%v)", shardPatterns)
	}
	if !strings.Contains(output, "ok  \tmcode/internal/ui (3 shards, 8 tests)") {
		t.Fatalf("输出缺少 UI 分片汇总行:\n%s", output)
	}
}
