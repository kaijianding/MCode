# 历史 Bug-Fix 提交与 Property Test 不变量映射台账

> 本文档基于 `git log --first-parent` 实时全量审计生成（共扫描 `1664` 个主干提交，识别出 `439` 个历史问题修复与防回归加固提交），将每条提交按主责模块与故障域映射到 11 个不变量家族（`F01`–`F11`）。

## 1. 不变量家族总览（F01–F11）

| 家族 | 覆盖缺陷域 | Property Test / Fuzz 文件 | 纳入提交数 |
| :--- | :--- | :--- | ---: |
| **F01** | 安全门禁、路径逃逸、敏感路径与密钥脱敏 | `internal/agent/gate/gate_prop_test.go`<br>`internal/redact/redact_prop_test.go`<br>`internal/agent/tools/path_prop_test.go` | 38 |
| **F02** | Diff/Patch 解析、文件替换与工具编排原子性 | `internal/agent/tools/patch_prop_test.go`<br>`internal/git/diff_prop_test.go`<br>`internal/ui/timeline_diff_bench_test.go` | 18 |
| **F03** | SQLite 迁移、查询索引、Retention 与 Config 缓存隔离 | `internal/store/store_prop_test.go`<br>`internal/config/config_prop_test.go` | 22 |
| **F04** | 加密备份容器、快照与本地数据恢复安全性 | `internal/backup/backup_prop_test.go` | 1 |
| **F05** | Turn/Stream 生命周期、ACP 协议帧与单调序号不变量 | `internal/remote/stream_prop_test.go`<br>`internal/remote/turn_lifecycle_prop_test.go`<br>`internal/providers/acp/protocol_prop_test.go` | 44 |
| **F06** | Swarm 状态机、Kanban 看板派生与 Frontdesk 请求路由 | `internal/swarm/swarm_statemachine_prop_test.go`<br>`internal/kanban/kanban_statemachine_prop_test.go`<br>`internal/frontdesk/frontdesk_prop_test.go` | 25 |
| **F07** | 并发调度、Worktree 生命周期、Codex 协议与 Generation 守卫 | `internal/swarm/concurrency_prop_test.go`<br>`internal/providers/codex/client_prop_test.go`<br>`internal/git/worktree_prop_test.go`<br>`internal/ui/generation_prop_test.go` | 48 |
| **F08** | 断线重连游标补发、增量流快速路径与 Web RPC | `internal/remote/replay_prop_test.go`<br>`internal/ui/accounting_links_prop_test.go`<br>`internal/ui/timeline_fastpath_prop_test.go`<br>`web/src/services/rpc.prop.test.ts` | 14 |
| **F09** | UI 响应式生命周期、会话切换清白与队列/通知隔离 | `internal/ui/ui_lifecycle_prop_test.go`<br>`web/src/components/uiGuards.prop.test.ts` | 125 |
| **F10** | 视口几何夹取、时间线增量/链接识别与粘贴统计边界 | `internal/ui/ui_geometry_prop_test.go`<br>`web/src/utils/utils.prop.test.ts` | 58 |
| **F11** | 终端状态/快照清洗、CLI Shim 与外围/像素非自动化边界 | `internal/clishim/shim_prop_test.go`<br>`internal/ui/terminal_state_prop_test.go` | 46 |

## 2. F11 显式非目标与外部环境边界

下列类别问题受限于外部原生窗口系统、GPU 渲染管线或真实宿主环境，**不纳入确定性 Property Test 自动断言范围**（仍由对应手工或视觉测试/门禁守卫看护）：
- **纯视觉/像素/主题配色细节**（抗锯齿、阴影透明度、图标 SVG 路径、字体字重微调）
- **操作系统宿主弹窗与系统权限桥接**（macOS TCC / Keychain / LaunchServices / `osascript` / Windows 注册表）
- **真实第三方 CLI 外部进程行为**（真实 `claude` / `codex` 二进制交互、网络远端 API 限流）

## 3. 全量提交明细映射（按家族归类）

### F01: 安全门禁、路径逃逸、敏感路径与密钥脱敏（38 条）

- 覆盖测试：`internal/agent/gate/gate_prop_test.go`, `internal/redact/redact_prop_test.go`, `internal/agent/tools/path_prop_test.go`

- `e2eb77050` 修复 Windows 测试兼容性并提升稳定性
- `aa148eb94` feat: 恢复命令测试适配 Windows 路径（harness + ui 侧栏）; gate 反斜杠转义点号误判、store 权限断言、c…
- `31fd172b7` 在 git diff 中加入 --full-index 固定完整哈希 - git diff --cached --binary 追加 --full-index，index 行使用完整 blob 哈希，补丁字节不随仓库对象数增长而变化，可跨时间按字节比较 - 新增 TestDiffCachedBinaryFullIndex：验证补丁中 index 行为完整哈希，且连续两次生成结果字节一致 - approveMerge 读取暂存补丁失败时区分临时与永久错误：临时错误直接返回等待下次重试，永久错误标记 ReviewNeedsHuman 并落盘通知 - 审查通过后若暂存补丁与获批补丁不一致，用当前补丁重新进入审查：非 human 档重进 L0 并复位上一轮调度字段，human 档且无验收命令时转人工重审 - Tick 重试批准合并遇到永久错误时，仅在仍处待合入等待态且未重进审查时置为 ReviewNeedsHuman 并通知，避免覆盖刚重入 L0 的状态 - 新增补丁变化重审测试：覆盖非 human 档重进 L0 与 human 档转人工两条路径
- `c2a6afad3` 为 GetDiff 的 turnPaths 回退结果添加调用内缓存
- `79547fe77` 修复二进制文件预览按钮的渲染 IO 判断 - 在 fileManagerTab 及快照中新增 binaryLocal 字段，读取完成时一次性判定文件是否为本地路径 - 渲染二进制预览时改用 tab.binaryLocal，避免每帧调用 os.Stat 造成渲染期 IO - 切换类型（文件被改写为二进制）时同步更新 binaryLocal - 新增测试验证渲染不再触发磁盘读取，以及非本地文件不显示「用默认应用打开」按钮
- `aac86ee8d` 修复凭证检测对花括号展开与转义 .env 的误判
- `b08ef744f` 修复 mygo 就绪后崩溃日志被重定向到 PathLogs 的问题
- `a1e8231fc` 将打开方式与最近下载的应用探测移出渲染路径，改为后台异步加载 - 打开方式列表与最近下载改为内存缓存，缓存未命中或超过 TTL 时仅派发一次后台 goroutine 扫描，完成后调用 s.invalidate() 触发重绘，避免渲染过程中同步执行 os.Stat / os.ReadDir - 缓存引入代数（generation）机制，clearOpenInAppsCache 与 clearDownloadsCache 可使在途扫描结果失效，防止写入过期数据 - 默认编辑器打开逻辑优先读取新鲜缓存，未命中时同步回退探测，保证行为不回退 - 草稿线程提及图标由 emoji 替换为 IconMessageSquarePlus，分支上游已删除提示由 ⚠ 替换为 IconAlertTriangle - 测试改用 waitFor 等待异步加载完成，统计计数改用 atomic.Int32 保证并发安全
- `abbbb848d` 对 worktree 扫描与清理按共享 git 目录去重 - worktreeRepoRoots 按 git common dir（含符号链接解析）去重，保留首个仓库根 - ScanWorktrees 与归档页扫描以 Clean 后路径去重，避免重复条目 - 抽出 GitCommonDir 并复用 MainRepoRoot；归档区块标题支持按入口关闭避免重复 - 勾选清理所选项后调用 c.Invalidate() 刷新 UI - 新增 ScanWorktrees 去重及 checkbox 交互相关测试
- `8fe7be76e` 修复 Resume 命令生成：加引号可执行文件路径并同步会话摘要清空
- `c6f3b932e` 修复终端状态快照与标签生命周期管理 - 归档/删除会话时调用 closeThreadTerminals 统一关闭终端并按需保留或移除磁盘快照 - 终端进程退出前先抓取回滚输出保存到 lastOutput，避免置空 term 后快照丢失内容 - 终端标签恢复改为后台异步执行（restoring/restored 状态跟踪），避免在渲染调用栈中同步做 IO - 减少动效时禁用终端光标闪烁，降低无谓重绘 - 终端链接识别排除含 "scheme://" 的 URI 误判为本地路径 - 搜索条布局改用 Grow/Shrink 弹性收缩，文本与按钮不再被截断
- `2e169e14f` 提取只读判定为 readOnlyAutoAllow 并在 plan 回合自动放行 - 将原有的非敏感只读放行判定（ReadOnly 标记、只读 shell 命令、只读 MCP 工具）提取为 readOnlyAutoAllow 函数，供多处复用 - plan 交互回合只调研不实施，只读操作不再弹出审批卡打断用户，修复 agy 在 plan 模式下仍为只读命令发审批的问题 - 新增 TestThreadApproverPlanReadOnlyAutoAllow 覆盖 plan 下只读命令与工具自动放行、写命令照旧弹卡、build 模式行为不变 - 新增 TestPlanReadOnlyRealCommands 记录真实命令在当前只读规则下的判定结果，防止规则被悄悄收紧或放宽 - 测试辅助函数拆分出 probeApprovalSummary，支持传入自定义会话摘要（含 InteractionMode）
- `83e38ef6d` 修复写范围提取误将参考路径计入冲突
- `43bd4b2f1` 为 swarm 设置函数添加基于文件修改时间的缓存，避免热路径重复解析 config.json
- `065db9589` 支持 Agy Agent 的交互提问、读文件事件修正与回合失败检测 - 将 `session/request_permission` 中 `interaction_` 前缀的工具调用转发给交互器，构建问题与选项并回传选择或取消结果 - 为 Agy 读取文件场景引入 pendingTools/pendingOrder/earlyReads 跟踪，将客户端侧提前完成的 `fs/read_text_file` 请求匹配到对应工具调用并补发 ToolEnd 事件，抑制重复的 tool_call_update - 通过 `agyCommand`、`agyReadPath` 等辅助函数适配 Agy 的命令解析与读取路径识别 - 启动时定位 Agy 会话 SQLite 数据库并记录起始步骤索引，回合结束后通过 `agyTurnFailure` 检测隐藏错误（如配额耗尽）并作为回合失败返回 - 扩展 fake ACP 测试服务器，覆盖 Agy 交互提问、客户端提前读取及多种回合结果（成功/旧数据/错误/跳过）场景，并新增 sqlite 依赖用于测试
- `20c4b5efa` 修复工具文件路径解析仅限读写类工具
- `69b0f0759` 支持符号链接创建失败时回退为普通文件写入 - 将 os.Symlink 抽取为可替换的 symlink 变量，便于测试注入 - 符号链接创建失败时，与 git 在 core.symlinks=false 下的行为一致，将链接目标作为内容以 0o644 权限写入普通文件 - 新增测试验证 symlink 不可用时恢复为普通文件且内容正确
- `9b849b3bd` 修复 UI 沙箱测试中 macOS TMPDIR 尾斜杠导致的路径错误
- `2288d4af5` 修复测试中对 HOME 路径的硬编码假设
- `d8b3ccfe3` 修复外部 MCP 删除测试中的权限断言与路径转义问题
- `d976f5d54` 增强 MCODE_DATA 路径保护的跨平台兼容性
- `adc6b1da7` 修复 worktree 测试中因符号链接导致的路径不匹配问题
- `4d0a9e8c0` 修复 App.Close 未关闭日志文件句柄的问题 - Open 打开日志文件后，将句柄与当时的日志输出记录到 App，供 Close 使用 - Close 在 store 关闭后把日志输出切回 stderr，再关闭日志文件，避免 Windows 上句柄未释放导致文件无法改名 - closeLog 仅在当前日志输出仍指向该 App 的 writer 时才切换，避免误关后续 Open 接管的输出 - Open 失败路径通过 defer closeLog 清理已打开的日志文件并恢复日志输出 - 新增 TestCloseReleasesLogFile 验证 Close 后日志输出切回且文件句柄已释放
- `024aae57d` 修复发布脚本测试在 Windows 下的路径分隔符差异
- `d03fcc6f2` 修复 git diff --no-index 输出中带引号路径未被改写的问题
- `43a5e0180` 修复 gate 敏感路径检查在 Windows 下的路径分隔符兼容问题
- `6fd015144` 将 MCODE_DATA 自定义数据目录纳入沙箱与门控保护 - gate：controlPaths 与 mcodeConfigJSON 新增 MCODE_DATA 环境变量指向的目录，作为受保护路径 - darwin 沙箱：只读模式下禁止读取 MCODE_DATA 目录下的一级 JSON 文件，防止迁移后的凭据泄露 - 路径经 filepath.Clean 与符号链接解析处理，避开默认 ~/.mcode 目录的重复保护 - 新增 data_dir_test 与沙箱用例，覆盖默认目录保护、自定义目录保护及嵌套 JSON 不受限的场景
- `3317bc029` 重构 Windows shell 查找并支持取消整个进程树 - 将 findBash、gitBashFor、isWSLLauncher 移入 loginenv.GitBash，供 shell 与 procattr 复用 - procattr 的 Windows shell 支持依次回退 Git Bash、pwsh.exe、powershell.exe - Windows 上通过 taskkill /T /F 实现 ctx 取消时终止整个进程树，并设置 WaitDelay 兜底 - claude 探测改用 loginenv.LookPath 并解析为绝对路径，探测结果回写 claudeBin - commandcode 默认二进制优先经 ResolveBinary 解析为绝对路径 - gate 判断命令绝对路径目录时改用 path.Dir，避免 Windows 路径分隔符导致误判
- `b3284095e` fix: 修复 agent 包失败测试并格式化; 修复 gate 只读回归、凭证匹配与 shell 竞态; Claude 4.6 effort…
- `3a98bac43` fix: 修复 LLM 协议层：adaptive thinking、thinking 块回传、流空闲超时、错误分类; 修复引擎主循环：缓存口径…
- `bb5caa8cd` fix: 修复：只读门禁漏洞与引擎问题; 修复：前台记忆双写与队列问题; 修复：看板决策卡、删除与取消; 修复：总管会话卡顿与决策卡界面
- `c7705b9b7` feat: 阶段 4-B：异步 panic 边界、后台任务归属与取消收尾; 阶段 4-C：只读模式在引擎门禁内直接拒绝写工具; 阶段 4-A：…
- `2d587236d` feat: 修复执行槽统计并格式化阶段 1 代码; 重写 internal/frontdesk 为可读的 Go 代码; 硬锁补漏：Codex …
- `dc1afe231` feat: gate：工作目录在 ~/.mcode 内时不误判控制面; 内置引擎只读工具并行执行（第三次）; web_fetch 工具实现（第…
- `a3e67b3c5` feat: agent/llm：消息类型与 OpenAI 流式客户端; agent/tools：pi 兼容的文件工具; agent/shell…
- `00390b859` fix: Fix release.sh root check on macOS symlinked paths
- `adad3b628` feat: 备份编排、密钥清单与启动恢复钩子（重派）; 设置页备份与恢复 UI 和项目路径失效标记（重派）; gofmt 四个备份相关新文件
- `b1a203091` feat: 修正：敏感 Reason 不当文字显示 + gofmt; 权限四档并三档：后端与配置迁移; 权限四档并三档：界面; 权限四档并三档…

### F02: Diff/Patch 解析、文件替换与工具编排原子性（18 条）

- 覆盖测试：`internal/agent/tools/patch_prop_test.go`, `internal/git/diff_prop_test.go`, `internal/ui/timeline_diff_bench_test.go`

- `6c872947d` 支持404文本生成跨家族回退并完善CLI与蜂群回退
- `22bd2a4a0` 用工具入参合成改动以兜底时间线评审视图
- `84d105b45` 修复会话切换后改动缓存未按新增消息失效的问题
- `1025ad3bd` 修复 Inspector 读取 Open 状态的竞态并为加载 Diff 添加超时 - renderInspectorBody 中对 st.Open 的读取改为加锁后读取，避免与并发写入产生数据竞争 - loadToolDiff 构建的 context 增加 30 秒超时并 defer cancel，防止请求无限挂起 - 新增并发读写测试验证 renderInspectorBody 与 inspectorSelect/inspectorClose 并发时的安全性 - 新增测试验证 loadToolDiff 传入 Diff 的 ctx 携带 Deadline
- `6b157d3fa` 将循环呼吸动效改为 Draw 级重画，避免持续重建组件树
- `006ea6e21` 修复改动文件卡片状态每 2 秒闪一次 (#11)
- `84f61bb58` 为工具输出与时间线预览增加折叠展开和稳定标签能力 - 抽取通用 previewLines/previewToolOutput 工具，统一 diff 与工具输出的行数预览逻辑 - diff 展开按钮改为切换式（展开 N 行 / 收起），并新增 WorkEntryOutput 组件对 read/search 工具输出做预览折叠 - 新增 useStableLabel 钩子，运行中的工作记录标题至少停留 150ms 再切换，避免高频跳动 - 补充 previewLines 与 ToolEntryDiff 的测试
- `a5a0ee23a` 修复测试中动效未完成导致的点击与断言问题 - 在多处测试等待后调用 finishUnfold，避免展开动画未结束时点击失败 - 溢出侧栏测试改为等待「会话1出错」以匹配实际渲染内容 - 新增测试验证会话箭头逐步旋转动画及减少动效下压缩建议、跳到最新立即出现且不请求帧
- `1fe3a3595` 修复 git 索引锁残留问题并在取消时终止子进程
- `306dc8b24` feat: 头部/改动卡/冲突视图：worktree 过滤、↑↓、本轮 diff 直达、AI 解决直接发送、全部选边
- `3e95a2d74` feat: Git 面板·diff：hunk/行级暂存与冲突解决视图
- `4f03eefb5` feat: P2.3 安全 hunk 回滚（含 review_diff_view 字号修复）; P3.3 截图与元素标注统一为附件; P3.4…
- `119a0e6b7` feat: 修复模型拖动松手偏移与忙碌循环测试; 动效 M7：其余加载入口收口与设置搜索高亮
- `5ce4f1423` feat: app 窗口兜底、Magpie effort 钩子、shell 过滤密钥环境变量; 引擎主循环：摘要提示、压缩口径、窗口未知、重复…
- `c5b427736` fix: 修复：app 测试编译、ResolveClient 透传 ctx、独立服务模型发现; 重构：AmendTask 改用显式的整任务替换…
- `e147e71d7` feat: 文本生成与审查在缺 CLI 时回退 mcode + default 占位模型; 能力表补 mcode：插话队列、MCP 菜单、人设…
- `81616d1e1` feat: 代码块复制按钮; 输入框粘贴拖放附件与输入法兜底; diff 展开全部与审批快捷键; 流式输出按帧合并渲染
- `16a7cbda4` feat: 修复 TestLocalFileLinkContextMenu; 时间线接入 HoldPlace 与 Revealed; 设置页分…

### F03: SQLite 迁移、查询索引、Retention 与 Config 缓存隔离（22 条）

- 覆盖测试：`internal/store/store_prop_test.go`, `internal/config/config_prop_test.go`

- `9ff95ddea` fix: 修复网页语言设置连上后不重新读取
- `668860867` 修复服务器关机流程与多处健壮性问题
- `80439c2dd` fix: 通知支持 Webhook 推送并修复截断旧测试
- `a6e32a410` 修复测试中的并行竞争与不稳定断言
- `e6e826115` 支持子代理档位的 FallbackEffort 兜底强度 - resolveBeeRuntime/effectiveBeeRuntime 新增 fallbackEffort 参数，effort 缺省时先按默认 Provider/Model 回退设置中的 DefaultEffort，仍为空再回退 FallbackEffort - startSingleBee 与 TierPreview 传入 spec/cfg 的 FallbackEffort，档位预览与真实派发共用该兜底规则 - planEntry 组装派发条目时透传 cfg.FallbackEffort - 未配模型的档位自带 Effort 仅作兜底，设置了子代理默认强度或会话/派发显式指定时优先级更高；档位自带模型时仍保留档位自身的 Effort - 同步更新相关注释与测试，新增 TestDefaultEffortOverridesTierEffort 覆盖各优先级场景
- `042a55fe8` 修复测试中回填迁移版本的推导方式，避免依赖迁移总数
- `f054750b9` 修复活动区间查询读取过多工具输出的问题
- `1ccdcfe38` 将 Swarm 助手会话回填改为一次性迁移 - 在 migrations 中新增一条 SQL 迁移，回填历史 bee 会话的 parent_thread_id 与 is_helper - 移除 migrate 中的 backfillSwarmLeadHelpers 函数及其调用，避免每次启动重复执行 - 回填仅处理 parent_thread_id 为空的会话，且对重复 threadId 只取最早一条 lead 记录 - 调整测试：通过回退 user_version 并重新 Open 模拟旧库升级触发迁移 - 新增测试验证新库重启后不会对后续写入的数据重复回填
- `433eb1255` 修复预整理提前返回时未释放数据库连接导致句柄泄漏
- `46e1423f2` 修复测试以兼容 Windows 平台
- `9dd8c18c3` 修复多个测试在 Windows 上的兼容性问题
- `f6978918c` 修复测试以兼容 Windows 平台
- `99f5d6f1c` feat: 修 remote/app 新测试编译错误并跑通 + Subscribe 小修正; 数据目录主宿主锁：只由持锁进程做启动清扫与轮次对…
- `e9ba743a6` fix: 主题 config 层：数据模型、迁移 v12、校验修复、辅助方法、导入导出
- `e08115f08` feat: 修复重置测试文案并给依赖开关加置灰; 删除 swarm Manager.BeesHidden 死代码
- `73e0c33b8` feat: 修复全仓库 gofmt; 给 Windows taskkill 补超时
- `a9099463e` feat: 给 provider 子进程与外部调用补超时; 限制解压与图片解码的内存上限; 修复后台协程生命周期与 agy 凭据覆盖; 清理前…
- `8f637cf1c` feat: 修复：Magpie 迁移丢 Key 与 Anthropic 环境变量 Key; 清理：旧总管与旧设置的残留; 修复：总管消息附件锁…
- `03b4cb636` feat: 附件上限可配置 + 修复从其他 app 粘贴图片; 拖拽文件到整个聊天区都能添加附件
- `983883786` fix: 提问取消时结算留痕并修正卡片标题
- `f72839ea4` fix: 修正新默认值导致的测试失败并 gofmt
- `087a517f1` fix: 修复：测试断言、gofmt、web 类型、omp 子代理回退

### F04: 加密备份容器、快照与本地数据恢复安全性（1 条）

- 覆盖测试：`internal/backup/backup_prop_test.go`

- `cc23b1fc2` 修复 Windows 平台兼容性问题

### F05: Turn/Stream 生命周期、ACP 协议帧与单调序号不变量（44 条）

- 覆盖测试：`internal/remote/stream_prop_test.go`, `internal/remote/turn_lifecycle_prop_test.go`, `internal/providers/acp/protocol_prop_test.go`

- `f5cad990e` 提取 /goal 前缀处理并修复计划模式与停止清理
- `03098a9b6` 修复 ACP 响应关闭测试的管道同步问题
- `d5aec6baf` 修复一次性会话取消后进程仍常驻
- `b9978b757` 修复 ACP 后台任务回退绑定过早任务的问题
- `52c583d09` 修复 worktree 项目解析并清理残留项目
- `d186b77da` feat: 修 CRLF 文件无法回退与 Windows 后台任务日志不可用
- `560e7ae97` 修复 MCP 密钥保留与默认档位回退，增强启动清理与回执持久化
- `534bdecb7` 修复流式消息重挂载后重播整段文本的问题 - 在 chatState 中新增 revealFrame 帧计数，每次渲染主/子会话时间线时递增 - takeStreamReveal 通过 lastFrame 与当前帧号检测跳帧：流式消息滚出视口被卸载再滚回重新挂载时，首帧返回 false 由 View 一次铺满当前全文，下一帧起恢复逐字揭示 - 连续每帧渲染时不会误判为重新挂载 - 新增 TestTakeStreamReveal_RemountShowsAtOnce 覆盖新消息首帧、连续帧、跳帧重挂载及后续帧恢复等场景
- `10c082120` 修正 ACP usage_update 不再计费上下文并统一 agy bee 累计判定
- `e6070e39e` 修复 ACP usage_update 花费丢失问题并在用量事件中持续携带
- `af8222b61` 修复会话累计花费跨进程重置后的重复/漏算问题
- `af8c1b573` 优先按 key 配对上的 _other 伴随字段，避免描述变化导致失败 - 在 handleElicitation 中新增基于 `<id>_other` 命名约定的伴生字段配对逻辑 - 仅当 `_other` 字段为自由文本（无 enum/oneOf/anyOf）且基础字段有选项时才配对 - key 配对失败时回退到原有的 description 前缀匹配机制 - 提取 isFreeformString 辅助函数，统一自由文本类型判断 - 新增 TestACPElicitationFoldsOtherCompanionByKey 测试验证按 key 配对行为
- `d2180d6e4` 修正 statOnly 模式下重命名文件在 filesChanged 中的重复记录
- `d99f79a3d` 支持通过 threads.update 设置子代理账号并修正额度在用推断 - 为 threads.update 新增 swarmBeesAccount 参数，支持远程端显式设置或清空 agy 子代理账号 - 抽取 setThreadBeesAccountLocked 统一校验与写穿逻辑，供 SetThreadBeesAccount 与 UpdateThread 复用 - 线程摘要新增 accountID 字段，Schema 同步补充账号唯一标识说明 - 额度在用推断调整：agy 与 codex 不再按额度变动标记在用账号 - readComposerQuota 改用 switch 分支组织 codex 与 claude 的额度读取逻辑，失败时返回未知额度卡片而非直接中断
- `fab8e2a42` feat: 检测 agy 会话后端 502 卡死并可重试
- `6baaec08c` 修复后台任务标记仅对命令工具生效，避免误识别文件回显内容
- `ec2177f50` 修复 Agy 取消竞态：应答已到达时优先返回而不发送 session/cancel
- `24cf6a06c` 修复 Agy 在 plan 回合下全权限档位未生效的问题
- `2413df73c` 修复 ACP 非规划回合不应切换会话模式的断言
- `d7dabdb08` 修正 ACP 审批取消应答与认证方法选择
- `8353e1197` 修复 agy 计划模式续跑时权限档位未生效的问题
- `d8d91ef13` 修复允许 helper 线程处理自发轮次通知 - handleUnsolicitedTurn 不再因 td.isHelper 提前返回，helper 线程也能开启自发通知轮次 - 补充测试：验证 helper 线程的自发轮次 Turn.Attach 为真且输出落进线程消息
- `18800df0f` 修复 ACP 回复等待期未计入本轮开始时间导致提前失败
- `eaac5e7fe` 支持 ACP 驻留进程Attach 模式下的自发回复检测 - 驻留进程启动时注册常驻通知处理器，用于在 Attach 等待期间捕获 session/update - Attach 且复用会话时，等待静默窗口（3 秒无更新）并扫描 transcript 识别后台任务转为自发回复（spontaneous），跳过 session/prompt 调用 - 记录 pendingTool 的 background 标记，仅扫描最近一个非后台 pending 工具，避免重复扫描 - 将 transcript 位置（agyTranscriptPosition）缓存至进程对象，Attach 复用会话时从上次偏移继续扫描 - 通知处理器改为按需挂载/卸载（onNotification），非 Attach 轮次行为不变 - 重构测试假进程：提取 fakeACPHoldRecords、appendFakeACPHoldTask、writeFakeACPHoldLog 辅助函数，新增 feature_hold_spontaneous 场景覆盖
- `fe55512ce` 在后台任务结束时使用事件输出作为兜底
- `6ea26d3e3` 兼容 agy 1.5.x 会话库迁移至 antigravity-cli 目录
- `d9b588be5` 为 ACP Harness 增加 Close 方法以优雅关闭常驻进程 - acp Harness 新增 Close：标记 closed 并立即回收空闲常驻进程，清除待上报的后台任务结果；忙碌进程在轮次收尾时自然回收并关闭会话 - 关闭后抑制后台任务监听与未请求输出通知，避免向已关闭实例投递回调 - agy Harness 实现 Close：转发关闭内部 ACP Harness 并清空 acpAccounts 映射 - 补充空闲与忙碌场景下的 Close 行为测试
- `0e581dff6` 修复 ACP 轮末任务对账遗漏排队完成事件的问题
- `27639007c` 优化 ACP 会话恢复报错提示并防止删除使用中的账号
- `a3ddec8a7` 格式化 struct 字段对齐并修正字符串拼接空格 - 对齐 fakeBackend、memoryThread、FakeClient 结构体字段的类型与名称 - 修正 sidebar 中字符串拼接运算符两侧多余的空格
- `4258c4d5c` 将大体积工具输出写盘移出锁外并修复分块读取多字节字符
- `7c4287bec` 优化 ListThreads 过滤逻辑避免不必要的摘要构建
- `e36681ec6` 跳过未变更的模型配置以避免重复设置
- `1020c7a3a` 修复 ACP 工具调用事件处理并放宽 agy 的 MCP HTTP 能力检查
- `90dae9126` 修复排队续跑时空闲摘要误报会话完成的问题
- `a024c4d1e` 在看板会话创建时直接初始化标题与父子关系 - StartSession 通过 threadInit 将标题、父线程 ID 与 IsHelper 传入 createThread，建会话即完成初始化 - 移除创建后单独回写标题的逻辑（更新内存摘要与 UpdateThreadTitle），避免首次发布携带默认标题 - 新增测试验证子会话首次发布的摘要与持久化记录均包含正确的标题、父线程与 IsHelper 信息
- `3a39d8f16` 统一回合完成块与折叠尾部用时口径并修复首轮判定 - 将完成块用时提取为 turnFinishedDuration，优先取权威起止时间的墙钟时长，TokenUsage.DurationMs 仅作速度分母回退，保证折叠前后与重启前后一致 - 修正首轮判定：turnIndex 为 0 是有效轮次，仅负数视为轮次缺失，避免首轮不统计工具调用与改动文件 - 抽取 turnWorkFooterText 统一展开体尾部拼装逻辑，复用完成行的用时与速度口径 - 补充首轮统计与墙钟用时的单元测试
- `0bbe5e4da` 合并 mcode/kanban-48073a77：修复看板卡死、决策卡、等待与重试，总管上下文与重置入口，回复区焦点条与未读，通知按会话判断，并拆分三个超大文件
- `dc55a7d97` feat: Claude resident：等待审批时暂停看门狗、带挂起审批的进程不复用、修正超时文案; remote：待答提问时普通新消息改…
- `11f9cf512` test: 修正 turnEmitter 并发测试的事件构造
- `211b38864` fix: 修复：模型元数据回归与引擎残留; 修复：前台与适配层残留问题; 修复：看板失败原因、清理与改答; 修复：总管远程与界面残留
- `de7033c18` feat: 2.4：统一 ProviderModels、列表与模型选择器; 3.1：Magpie 端点全量目录与 mcode 兼容投影
- `2fb108d07` feat: AGY：成功终态优先于收尾退出错误，并补退出日志; 后端：崩溃恢复分支记录原始错误
- `d13fed9e5` feat: 修复后台任务浮层 UI 的 panic 与守护测试; Claude 常驻进程：支持 stop_task 停止后台任务; 后端与协议…

### F06: Swarm 状态机、Kanban 看板派生与 Frontdesk 请求路由（25 条）

- 覆盖测试：`internal/swarm/swarm_statemachine_prop_test.go`, `internal/kanban/kanban_statemachine_prop_test.go`, `internal/frontdesk/frontdesk_prop_test.go`

- `ee9ff82f2` 修复自动化运行记录与 Git 状态刷新
- `f72e640e0` 区分用户手动中断与系统中断的收尾策略 - 手动中断不再发送续跑追问，直接转 needs_approval 并创建决策卡 - 仅系统中断（重启或看门狗救援）触发续跑追问，并在续跑发出后清除 WatchdogInterrupted 标记，避免用户再次手动中断时被误判为系统中断 - 中断决策卡选项 A 文案由「重新执行」改为「继续执行」 - 调整 decideFinished 对总管 owner 任务手动中断的处理逻辑，补充相关单元测试
- `6ead7e452` 修复中断会话回执收尾流程的漏洞
- `ac776f90a` 将旧会话运行检查下沉到启动流程并防止总管队列被暂停 - 新增 ErrSessionStillRunning，在 startTaskInternal 内基于 TaskExecuting 统一拦截旧会话仍在运行的任务，替代调度器中零散的重复检查 - MoveTask 与 CancelGoal 在取消任务前若会话仍在执行则先调用 StopSession，避免残留运行中的会话 - 任务离开 waiting 状态、重试、跳过及救援重置时统一调用 closeTaskDecisions 清理待决事项；离开 waiting 时同步清空等待相关 Meta 字段 - CancelGoal 新增对目标下所有未终结任务的遍历：停止运行中的会话、清理决策并逐个置为 cancelled - 任务失败耗尽重试后不再将 owner 为 steward 的目标置为 paused，pauseGoalOnTaskFailure 对总管队列直接跳过 - 补充总管队列失败不暂停、启动拒绝旧会话并发等场景的单元测试
- `eede44f6e` 修复决策卡停止逻辑并跳过过期决策对任务状态的改动
- `a5ed6cc77` 修复等待任务决策回答与到期状态误判的问题
- `5952b1661` 修复看板调度器在旧会话运行时重复启动会话的问题
- `84d9bf320` 重构设计定稿流程为发送成功后再更新蜂状态，消除旧文本汇报竞态
- `42f797392` 合并设置页面并精简引导页交互 - 将「外观」「总管」「记忆」「版本控制」「存储」等旧设置页合并进「通用」「代理」「扩展」「工作台」页，并为旧页 ID 保留跳转定位（settingsLegacyPageJumpRow），使其自动定位到合并后对应的首行 - 切换设置页时先刷新未保存的文本与快捷键草稿，避免跨页丢改动 - 新增 sheetDiscardConfirmOpen 状态用于面板丢弃确认，关闭设置时一并重置 - 本项目检查命令（review-check）纳入统一保存流程，编辑草稿标记 reviewCheckDirty，保存后统一展示「已保存」徽标（抽取 markSaved/markSavedLocked） - 移除引导对话框底部冗余的「稍后」按钮，仅保留「开始使用」，并同步更新相关测试
- `c8e1ae5df` 支持团队面板与浮窗间的子代理去停泊切换 - 新增 swarmAutoForced 记录单只弹出覆盖，holdSwarmAutoBee / releaseSwarmAutoHeld 分别负责放回锁定与强制弹出，并提供 isSwarmAutoHeld 查询状态 - 顶栏胶囊增加「弹出为独立浮窗」图标按钮，与打开独立窗口、关闭面板统一为 IconButton 布局，多只或已放回时才可去停泊 - 切换聚合/分散模式时同步清理 swarmAutoHeld 与弹出覆盖，避免旧记录锁死布局 - 子代理菜单行重构为可悬停容器，新增弹出为独立浮窗操作，批量管理项（清理已结束、聚合切换）改为按需展示，调整滚动区高度防止超限 - 顶栏尾随按钮加 MinHeight 与焦点环，拖动手柄移除常驻描边改为悬停高亮，已结束子代理的外发光描边仅在绘制时启用以保证对齐
- `6ef772087` 调整验收命令测试参数与超时断言条件 - 将输出上限测试的生成数据量从 10000000 字节缩减为 200000 字节，降低测试运行开销 - Tick 阻塞断言仅在存在命令时生效，避免无命令场景下误报阻塞
- `94e21e42a` 新增失败子代理角标的已查看状态跟踪，避免已查看的失败项重复计数
- `6ff10b41a` 重构模型列表页为单列可折叠分组布局 - 移除左侧 Agent 图标竖栏及 modelPickerAgentModels、modelPickerAgentButtonSize 等相关逻辑，改为单列按 Agent 分组、可折叠展开的模型列表 - ModelPickerState 用 agentOpen 映射记录各 Agent 分组展开状态，替代原 activeAgent 单选字段；返回或选中模型后清空展开状态与搜索词 - 已有消息时只渲染当前 Agent 分组，其余分组不出现，不再依赖禁用态阻止切换 - 档位选完模型后同步清空 TierEditing，避免残留编辑态 - DrawOver 回调改为构建期预先读取锚点 Bounds，避免只重绘 pass 中旧 Element 已过期 - 更新 composer_model_test 断言以匹配新的交互行为
- `529dde93c` fix(kanban): 增强调度与等待检查对版本冲突的容错处理
- `da3fb66ea` 展示蜂群 Bee 卡片的验收命令执行进度 - runAcceptance 在每条验收命令启动时记录步骤序号与开始时间，结束后清理瞬时进度 - 停止、全部停止或删除 Bee 线程时同步清除验收进度 - 验收进度字段标记为 json:"-"，不持久化，重启后不恢复过期状态 - clone 与 UI 转换时深拷贝时间指针，避免快照间状态串扰 - UI 在 Bee 卡片中渲染当前验收步骤及开始时间
- `11ddcd963` 修复侧栏添加项目浮层关闭状态与群组角标文字配色
- `79fe37d9d` 修复验收命令生命周期：清理运行状态并正确终止后台进程
- `c03259343` 修复无归档报告时 swarm_report_get 直接报错的问题 - bee 无归档报告时，回退到 SwarmBees 列表返回其当前状态与最新输出 - 优先使用 bee 自带总结，为空则从消息记录中取最近一条非空 assistant 消息 - SwarmBeeSummary 新增 Summary 字段，并在 App 构造 bee 列表时填充 - 更新工具描述说明失败、停止或未汇报 bee 的读取行为 - 新增测试覆盖总结回退、消息回退与不存在 bee 的 not_found 场景
- `3e3cdb5e3` 修复 Windows 下的 shell 执行与进程管理，统一软链接降级策略
- `5e863c2ff` feat: 总管胶囊显示实际模型名; CLI 兜底校验模型 ID; 排查两个偶发失败的测试; comma 交互细节差距核对
- `7525c490c` feat: 弹层双层阴影、死代码清理与浮窗头像迁移; 拖拽状态残留修复与测试清理; 复制按钮迁移与设置页同构组件迁移; 快捷键帮助与表格弹窗迁…
- `3bdb52571` feat: 修复：magpie 导入环与前台旧测试; 清理：Magpie hub 无用快照字段
- `0a1ee62d9` feat: 修复：看板 review 收尾测试失败; 修复：设置页、Magpie 刷新与默认来源; 补完：总管消息锁、任务带刷新、停止键
- `d6cede9cb` feat: 前台兜底：旧任务回复不丢消息、CLI 纯回复不建任务; 统一总管常驻 Goal 判断，修规划 Goal 失败提醒被压; 只读复审总…
- `5fde39a74` feat: A 前台分流：提示词与静默兜底; B kanban：总管 owner 任务跳过 review; C app 适配器、结果回报与待办…

### F07: 并发调度、Worktree 生命周期、Codex 协议与 Generation 守卫（48 条）

- 覆盖测试：`internal/swarm/concurrency_prop_test.go`, `internal/providers/codex/client_prop_test.go`, `internal/git/worktree_prop_test.go`, `internal/ui/generation_prop_test.go`

- `a8892401e` test: 修复项目图标测试的缓存清空竞态
- `3617cca0b` 修复桥接就绪前重连投递并统一 Bee JSON 标签
- `f9efd69b2` 修复测试中的竞态等待与文本匹配问题
- `4b2ad4ea2` 修复自动合并通知中多余的自动推送提示信息
- `feea3bd7e` 修复 @ 补全预览缓存在状态复位后的脏数据竞态问题
- `669ca6b6d` 修复测试中的共享状态污染与竞态问题
- `58dd3f2df` 引导蜂群验收聚焦本次改动并避免重复执行 - 主提示要求验收命令只覆盖本次改动的测试，回归检查留到最后合并后自行执行 - 验收失败提示改为只跑失败输出点名的测试（go test -run 加超时），整条验收命令由 mcode 汇报后重跑，蜂不再重复执行 - 补充 prompts 与验收失败提示的测试用例，覆盖新旧措辞
- `d3d2ed1a7` 修复图片预览与悬停卡片的阻塞和竞态问题
- `8cc2cb3b1` 为 Composer 余额面板增加读取失败提示与重试控制 - 余额读取失败时在面板原位置以错误色展示简短错误文案，保留上一次余额结果 - 引入 loading 占位与 err 记录，避免失败后逐帧重复请求；浮层关闭重开或手动刷新时清除错误后再重试 - 余额请求改用 settingsRPCTimeout 超时控制，超时提示「余额读取超时」 - 新增浮层打开状态跟踪（composerCreditsOpenByChat），浮层由开转为关时统一清理错误缓存 - 浮层宽度使用 clampPopoverWidth 限制在窗口宽减去左右边距内，避免窄窗口溢出 - 用量面板补充无障碍 Label；提供方组打开或弹层关闭时主动清除余额错误
- `fe62bc8e4` 修复迷你编辑器与撤销弹窗的并发竞态并完善关窗保存逻辑
- `552e30f87` 修复 Codex Magpie 额度查询未按已分配模型过滤上游的问题
- `6b7e14306` 设置页 RPC 增加超时上限避免加载状态永久挂起
- `35ca384b3` 修复检查器面板的并发问题并完善文件读取体验
- `5d2ac4987` 修复总管昵称测试中的异步缓存竞态问题
- `d568344d2` 精简头部菜单冗余元素并修复 Worktree 勾选框刷新 - 移除「打开方式」与「执行命令」菜单顶部的冗余标题 - 分支胶囊在 AI Worktree 场景下仅显示分支名，去掉「AI Worktree」后缀 - 迁移 Worktree 的「同时迁移未提交的改动」改用单一 Checkbox，并在勾选变化时触发界面刷新 - 重构分支浮层渲染：胶囊内复用时不叠加 popoverCard，gitPane 内单独打开时保留卡片样式 - 补充回归测试：勾选文本只渲染一次、浮层无双重边框、无冗余标题与 Worktree 后缀；同步更新既有测试断言
- `11abad3f0` 修复续跑探测误判并保留停止前最后回复文本
- `4eb609caa` 会话导出改为原子写文件，避免并发读取到半写内容
- `c5d489597` 收紧 check.sh 默认 UI 分片计算逻辑并补充测试 - 将默认分片数由按 CPU 核数视为分片数改为按 ncpu/2 计算 - 默认值的钳制范围从 [4, 8] 收紧为 [4, 6]，避免与非 UI 测试、Web 检查三路并发时过度超卖 CPU - CPU 核数解析失败时的回退值由 4 改为 8 - MCODE_UI_SHARDS 显式指定时仍优先且保留原有正整数校验 - 新增测试覆盖默认分片的各档取值与钳制行为，以及环境变量覆盖不受影响
- `7ddaff0ca` 修复 swarm 会话交互模式：强制使用 build 而非继承 lead - bee 会话启动时固定 InteractionMode 为 "build"，不受 lead 的 plan 影响 - 合并审查会话同样固定 build 交互模式，保持 readonly 运行模式不变 - 新增测试验证普通与只读 bee 均以 build 模式启动 - 补充审查会话 must-build 模式的断言
- `a90615bf2` 重跑验收时拒绝无改动的副本，避免空补丁进入审查队列
- `37dc7e7e6` 保留 PR 会话首条消息发送失败场景并统一弹窗收尾逻辑 - 提取 finishGitPRThreadAction 统一处理 PR 弹窗收尾：会话创建成功即关闭弹窗并切入，错误统一以 Toast 提示 - 首条消息发送失败时不再删除已创建的会话，而是刷新项目列表保留会话，返回带提示的错误信息 - 删除会话改为刷新列表，避免误删复用中的 PR worktree 及其本地改动 - FakeClient 新增 renameErr 字段支持模拟重命名失败 - 新增测试：重命名失败时回滚删除会话、发送失败时保留会话并切入且 Toast 报错
- `1cc914832` 修复 swarm 合入流水线 Stop 时定时器与任务处理未完整收敛的问题
- `5af797f0d` 修复 PR AI 审查与删除会话 worktree 清理的多个问题
- `a761a24a1` 修复 PR 分支删除 worktree 后未推送提交的检查逻辑 - 将未推送提交的检查从 worktree 存在的分支中移出，改为只要本地分支 mcode/pr-<N> 存在即执行 - 通过 show-ref 验证分支是否存在，不存在时直接返回无需保留的原因 - 补充测试用例，覆盖 worktree 已删除但分支仍有未推送提交的场景
- `ce8633766` 支持 PR 冲突检测与冲突解决 worktree
- `c3923c56d` 新增 SessionStatus 轻量查询避免 lead 探测回载历史消息
- `b447984ae` 修复 bee 副本回收与续跑的竞态及空分支删除问题
- `17428508c` 修复只读批次误报"没有需要提交的改动"通知 - RunBatch 中统计有效 bee 是否存在非只读的文件改动（hasChanges） - 自动推送关闭且无改动时，仅在 hasChanges 为真才发送"没有需要提交的改动"通知 - 非手动触发且 prep.sha 为空时，同样仅在 hasChanges 为真才提示 - 新增 TestRunBatchReadOnlyNoNotice 覆盖只读批次在开/关自动推送下均不发送该通知
- `8b543886c` 修复 MCP 工具调用错误字段为 null 时误判为错误输出
- `f8e8b7bfa` 调整只读蜂群汇报规则为先结论后引用并要求报告阻塞
- `2f3372b15` 防止并发子代理写入同一文件，重构中断交接提示
- `f41e489d3` 修复落地提交时索引同步失败误报 MergeError 的问题
- `fe3466244` 修复 off 档验收期间的抢跑汇报并调整 L3 审查超时预算
- `b5bad61e8` 将 off 档验收命令改为异步执行以免阻塞 Tick
- `dd567c53b` 简化时间线骨架屏逻辑，改由 timelineLoadingThread 直接驱动 - 移除 timelineSkeletonState 的 rev 观测、超时兜底与 seenThreads 记录，简化 renderTimelineSkeletonLayer 签名 - selectThread 在历史加载结束（含失败）时及时清除 timelineLoadingThread，避免会话切换后残留加载状态 - 删除 shouldShowTimelineSkeleton 与 observe 的旧测试，新增加载出错时不显示骨架、不请求帧的测试
- `a35dcb055` 缓存落地提交信息避免冲突重试时重复调用 Describe
- `bc163c885` 将按钮按压缩放动画移出回调并修复测试竞态
- `f4fc95c20` 修复 Codex MCP 子表解析并在右栏让出标题栏时补画顶部分割线
- `d2c2ba29e` 修复 codex 可执行文件解析在 Windows 下的后缀补全问题
- `b4d4699b1` 修复 darwin keyring 缓存在 Get 期间长期持锁导致的并发阻塞问题
- `4e4b768b2` feat: 流水线去掉缺补丁存档时按工作区提交的回退
- `7ce34bce7` feat: 续接原会话的并发与无上下文兜底
- `26453460c` feat: Claude 审批 MCP 改为 SSE 响应并保活，解决提问 60 秒超时; 修正 StatusOnlyFinish 测试：等收…
- `6e98fa42a` fix: 修正运行中模型更新的并发与字段合并
- `9ce5d4fca` feat: 修正 UI 测试包名; StopAll 覆盖待汇报与并发窗口
- `b05089ff4` fix: 修复倒计时在 bash 3.2 下超时被当成取消
- `07a4ddafe` fix: Fix unbraced variable before CJK in release.sh
- `d836c0a1b` feat: 定位提问超时后卡片未结算与标题显示工具名; 修复模式切换按钮图标为空

### F08: 断线重连游标补发、增量流快速路径与 Web RPC（14 条）

- 覆盖测试：`internal/remote/replay_prop_test.go`, `internal/ui/accounting_links_prop_test.go`, `internal/ui/timeline_fastpath_prop_test.go`, `web/src/services/rpc.prop.test.ts`

- `557f1cb65` 修正 slash 命令测试中 goal 的归属与优先级
- `65c9d0b80` 修复对话项目文件管理器默认工作目录解析
- `d4652c158` 同步默认供应商配置并修复无 ThreadID 的 bee 失败提醒
- `2c587c542` 修复非 Git 仓库下改动面板的提示与文件点击行为
- `ac196e229` 对符号链接共享的技能项去重，避免重复显示
- `9de3b6392` 修复线程首次提问不触发审批提醒的问题 - 在无待处理请求的 summary 首次登记时初始化 seenRequests，使后续首个请求按新请求提醒 - 启动/重连时 summary 已有待处理审批的情况仍走首快照基线逻辑，不重复提醒 - 覆盖主线程、helper 子线程首次提问触发提醒的测试用例
- `ab7d566df` 修复 bee 运行中计划审批仍会挂起的问题
- `1bd5ab643` 修复 PR 会话回滚、还原写穿符号链接及 CI 链接安全问题
- `0393b59d6` 修复模型上下文窗口的匹配与覆盖问题
- `c7fa44aca` fix: Git 面板：接线、token 修复、文件历史/逐行追溯入口、命令面板（重派）
- `3c5586555` feat: P2.3 补测试并修改块按钮状态泄漏; P3.4 把服务器发现接进浏览器工具条; P2.4 行内评论附件与文件已读
- `3faf9cf08` feat: 修复死代码清理后的构建与守卫测试; 修复远程设备与密钥文件的丢数据问题; 审查 providers 与其余后端包; 审查前端、文档…
- `5cab9983f` feat: 修复：composer 测试语法与任务信息带独立订阅; 删除死代码 renderPresetProviders; 修复：通用标记已…
- `f71fe3c2b` feat: 修复后台任务回合结束后丢帧与漏唤醒; 后台任务浮层：日志展开与停止按钮 UI

### F09: UI 响应式生命周期、会话切换清白与队列/通知隔离（125 条）

- 覆盖测试：`internal/ui/ui_lifecycle_prop_test.go`, `web/src/components/uiGuards.prop.test.ts`

- `2f2da36a5` 为侧栏项目标题行补充选中高亮兜底
- `b1dbd5030` 修正审查文件读取测试的等待条件
- `31e44dd13` 修复主题设置中两个菜单共用锚点同时打开的问题
- `f032a714d` 修复托盘配额面板外部点击无法关闭的问题
- `2d599557d` 修复调色板缓存未随会话数据变化刷新
- `f44896021` 优化 themeColor 常量键避免每帧堆分配
- `c975292b7` 调整聊天渲染顺序以避免子代理浮窗遮挡头部菜单
- `b960a9f08` 修复文件管理器查找测试的等待条件
- `7305d17a2` 为 PR 审查卡片新增条目多选与批量修复
- `0f976a7f0` 修复侧栏子代理展开行「+N」与「收起子会话」并存 (#28)
- `5173e6b73` fix: 修复搜索改动的格式与 ⌘F 分流
- `de56207c5` fix: 修复 PR #27 侧栏子代理折叠的 5 个审核问题
- `fb22929b3` 在拒绝工具调用时附带反馈并修复右栏浮动头部重叠
- `dd9bf0531` fix: 修复 Shift/Cmd 点击文件树会打开文件
- `e29aae38a` fix: 移除聊天/bee 时间线列表的 MoveAnimation，修复发送时整表上滑
- `103010547` 为 Claude CLI 追加固定的计划模式系统提示，确保切换计划模式时常驻进程指纹保持稳定，避免进程被意外重建
- `7a649137e` 修复字符串拼接写法以符合 gofmt 格式规范
- `02ff5a23d` 修复模型选择器测试中的失效计数统计 - 仅在选中模型或应用配对后统计 Invalidate 调用次数，忽略初始渲染阶段的干扰 - 在 settleModelPickerPage 后重置计数器，确保只统计菜单点击后的行为
- `e3e02e0c6` 修复预览悬浮框横向溢出问题 (#23)
- `6cd276ad2` 修复题号浮层展开时卡片快捷键误触发的问题，并将分段进度改为题号选择浮层
- `b9fa3dbe5` 客户端不支持 PR 时隐藏分支弹窗的 PR 入口 - 在渲染底部区域前先通过 prClient 探测客户端是否支持 PR，避免点击「查看 PR」后打开报错的空弹窗 - 测试新增 branchPopoverPRFake 以模拟支持 PR 列表的客户端，并覆盖「客户端不支持 PR」场景，验证不渲染 PR 行且保留「打开 Git 面板」入口
- `c3c8990c4` fix(ui): 重置设置页后同步文本草稿
- `9882b994d` 修复未锁定时权限档位显示跟随编辑中的选项 - 仅当 mode 项被启动参数锁定时才使用 launchPermissionMode 作为显示档位 - 未锁定时直接显示配置当前值，避免选择新档后界面停留在旧档 - 补充未锁定/锁定两种场景的显示测试
- `edfdc3d7b` 修复分段控件深色模式选中底色对比度不足
- `8123be835` 修复设置页高亮期间手动切换标签被强制切回的问题
- `ae46b1b2c` 将供应商面板高级设置改为平铺展开并重排头部布局 - 移除「展开/收起高级」折叠按钮，所有小节直接渲染，并相应简化跳转行展开逻辑 - 将原 Hero 区拆分：标题行仅显示供应商名称，状态胶囊、副标题与主操作按钮移入正文首行 - API 供应商改为直接读取状态快照获取名称与状态，避免面板渲染中触发后台拉取覆盖列表 - 调整小节标题渲染规则：仅普通 CLI 供应商保留节标题，agy 与 API 卡片不再重复绘制 - 更新相关测试以匹配平铺展开后的行为
- `b15a63ad7` 避免 Swarm 提问在浮窗与提示条间重复展示
- `53c561aff` 修复配额分组列表的表格列对齐问题
- `6d88be403` 修正导航 Tab 焦点测试的期望条目为「外观」
- `db4eb1951` 修复 ui_state.go 中 Onboarding 字段的对齐格式
- `d1dd02bf0` 修复托盘配额面板列排序不稳定的问题
- `65f2e700a` 修复主题测试中全局 activeTheme 未还原导致的测试串扰
- `eb36d1d54` 修复轮询包装页下标注缩略图抓取失败的问题
- `5158c9080` 修复标注抽屉清空按钮立即生效并为元素标注去重
- `62c0c294a` 修复选中子代理会话时浮窗意外消失的问题（#N/A 免了）
- `f6e7fcccb` 修复浏览器标签关闭按钮点击无响应的问题
- `d9c34fae8` 合并 PR #19 后续修复：菜单按钮常驻构建、恢复会话行 KeepFocus、文件菜单分组
- `c9b6406ff` 合并 PR #19：修复侧栏「...」菜单项点击后不生效
- `128cda9a3` 支持编辑代码评审评论并自动导入 AI 审查 - 评审评论支持编辑：已有评论新增「编辑」按钮，弹窗复用为编辑态并显示「保存」，保存时按 editID 更新原评论而非新增 - 编辑态草稿不落入新建草稿存储，取消编辑或提交后清空 editID，避免污染同位置的新评论草稿 - AI 审查会话建立后自动标记 prAIAuto，回合结束时自动导入审查意见，无需手动点击 - AI 审查进行中改用加载指示展示；失败时在错误信息旁提供「重试」按钮 - 修正评论草稿气泡按文件匹配（reviewSameFile），补充编辑保存与弹窗交互的测试
- `70d56b2f5` 支持浮动周期下的自动预热并优化周期确认逻辑 - 新增 isFloatingWeeklyWindow 判定：服务端返回未开始的 7 天周期（用量为 0 且 reset 约为当前时刻+7d，容忍 2 分钟偏差）时视为浮动周期 - 自动预热触发条件扩展：除周期已到期外，处于未开始的浮动周期时也触发预热，并以 "initial" 作为防重标识 - warmupSingle 遇浮动周期时不再使用服务端返回的 reset 作为基线，改为 "initial" - 抽取 advanceWarmupConfirmation 统一周期推进确认逻辑，复用于 refreshQuota 与 verifyAndAdvanceReset；"initial" 场景改为浮动周期结束（reset 不再等于 now+7d）才确认成功 - 新增 isSameWarmupCycle 辅助函数，统一周期去重判断；"initial" 周期在 ConfirmedResetAt 已到期后允许再次预热 - effectiveAccountStateLocked 新增 invalid 状态拦截（需重新登录），自动预热跳过该类账号 - 更新相关注释并补充浮动周期下自动/手动预热的测试用例，调整既有测试的 futureReset 避免与浮动窗口判定冲突
- `c6e967768` 修复侧边栏线程状态字段变更加入计算指纹
- `913a299b7` 支持任务详情抽屉 Sheet 的 Escape 键独立处理并修正关注项跳转
- `5a98810da` 修正设置页测试中 TLS 端口的有效范围提示
- `dab754452` 缓存 changelog 解析结果避免重复解析
- `589d1d096` 为命令面板搜索框添加可访问性标签并修复相关测试
- `5a7b3d0ea` 修复首次打开设置时重复应用主题的问题
- `f0cc4511d` 修复模型选择器切换推理强度后不会触发重绘的问题
- `8054c5b1c` 优化设置页面布局与页面树结构并修复窄窗溢出
- `216725cd5` 修复 agy 主代理账号选择器的锁定判定并阻止锁定下换号
- `c11c12328` 优化界面细节并补充删除与冲突解决的确认交互
- `e2d499f79` 重构 Git 面板交互：冲突解决增加确认对话框并修复 hover 状态
- `ed3e4a708` 修复移动端缩放并补齐 P0 可访问性合规
- `86e3352b9` 在记忆面板新增提议到达 Toast 与配额低余量高亮 - 记忆提议拉取/刷新时通过 applyPendingMemoryCount 计算增量：首次拉取仅建立基线不提示，仅在面板关闭且数量净增加时弹 Toast「收到 N 条新记忆提议」 - 数量未变化或回落时不重复弹 Toast，避免打扰 - 模型选择器配额展示抽出 modelPickerQuotaDisplay：剩余 ≤15% 时改用危险色 Badge 展示「剩 N%」并提供悬停提示 - 所有配额文案附带「已用 X%，剩余 Y%」Tooltip - 新增 记忆提议 Toast 触发与配额低余量高亮的单元测试
- `84c5fc1a6` 区分关注收件箱中的阻塞待办与仅结果通知
- `b2837f7ea` 修复额度条分段 key 随 hover 变化导致布局闪动的问题
- `4d5388aa8` 保存评审评论草稿，切换行时不丢失已输入内容
- `da10b9567` 修复迷你编辑器关窗保存失败时可能永久无法关闭的问题
- `6c3a69a42` 修复 Swarm 面板在窄窗口下的布局溢出问题
- `36359f459` 修复窄窗口下聊天顶栏溢出，压缩标题与分支胶囊显示
- `decd77320` 为自动化状态访问添加互斥锁，修复作用域切换数据竞争
- `e78f05cff` 修复设置页输入框直接绑定配置字段导致的数据竞争
- `264ac8e30` 修复文件管理器交互细节并优化预览面板状态展示
- `a5f3cc089` 为侧栏引入只读快照缓存，避免每帧重复构建派生数据
- `6673adc65` 修复移到项目弹层中悬停与键盘导航选中状态冲突
- `947302db7` 模型选择器回退分组优先使用 Provider 名称 - modelPickerRowGroup 在无有效前缀且允许 Provider 回退时，优先返回 provid­er 的 Name（trim 后非空），为空时才使用 ID - 新增测试覆盖：回退优先名称、名称为空白时用 ID、前缀优先于 Provider 名称、禁止回退时返回空串 - 同步更新既有用例中回退分组的期望值（claude → Claude）
- `fe5d51268` 重构模型选择器：迁移列表渲染函数并修复档位选中模型缺失
- `3a9cc5cf8` fix: 移除设置页高级折叠区与行说明文案
- `6b2d94653` 缓存内置快捷键默认表并避免共享切片被修改 - 使用 sync.OnceValue 缓存 shortcutDefaults 返回值，重复调用零分配 - 注明返回的是共享切片，调用方不得修改 - appShortcuts 改为对默认表 slices.Clone 后再应用覆盖，防止污染共享数据 - 新增测试：验证 shortcutDefaults 调用零分配、appShortcuts 不会修改默认表
- `68de23550` 修复 model_picker_list.go 中的字符串拼接空格格式以统一代码风格
- `9b2eafc38` 修复侧栏「对话」段的渲染时机与显隐逻辑
- `84a1e880c` 修复 PR AI 审查草稿使用错误快照版本且无法定位时静默的问题
- `29a60b4ec` 增强 PR 面板交互：支持 AI 审查、评论、检出与冲突解决串联
- `db07a7432` 在 Git 冲突横幅中新增「交给 AI 解决」按钮 - 新增 gitPaneAIResolvePrompt 生成分派给 AI 的冲突解决草稿，列出全部冲突文件并要求只解决冲突、不推进操作 - 有冲突时在操作横幅渲染「交给 AI 解决」按钮，点击后向当前会话发送草稿 - 按钮的禁用条件与「中止」一致：Git 操作进行中或 Agent 正在修改工作区时禁用并显示对应提示 - 新增测试覆盖草稿内容、按钮点击发送及无冲突时不显示按钮的场景
- `a24303e09` 支持在 PR 详情弹窗内预演合并冲突并跳转解决
- `bf21b0b38` 修复 omp 提问卡片的题面丢失、自填答案被丢弃与重复入口 (#9)
- `045d3abe6` 修复撤销代码块功能中缺失的 scope 校验
- `0041ef301` 新增请求面板接管输入区逻辑 - 抽出 shouldTakeOverComposer 判断是否有待处理请求，并附带单元测试 - 有待处理授权/提问时，请求面板移至输入区上方并以滑入动画展示，同时隐藏输入框 - 无待处理请求时保持原有布局，面板仍显示在原位置 - 修正 requestPanelFlashNonce 定时器清理代码的缩进
- `9c60df58a` 修复助手消息插入头部后正文重新揭示的问题
- `5c3cfbc69` 修复侧边栏搜索快照过期时 visibleThreads 返回错误列表
- `22a51b642` 修复自动休眠批量撤销覆盖用户撤销的问题
- `d66f177a0` 修复看板详情编辑状态与窄轨标题竖排布局
- `c01cfe593` 修复设置页错误提示与搜索跳转行为
- `af7aa84fd` 为 useCommandActivity 添加测试并修复线程切换时的状态清空逻辑
- `b056a5ecc` 修复 UI 测试未隔离 MCODE_DATA 环境变量的问题
- `9834d0759` Merge pull request #4 from mumianzi/fix/local-file-link-locations
- `b4ba4dfb2` 修复重启时被最小化到托盘逻辑拦截的问题
- `08a2e04ad` 修复 Git 弹窗重新打开时的状态与加载指示问题
- `c61e58773` 为各设置面板补充操作反馈与提交防重 - Magpie 模型面板顶部新增操作错误提示区，并补测试覆盖 - AGY 浏览器登录提交按钮增加 busy 状态：提交中禁用、显示「提交中…」，防止重复提交 - Magpie 网关表单各按钮接入按压缩放动效，测试按钮按 busy 状态切换文案 - Provider 行保存引入 savedAt 标记，保存成功后短暂展示反馈，保存按钮同样增加按压动效 - 相应补充 AGY 提交防重与面板错误展示的单元测试
- `29fef1d19` 修复看板操作失败处理并补充提交中禁用测试
- `9e2fb9db9` 修复仓库列表加载时粘贴 URL 行不显示的问题 - 将粘贴 URL 行的渲染逻辑移至加载指示器判断之前，确保加载中也能显示 - 新增测试验证加载状态下同时显示粘贴行与加载指示器
- `fcde1898c` 修复检查器跟随徽标的误报与残留问题
- `c0ba68cd6` fix: 变更/历史分段：运行中提交确认、清旧报错、快捷键、⌘F 过滤
- `8d3ae745f` feat: web 后台任务停止条件、计划驳回选项与审阅哈希兜底
- `64b13ca49` fix: 修正运行中命令展示的两处 bug
- `f78987d7a` test: P1.1 收尾：修 restoreExpanded 未初始化导致的死锁并跑完测试
- `da4832994` test: 修复 TestInspectorMoreMenuPreservesMemoryBadge 点击名称
- `cfd0a836e` fix: 修复 P0.2 遗留的编译错误：file_manager_shortcut.go 读已删除的 st.open
- `c5200d0a2` feat: 修复 appFlyoutPopover 关闭回写 + 任务窗口宿主 + 迁移会话统计与任务项目选择; 迁移设置页模型选择与编排预设…
- `ed303a1d0` test: 修复 5 个看板测试：目标入口迁到侧栏、拖到完成列; 验收矩阵：窄窗详情改为断言整窗 sheet，去掉 Skip
- `2dd67c193` fix: 修复主窗口回退外壳的自动化目的与项目范围回归; 补齐任务窗口验收矩阵：主题、减少动效、详情层级、订阅释放
- `9a8d2c0d3` feat: 任务窗口侧栏视觉修正与详情分栏加锁; 看板批量操作：统一选择状态与批量移回待办/删除; 删除自动化旧主体死代码
- `17eaf5917` fix: 自动化：迁移剩余 12 个失败测试并删除旧主体; 外壳：Esc 顺序修正、看板旧测试与任务窗口验收测试; 看板卡片：补投放与列宽视觉…
- `4646eb2cc` fix: 修正侧栏行高亮透明度被重复相乘
- `8fac495d0` feat: 回滚 Tailscale 节点可见条件; P2-A 设置搜索死入口与空 sheet 修复; P3-a 统一深链+命令面板页命令+托…
- `aad97a88d` fix: 修正配对标题测试并简化渲染循环
- `9fa6e78cd` test: 修正侧边栏新测试的查找方式
- `415501e68` fix: 修复设置侧边栏重复 key、数字间距和悬停混色
- `203f9e0b8` fix: 提问卡片：修正下一题按钮 key 并去掉头部重复按钮
- `ca66ea4da` fix: 抽出模型选择器公共目录数据，修复版本控制页选不到 mcode
- `5a3aba1f3` 补充内置引擎 panic 恢复测试
- `ef3cf2090` fix: 修 mcode Anthropic Key 行的 3 个 UI 测试失败; 内置 agent：压缩事件修正、上下文窗口接线、steer
- `b86fc5dea` test: 修正残留的进度视图测试
- `5d296d6f5` fix: 修复选中会话行透出滑动操作层
- `b8162fd93` fix: 修复四处审查问题
- `c290825ff` fix: 修新测试 tsc 报错
- `2ac1c5c03` fix: 修复移动端发送按钮需点两次
- `bddc7ebce` fix: 修复设置测试可见区域辅助函数与总管入口定位
- `085ed3454` fix: 测试内联渲染设置窗口 + 修 settings.go 数字间距; 修复新手引导与设置独立窗口的配合
- `319f73397` fix: 重发：修复 settingsWindowOpener 初始化循环
- `e0a027a47` test: 补完：设置窗口测试替身，解除 go test 死锁
- `14660b778` fix: 修复设置窗口在测试中死锁并迁移相关测试
- `85afbd067` fix: 修复设置分节吸顶引起的 3 个测试失败
- `c0f863085` feat: 删除 IconByName 重复的 list-checks 分支; 提问取消时结算留痕并修正卡片标题
- `bbc63ab66` fix: 还原关于行位置并修正设置树快照
- `be4aeec10` test: 修正 TestMagpieInstalledAgentSections 的子串误判

### F10: 视口几何夹取、时间线增量/链接识别与粘贴统计边界（58 条）

- 覆盖测试：`internal/ui/ui_geometry_prop_test.go`, `web/src/utils/utils.prop.test.ts`

- `6ccc6ddec` 修复展开工具输出超长连续文本卡顿
- `9ffb13183` test: 修正三个仍假设添加即上传的测试
- `7047ce313` 修复窄屏横向溢出并优化会话引用截断
- `264900696` fix: 修复附件改版后的全量检查失败
- `f285d9c3f` fix: 统一根布局树修复侧栏开合闪烁与主区高度塌缩
- `8bf47edf3` 修复补全预览条高度不稳定导致的候选列表跳动
- `2e00811d9` 修复 chatState 补全相关字段的 gofmt 对齐
- `99a270775` 将命令卡片标题改用完整版工具标题避免截断
- `e55e050d7` 修复命令卡片判定并统一卡片与胶囊的标题渲染
- `e42a0ed42` 修复配额 Tooltip 测试未等待原生延迟即断言的问题
- `c53aa8765` 修复额度弹层测试中 provider 显示名的匹配方式 - chartState.providerDisplayName 在无自定义映射时改用全局 providerDisplayName 兜底，保证与 UI 顶栏文案一致 - 各额度弹层测试改用 s.providerDisplayName 获取点击目标文本，避免依赖原始 provider ID
- `d324c4b55` 修复待办胶囊误判子代理汇报为用户消息
- `3a42ab595` 修复题头与题面相同时的重复显示问题
- `3770b18ac` 修复浮层重新打开时高度跳变的问题
- `5e5087e21` 修复 Docked 悬浮区内半透明底色透出时间线文字的问题
- `e768b595f` 优化预览目标窗口路由并修复本地预览标签复用逻辑
- `82ed1eb54` 修复 Efforts 为空的推理强度滑条渲染与模型选择回填逻辑
- `b9fc1a56a` 修复极窄窗口下浮窗被主区宽度限制截断的问题
- `437367b7d` 修复窄窗口下侧边栏与浮层布局的越界问题
- `16b577a29` 统一用 togglePopoverOpen 修复浮层锚点二次点击先关后开问题
- `e50a8f91c` 修复预览面板窄宽度下的标注抽屉与标签栏布局溢出
- `9fcd0ada2` 修复窄窗口下设置页与弹窗的溢出问题
- `f58d02d94` 修复待办胶囊缓存导致测试未感知消息变化的问题 - 在 TestComposerPlanCapsuleEmbeddedBee 中手动递增 s.messagesRev，模拟生产代码改写 s.messages 时的行为 - 补充注释说明待办胶囊依赖 messagesRev 进行缓存，确保测试与生产逻辑一致
- `ce2b73983` 优化输入框与界面细节，修复发送禁用时的交互问题
- `6a733463f` 修复菜单行用户长 Trailing 挤压标题的布局问题 - 标题文本设置 Shrink(1)、MinWidth(64) 并启用省略号，保证空间受限时不被压缩到 0 - Trailing 文本改为可收缩，限制最大宽度 140 并启用省略号，避免长命令挤占标题空间 - 新增测试覆盖 MaxWidth 320 与窄宽度 180 两种场景，验证标题完整显示且 Trailing 不超上限
- `15cb7d265` 修复查找条重复打开与跳转折叠消息的问题
- `c5ef6bb58` 将「移到项目」弹窗重构为带搜索和键盘导航的浮层 - 用锚定在会话行上的 appPopover 取代原全局模态弹窗，随锚点行展示 - 移除 modalDragMoveToProject 相关定义与渲染入口 - 浮层内置搜索框，支持按名称过滤目标项目 - 支持上下键选择、回车确认移动、Esc 关闭，移动中禁用列表避免重复提交 - 打开浮层时重置搜索词与选中项，状态与所属会话线程绑定 - 更新测试覆盖搜索过滤、回车移动及 Esc 关闭不触发调用等场景
- `1d0187430` 将 mentionIconSlot 的占位元素改为延迟读取字框的函数 - 用 box func() ui.Rect 字段替代原先持有的 ui.Element - 在 DrawOver 绘制时才通过函数获取本帧布局后的字框坐标 - 避免 layout 之前无法取得正确字框的时序问题
- `724b0606e` 修复托盘额度面板中已停用账号的处理方式
- `7183c18f2` 重构骨架屏与同步动画的绘制方式，避免组件重建
- `b8f4c46f4` Merge pull request #5 from mumianzi/fix/task-duration-display
- `16ac8c750` 修复时间线加载错误展示及多处 UI 焦点与图片预览问题
- `2d43503b6` 支持在用户消息正文中复制选中文本 - 用户消息正文改为在 body 容器上启用可选，并挂载带选区回调的右键菜单 - 右键菜单统一在构建时计算选中文本，「复制」与「引用到回复」优先使用选中片段，无选区时回退到完整消息 - 移除消息文本元素上单独的 Selectable 与 ContextMenu 设置，避免重复挂载 - 新增测试验证用户与助手消息均可通过双击选中并复制片段
- `2e140fdf4` 修复设置面板重新打开时高度未保留的问题
- `743b7a662` 修复清空/退回排队消息失败后顺序错乱的问题
- `5241df0f8` 修复额度条会话切换后读取错误额度缓存的问题
- `be4524b55` 额度条按会话隔离 Swarm 各线额度数据 - 额度缓存键由 provider 改为 provider+threadID（quotaGroupKey），避免 Swarm 蜜蜂与主会话数据互相覆盖 - loadComposerQuotaForProvider 与 refreshComposerQuotaForProvider 增加 threadID 参数，加载/刷新时按会话维度记录加载状态与时间戳 - quotaStripGroup 携带 threadID，渲染时按会话键读取各自额度窗口 - 弹层手动刷新沿用当前会话，watch 更新触发刷新仍走选中会话 - 新增测试验证 Swarm 场景下 lead 与 bee1 分别请求并正确隔离额度数据
- `9c78d93e2` fix: 修复运行中命令详情引起的 3 条测试失败
- `0cb6ab530` fix: 修复 BorderLeft 编译错误
- `2046e95cb` feat: 总管任务卡缓存键改用版本号; 手机端等你决定状态词修正
- `6447f0712` fix: web 触屏键盘收起后页面停在半屏；提问卡外框圆角改为卡片圆角
- `13675b54a` feat: 修复右栏剩余 3 个测试：搜索迁移夹具与宽度落盘断言; P0.4 右栏统一入口、头部、名称与空态
- `8aee3a903` fix: 修复 P0.2 后的 UI 测试：等入场动效结束、改用容器开关与宽度; P0.3 右栏会话偏好持久化与旧数据迁移（含工作区身份修复）
- `598ff328c` fix: 修复子代理浮窗与主输入框的 flyout key 冲突
- `86d8075e6` fix: 修复子代理与工具组内 todo_write 待办显示
- `e0b05a99c` feat: 修复：设置页模型多选浮层勾选后应保持打开; 迁移模型选择器（含 bees-max 子浮层）与最近下载到 appFlyoutPopo…
- `1c238998e` fix: 修复回合结束后「已处理 Ns」运行态头残留
- `fd19531ef` fix: table_popup.go 格式修复
- `12afc2131` fix: 拖拽状态残留修复与测试清理（重派，附 MyGo API）; 修复两处失败测试与格式
- `478ff6bc2` feat: 修正动效偏好切换测试的场景; 组件抽离第二轮 E：Swarm 与附件迁移; 组件抽离第二轮 G：设置行、分组标题与技能页; 组件抽…
- `f53231c94` feat: 修复第一轮合并后的 3 个失败测试; 组件抽离第一轮 C（重派）：弹层底层与 Sheet; 组件抽离第一轮 D：标签按钮与表单操作…
- `668054093` fix: 修复已有消息时转发历史不显示
- `ca9a64ed3` feat: 批次 4 收尾（续）：schema 删话题定义、重新生成类型、修 tsc; 旧总管删除 · 批次 2：桌面话题界面与失效设置控件
- `a35e2d87e` fix: 重放发送滚动修复补丁
- `78e0797ea` feat: 重做：Magpie 设置页勾选模型不闪加载 + composer.go gofmt; 修复：派出子代理后最后一条消息光标与打字机停…
- `5cf3cfdb2` fix: 修正 ToolBeatChips 测试的详情定位并 gofmt
- `bf55d4875` fix: 修复竖排节拍里详情区宽度为 0 与双重缩进
- `cdbacef90` fix: 修复圆环无障碍标签与模式按钮测试; 修复软件更新守护、圆点测试与开关生效

### F11: 终端状态/快照清洗、CLI Shim 与外围/像素非自动化边界（46 条）

- 覆盖测试：`internal/clishim/shim_prop_test.go`, `internal/ui/terminal_state_prop_test.go`

- `0a9d91e17` 启用终端 Shell 集成以修复列宽变化时的提示符残行
- `9866e5fec` fix: 修复作品页「问 mcode」会话离线、消息不立即送达
- `bc918d9cb` 完善 Windows Job 测试并修复临时目录清理竞争
- `786b42450` fix: 修复快照引起的测试失败并去掉 git 索引锁
- `a040c2036` feat: tools/list 缓存在 OAuth 登录状态变化时失效
- `b9f05b91e` 修复 Homebrew cask 模板中 macOS 依赖的写法
- `f23134600` 修复补全面板滚动与悬停选中问题 - 补全面板改为仅在键盘导航或候选重建后自动将选中行滚入可见区域，避免滚轮/拖滚动条时位置被每帧拉回 - 悬停候选项时切换选中项并同步底部说明条，指针静止时不再抢回键盘导航的选中 - 选中行与分类行补上指针（pointer）光标样式 - 输入框失焦或非文本选中时挂起补全，点击面板不再夺走输入框焦点（KeepFocus） - 新增滚轮滚动、悬停选中、点击保持焦点三组回归测试
- `e918bf2ee` 修复 Claude 看门狗在审批挂起期间误杀进程的问题
- `e06f6ab6e` 改为单次全量拉取会话列表，避免分页重复扫描 - Threads 与 ArchivedThreads 去掉循环分页逻辑，改为单次调用 ListThreads 后在内存中过滤 - 原因是每次 ListThreads 都会全量扫描排序，翻页会导致重复扫描，带来额外开销 - 新增测试覆盖单页数据量（250 条）场景，验证归档会话与活跃会话均能完整返回且无重复
- `a28b376e6` 重构查找栏按钮为 IconButton/Button 统一组件并修复确认对话框回车焦点</arg_value>- 使用 IconButton/Button 组件重写查找栏的上一个/下一个/区分大小写/关闭按钮，替换手写的 ButtonBase 样式逻辑，尺寸统一为 ControlSM - 区分大小写开关状态改用 ButtonPrimary/ButtonGhost 变体表达 - 将确认对话框的 Enter 快捷键处理移至按钮渲染之后，优先触发当前聚焦按钮的动作（Tab 切换焦点后按 Enter 触发对应回调），无焦点时保持原有默认行为 - 新增 confirm_dialog 与聊天时间线折叠头（工具组、回合工作组）的键盘焦点测试，验证 Tab/Enter/Space 交互
- `dbc0d76e2` 终端聚焦时将命令面板快捷键交给终端处理 - 新增 terminalFocused 统一判定终端视图可见、聚焦且存在活动标签 - 终端聚焦时不再注册/消费命令面板快捷键，菜单动作 command-palette 同样跳过，避免吞掉 ⌘K 等按键 - openTerminalSearch 复用 terminalFocused 判定焦点条件 - 终端焦点变化时触发重绘以同步渲染状态 - 添加测试覆盖聚焦/失焦、自定义快捷键与菜单派发场景
- `cf3561184` 修复侧栏跑马灯标题样式与静态文本不一致的问题
- `b59712d68` 隔离 Library 目录，避免共享宿主钥匙串凭据
- `cd2475b11` 刷新配额时检测到令牌文件缺失则标记账号失效
- `bd6b55999` 修复删除会话时主仓库根未知导致主检出被误删的问题
- `92ac0f896` 修复配额分组停用时账号显示名去前缀的下标错位问题 - composerQuotaGroupModels 改用按 Provider 建立的 windowsByProvider 映射取窗口列表，避免分组被停用丢弃后仍按旧下标 groups[i].Windows 取值导致错位 - 新增回归测试：验证含停用分组时仅返回未停用分组，且不会拿已丢弃分组的 Provider 对当前分组账号做前缀剥离
- `90a345a08` 修复配额进度条时间推进时动画不收敛的问题 - 配额迷你仪表盘将用量与时间进度按内容宽度像素取整后再分段渲染 - 配额分组列表按实际条宽计算像素数，对用量和时间比例做像素级取整 - 新增测试验证时间在同一像素内推进时动画最终收敛，避免持续重绘
- `5144b8599` 优化工具输出预览为头尾截断样式 - previewToolOutput 折叠时改为保留前半与后半各若干行，中间以省略号（…）连接 - 折叠预览行数按 TOOL_OUTPUT_PREVIEW_LINES 平分：前半取向上取整，后半取剩余部分 - 更新 previewLines.test.ts：新增 count=20 的用例，校验折叠结果文本的头尾截断格式，hidden 计数改用 Math.max(0, count - 8) 防止负数
- `83cba0911` test(mcp): 隔离 MCODE_DATA 环境变量避免宿主配置干扰测试
- `70a9ed6d3` 修复 commandcode 用量上报为整轮累计值
- `46dc2cdcf` 修复测试在 Windows 上因时钟精度导致的耗时断言不稳定
- `3306e634e` 修复 sed -i 在 GNU/Linux 下的兼容性问题
- `989370ebb` 修复应用关闭时未释放看板调度锁的问题
- `eada4364d` 修复测试间终端应用缓存串扰问题
- `1e9e7cf26` 修复测试在 Windows 上的失败与资源清理问题
- `1c4ae1652` 修复 UI 测试在非 macOS 平台下的平台耦合问题
- `ed9e12af1` 修复测试在 Windows 宿主上的兼容性问题
- `3de15c000` 修复测试环境隔离以兼容 Windows 并加固种子脚本沙箱校验
- `fcff90e1e` 缓存 Windows 可用命令 shell 列表避免重复探测
- `81afaa0bc` 为按钮按下添加缩放动效并完善失败回退处理
- `42f3252e7` 启动时修复被掉电清零的 agent 配置文件
- `255540237` 修复右栏打开时聊天主区宽度溢出问题 - 聊天主区布局添加 MinWidth(0)，避免长消息在 Windows 分栏下超出右缘 - 右栏头部分隔线不再区分 topAligned，始终渲染 - 会话头部根据右栏开关状态动态调整右侧内边距，避免与右栏按钮重叠 - 补充分隔线存在性与 Windows 聊天区边界测试
- `b58c78851` 修复侧栏顶部工具栏在 Windows 下高度不足的问题 - 新增 sidebarTopBarHeight：顶部无占位（Windows）时工具栏与标题栏等高，否则高度为 0 - 顶部工具栏改为先构建 Row 再按条件设置高度，避免空白区域无法拖动窗口 - 补充 TestSidebarTopBarHeight 验证 Windows 与 macOS 两种场景下的高度取值
- `0aca6d9c2` 修复缺失的 dist 目录导致 webassets 嵌入失败的问题
- `6a2cf5620` test: 修正 swarm_system_policy_test 的动态段判定
- `186742668` fix: 修正换池后两个过时测试
- `baffaa624` feat: 侧栏：自动化未读角标与行文字颜色测试; 主窗口任务回退改用新外壳，删旧顶栏，补验收矩阵
- `fe43613ea` feat: 自动化批次6重派：冻结接口、主体布局、空状态与旧测试迁移; 外壳批次4收尾：动作槽、更多浮层、焦点样式与折叠测试修复; 外壳批次3…
- `7300f9bf2` test: 修正 magpie 引擎测试的请求计数
- `3f974da40` feat: 修复第五轮合并后的失败测试与格式; 动效 M3：低频循环停机与侧栏; 动效 M4：时间线、停靠与主布局; 动效 M6：附件、引导、…
- `7f483730a` test: 修正同轮用量累加测试期望
- `48f0ded1f` fix: 修正压缩摘要请求的裁剪策略与相关测试
- `7cb343ac0` docs: 设计 mcode 配对映射修复方案
- `f2252fb51` fix: 修复证书检测在 pipefail 下可能误判（重发）
- `00cbf2609` docs: 诊断后台任务回合结束后界面卡住; 设计后台任务日志查看与终止
- `d7555d325` docs: 修正 docs/agent-install.md 的 4 处问题
