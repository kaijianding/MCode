#!/bin/bash
# mcode 远程 Windows 测试与安装脚本
#
#   scripts/win_remote.sh sync
#   scripts/win_remote.sh test [go test 参数...]
#   scripts/win_remote.sh install [--no-relaunch]
#
# 通过 SSH 在远程 Windows 机器上同步本地已提交 HEAD 到专用 worktree、运行 go test，
# 或在 macOS 上交叉编译 Windows 安装程序后传输到远程，并通过 Interactive 计划任务静默安装并重启到用户桌面。
# 注意：sync 只同步本地已提交的 HEAD，本地未提交的改动不会同步。
# 所有 ssh/scp 命令均使用 -o ConnectTimeout=5 -o BatchMode=yes，并强制禁用 PTY（-T）以透传远程退出码。
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WIN_HOST="${MCODE_WIN_HOST:-lz-gem12}"
WIN_REPO="${MCODE_WIN_REPO:-D:\dev\MCode}"
WIN_DIR="${MCODE_WIN_DIR:-D:\dev\MCode-remote}"

SSH_OPTS=(-o ConnectTimeout=5 -o BatchMode=yes)

step() { printf '\n==> %s\n' "$1"; }

usage() {
    cat <<EOF
用法: $(basename "$0") <子命令> [参数...]

子命令:
  sync                      将本地已提交 HEAD 同步到远程专用 worktree
  test [go test 参数...]    先执行 sync，再在远程运行 go test -timeout 900s（默认 ./...）
  install [--no-relaunch]   本地交叉编译 windows/amd64 安装程序，sync 后传到远程并静默安装启动
  -h, --help                显示此帮助信息

说明:
  - 本地未提交的改动不会同步，sync 只推送本地当前已提交的 HEAD。
  - 远程测试与安装均在专用 worktree（MCODE_WIN_DIR）中执行，不会改动 MCODE_WIN_REPO 工作区。
  - install 通过注册 -LogonType Interactive 计划任务调用 scripts/relaunch_app.ps1，
    使安装后启动的 MCode.exe 运行在远程用户桌面会话中；加 --no-relaunch 时仅静默安装不重启。

环境变量:
  MCODE_WIN_HOST   远程 Windows SSH 主机名（默认: lz-gem12）
  MCODE_WIN_REPO   远程已有仓库克隆路径（默认: D:\dev\MCode）
  MCODE_WIN_DIR    远程专用 worktree 路径（默认: D:\dev\MCode-remote）
EOF
}

ps_quote() {
    printf "'%s'" "${1//\'/\'\'}"
}

to_scp_path() {
    printf '%s' "${1//\\//}"
}

run_remote_ps() {
    local body="$1"
    local full encoded
    full="\$ProgressPreference = 'SilentlyContinue'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new(\$false)
\$ErrorActionPreference = 'Stop'
$body"
    encoded="$(printf '%s' "$full" | iconv -f UTF-8 -t UTF-16LE | base64 | tr -d '\n')"
    ssh -T "${SSH_OPTS[@]}" "$WIN_HOST" "powershell -NoProfile -EncodedCommand $encoded"
}

do_sync() {
    local local_full local_short bundle_file remote_bundle_win remote_bundle_scp ps_vars ps_body remote_out remote_full remote_short

    command -v git >/dev/null || { echo "错误: 需要 git" >&2; exit 1; }
    command -v iconv >/dev/null || { echo "错误: 需要 iconv" >&2; exit 1; }
    command -v base64 >/dev/null || { echo "错误: 需要 base64" >&2; exit 1; }

    local_full="$(git -C "$ROOT" rev-parse HEAD)"
    local_short="$(git -C "$ROOT" rev-parse --short HEAD)"
    step "打包本地 HEAD（${local_short}）并同步到 ${WIN_HOST}:${WIN_DIR}"

    _SYNC_TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/mcode-win-remote-XXXXXX")"
    trap 'rm -rf "${_SYNC_TMP_DIR:-}"' EXIT
    bundle_file="$_SYNC_TMP_DIR/head.bundle"
    git -C "$ROOT" bundle create "$bundle_file" HEAD >/dev/null

    remote_bundle_win="${WIN_REPO}\\.git\\mcode-remote.bundle"
    remote_bundle_scp="$(to_scp_path "$remote_bundle_win")"
    scp "${SSH_OPTS[@]}" "$bundle_file" "${WIN_HOST}:${remote_bundle_scp}" >/dev/null
    rm -rf "$_SYNC_TMP_DIR"
    _SYNC_TMP_DIR=""
    trap - EXIT

    ps_vars="
\$repo = $(ps_quote "$WIN_REPO")
\$dir = $(ps_quote "$WIN_DIR")
\$bundle = $(ps_quote "$remote_bundle_win")
"
    IFS='' read -r -d '' ps_body <<'POWERSHELL' || true
if (-not (Test-Path -LiteralPath $repo)) {
    [Console]::Error.WriteLine("错误: 远程仓库不存在: $repo")
    exit 1
}
try {
    & git -C $repo fetch -q -f $bundle HEAD:refs/mcode-remote/head
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} finally {
    Remove-Item -LiteralPath $bundle -Force -ErrorAction SilentlyContinue
}
if (-not (Test-Path -LiteralPath $dir)) {
    & git -C $repo worktree add -q --detach $dir refs/mcode-remote/head
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} else {
    & git -C $dir checkout -q --detach --force refs/mcode-remote/head
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    & git -C $dir clean -fdq
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
}
$headFull = (& git -C $dir rev-parse HEAD)
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
$headShort = (& git -C $dir rev-parse --short HEAD)
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
Write-Output "$headFull $headShort"
POWERSHELL

    remote_out="$(run_remote_ps "${ps_vars}${ps_body}" | tr -d '\r\n')"
    remote_full="${remote_out%% *}"
    remote_short="${remote_out#* }"
    printf '远程 HEAD: %s（本地: %s）\n' "$remote_short" "$local_short"
    if [[ "$remote_full" != "$local_full" ]]; then
        echo "错误: 远程 HEAD ($remote_full) 与本地 HEAD ($local_full) 不一致" >&2
        exit 1
    fi
}

do_test() {
    local -a test_args ps_args_items
    local arg ps_args_literal ps_script rc

    if [[ $# -eq 0 ]]; then
        test_args=("./...")
    else
        test_args=("$@")
    fi

    do_sync

    step "在远程 $WIN_DIR 运行 go test -timeout 900s ${test_args[*]}"
    ps_args_items=()
    for arg in "${test_args[@]}"; do
        ps_args_items+=("$(ps_quote "$arg")")
    done
    ps_args_literal="$(IFS=', '; printf '%s' "${ps_args_items[*]}")"

    ps_script="
\$dir = $(ps_quote "$WIN_DIR")
Set-Location -LiteralPath \$dir
\$testArgs = @($ps_args_literal)
& go test -timeout 900s @testArgs
exit \$LASTEXITCODE
"

    set +e
    run_remote_ps "$ps_script"
    rc=$?
    set -e
    exit "$rc"
}

do_install() {
    local no_relaunch=0
    local build_root win_out installer_local installer_name
    local remote_out_dir remote_installer remote_log_path success_marker
    local ps_mkdir ps_install
    local -a installers

    while [[ $# -gt 0 ]]; do
        case "$1" in
            --no-relaunch)
                no_relaunch=1
                shift
                ;;
            -h|--help)
                usage
                exit 0
                ;;
            *)
                echo "错误: install 未知参数 $1" >&2
                usage
                exit 1
                ;;
        esac
    done

    command -v npm >/dev/null || { echo "错误: 需要 npm 才能构建 web 前端" >&2; exit 1; }
    command -v go >/dev/null || { echo "错误: 需要 go" >&2; exit 1; }
    command -v makensis >/dev/null || { echo "错误: 需要 makensis 才能生成 Windows 安装程序（可用 brew install makensis 安装）" >&2; exit 1; }

    build_root="$ROOT/build.noindex/winremote"
    win_out="$build_root/windows-amd64"

    step "清理旧的 Windows 交叉编译目录"
    rm -rf "$win_out"
    mkdir -p "$build_root"

    step "构建 Web 前端（web/ -> internal/webassets/dist）"
    if [[ ! -d "$ROOT/web/node_modules" ]]; then
        (cd "$ROOT/web" && npm ci)
    fi
    (cd "$ROOT/web" && npm run build)

    step "交叉编译 Windows 安装程序（windows/amd64）"
    (cd "$ROOT" && go tool mygo build -platform windows/amd64 -o "$build_root" -skip-notarize)

    shopt -s nullglob
    installers=("$win_out"/*-setup-*-amd64.exe)
    shopt -u nullglob
    if [[ ${#installers[@]} -ne 1 ]]; then
        echo "错误: 期望在 $win_out 找到 1 个安装程序，实际 ${#installers[@]} 个" >&2
        exit 1
    fi
    installer_local="${installers[0]}"
    installer_name="$(basename "$installer_local")"
    printf '安装程序: %s\n' "$installer_local"

    do_sync

    remote_out_dir="${WIN_DIR}\\build.noindex\\winremote"
    remote_installer="${remote_out_dir}\\${installer_name}"
    remote_log_path="${remote_out_dir}\\relaunch.log"

    step "上传安装程序到 $WIN_HOST:$remote_installer"
    ps_mkdir="
New-Item -ItemType Directory -Force -Path $(ps_quote "$remote_out_dir") | Out-Null
"
    run_remote_ps "$ps_mkdir"
    scp "${SSH_OPTS[@]}" "$installer_local" "${WIN_HOST}:$(to_scp_path "$remote_installer")" >/dev/null

    if [[ $no_relaunch -eq 1 ]]; then
        success_marker="安装完成"
        step "通过计划任务（-LogonType Interactive）静默安装（不重启）"
    else
        success_marker="已重新启动 MCode"
        step "通过计划任务（-LogonType Interactive）静默安装并启动到用户桌面"
    fi

    ps_vars="
\$winDir = $(ps_quote "$WIN_DIR")
\$installer = $(ps_quote "$remote_installer")
\$logPath = $(ps_quote "$remote_log_path")
\$successMarker = $(ps_quote "$success_marker")
\$noRelaunch = $no_relaunch
"
    IFS='' read -r -d '' ps_body <<'POWERSHELL' || true
$relaunchScript = Join-Path $winDir 'scripts\relaunch_app.ps1'
if (-not (Test-Path -LiteralPath $relaunchScript)) {
    [Console]::Error.WriteLine("错误: 缺少 $relaunchScript")
    exit 1
}
$defaultInstallDir = Join-Path $env:LOCALAPPDATA 'Programs\MCode'
Remove-Item -LiteralPath $logPath -Force -ErrorAction SilentlyContinue

$argParts = @(
    '-NoProfile',
    '-ExecutionPolicy', 'Bypass',
    '-File', "`"$relaunchScript`"",
    '-Installer', "`"$installer`"",
    '-Identifier', 'com.miniers.mcode',
    '-DefaultInstallDir', "`"$defaultInstallDir`"",
    '-LogPath', "`"$logPath`""
)
if ($noRelaunch -eq 1) {
    $argParts += '-NoRelaunch'
}
$taskArgs = $argParts -join ' '
$taskName = 'MCodeRemoteInstall'
$action = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument $taskArgs
$principal = New-ScheduledTaskPrincipal -UserId $env:USERNAME -LogonType Interactive
Register-ScheduledTask -TaskName $taskName -Action $action -Principal $principal -Force | Out-Null

$status = 'timeout'
$logText = ''
try {
    Start-ScheduledTask -TaskName $taskName
    $deadline = (Get-Date).AddSeconds(360)
    $stoppedGrace = 0
    while ((Get-Date) -lt $deadline) {
        if (Test-Path -LiteralPath $logPath) {
            $logText = [IO.File]::ReadAllText($logPath, [System.Text.UTF8Encoding]::new($false))
            if ($logText -like "*$successMarker*") {
                $status = 'ok'
                break
            }
            if ($logText -like '*错误:*') {
                $status = 'error'
                break
            }
        }
        $task = Get-ScheduledTask -TaskName $taskName -ErrorAction SilentlyContinue
        if ($task -and $task.State -ne 'Running') {
            $stoppedGrace++
            if ($stoppedGrace -ge 3) {
                $status = 'stopped'
                break
            }
        } else {
            $stoppedGrace = 0
        }
        Start-Sleep -Seconds 1
    }
} finally {
    Unregister-ScheduledTask -TaskName $taskName -Confirm:$false -ErrorAction SilentlyContinue
}

if ([string]::IsNullOrEmpty($logText) -and (Test-Path -LiteralPath $logPath)) {
    $logText = [IO.File]::ReadAllText($logPath, [System.Text.UTF8Encoding]::new($false))
}
if (-not [string]::IsNullOrEmpty($logText)) {
    Write-Output ($logText.TrimEnd("`r", "`n"))
}
if ($status -ne 'ok') {
    [Console]::Error.WriteLine("错误: 远程安装未完成（状态: $status）")
    exit 1
}
POWERSHELL

    run_remote_ps "${ps_vars}${ps_body}"
}

if [[ $# -eq 0 ]]; then
    usage
    exit 1
fi

case "$1" in
    sync)
        shift
        if [[ $# -gt 0 ]]; then
            if [[ "$1" == "-h" || "$1" == "--help" ]]; then
                usage
                exit 0
            fi
            echo "错误: sync 不接受额外参数" >&2
            exit 1
        fi
        do_sync
        ;;
    test)
        shift
        if [[ "${1:-}" == "-h" || "${1:-}" == "--help" ]]; then
            usage
            exit 0
        fi
        do_test "$@"
        ;;
    install)
        shift
        do_install "$@"
        ;;
    -h|--help)
        usage
        exit 0
        ;;
    *)
        echo "错误: 未知子命令 $1" >&2
        usage
        exit 1
        ;;
esac
