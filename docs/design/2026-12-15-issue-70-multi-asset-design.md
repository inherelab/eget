<!-- template_id: design; template_version: 1.2.0 -->
# eget 多资产下载与解压时间戳修复 设计

> 状态：Draft 0.1 / 待人工计划批准

## 修订记录

| 版本 | 日期 | 作者 | 摘要 |
|---|---|---|---|
| 0.1 | 2026-12-15 | inhere | 初稿：issue #70 三点跟进——解压时间戳回写（chtimes）失败修复、`download --all-assets` 多资产选择、版本后缀重命名沿用现有 `--name`/`--rename` |

> 仅语义变化递增版本；纯 identity/provenance/元数据纠正沿用原版本，并在 Git/进度记录中留痕。

## 公开声明

- 思考模式：`RIGOROUS`
- 核心目标：解决 issue #70 最新回复里的两个实际问题（Windows 非 NTFS 盘上解压报 `chtimes` 失败；一次拉取同一 release 的多个工具资产），并回答“版本号后缀如何自动去掉”。
- scope freeze（allowed_scope）：`internal/install`（解压时间戳、下载多资产）、`internal/cli`/`internal/app` 的 `download` 参数透传、README 两份文档、issue 回复。
- non_goals：见“范围与非目标”。expansion_policy：`DEFER_OR_REQUEST`。
- review budget：1 轮确认；无 `CORE_BLOCKING` 即停。
- 停止条件：出现改动外部接口/已安装记录 schema 的需求，或用户调整范围。

## 背景与目标

issue #70 跟进（用户 mzhboy 2026-12-15 回复）后需求发生变化：

1. **不再需要“同 release 多版本资产自动选最新”**：用户确认加 `--tag "PRE:llvm-"` 后已自动选最新，只是装出来的文件名带版本号 `clang-format-23.exe`，希望自动得到 `clang-format.exe`。
2. **一次拉取多个工具资产**：该 release 里每个工具是独立资产（`clang-format-23_windows-amd64.exe`、`clang-tidy-23_...`、`clangd-23_...`、`llvm-cov-23_...` 等十余个），用户希望一条命令按工具名列表拉取。
3. **实测发现 bug**：用 `--file "clang-format.exe,clang-tidy.exe"` 解 bundle 时在用户机器（`B:\llvm-tools`，非 NTFS）报 `❌ ERROR: extract: chtimes llvm-tools\bin\clang-format.exe: The parameter is incorrect.`，且只解出了第一个文件，后续文件被中断。

用户结果：多工具可一条命令拉到指定目录；解压在 FAT/exFAT 等盘上不再因归档时间戳失败；版本后缀可用现有选项优雅去掉，并写进文档与 issue 回复。

## 名词

- **资产候选集**：`install.Service.SelectDetector` 构造的 detector 链（`--asset` 过滤 + 系统/架构检测）在 `Detect(assets)` 后剩余的候选资产 URL 集合。单资产流程要求集合大小为 1，否则交互选择。
- **多资产选择**：新增 `download --all-assets`：候选集非空时不再收敛到 1 个，而是逐个处理全部候选。
- **解压时间戳回写**：解压后调用 `applyModTime` 把归档条目的 `ModTime` 写回文件（`internal/install/file_modes.go`）。

## 范围与非目标

范围：

- `internal/install/file_modes.go`：`applyModTime` 跳过不可表示的时间（Go 零值及 1980-01-01 之前），并补单测。
- `internal/install`：`Options.AllAssets`；`InstallRunner.RunAll`（或等价多资产入口，按顺序处理候选集）；按资产复用的重命名告警聚合。
- `internal/cli/download_cmd.go`、`internal/app/install.go`：`--all-assets` 参数与 `DownloadTarget` 的多资产分支。
- 文档：README（中英文）补 `--name` 去版本后缀与 `--all-assets` 示例；回复 issue #70。
- 测试：时间戳单测、多资产选择/失败聚合单测、CLI 分发测试（GR110）。

非目标：

- 不做“同 release 内同工具多版本自动选最新”（用户已确认不需要）。
- 不改 `install --add`、`update`、`installed.toml` 记录模型与 web 控制台：它们仍是单资产模型；`--all-assets` 仅属于 `download`。
- 不改 `--asset` 逗号 AND 链语义，也不新增 OR 运算符（多工具用单个 `REG:` 表达，或通过本次开关配默认平台收敛）。
- 不改变 bundle 资产的 `--file`/`--extract-all`/`--rename` 现有语义。

## 已确认事实与规范

- **事实 1（版本后缀重命名已可用，无需改代码）**：本机 master 实测 `eget install --tag "PRE:llvm-" --asset clang-format --to <dir> --name clang-format ...` 得到 `<dir>/clang-format.exe`；`--rename "clang-format-*.exe=clang-format.exe"` 同样得到 `clang-format.exe`。实现依据：`internal/install/runner_output.go` 的 `shouldUsePreferredExecutableName`（前缀匹配且剩余 token 命中 `hasVersionToken`）与 `renamedByGlobPattern`；`install --add` 会持久化 `name`/`rename`，`update` 继续生效。
- **事实 2（chtimes 失败根因）**：bundle `clang-tools-23_windows-amd64.tar.gz` 的条目 mtime 是 1970-01-01（`tar -tvzf` 实测）；`applyModTime` 只跳过 `time.Time{}` 零值，对 epoch 时间仍调用 `os.Chtimes`。NTFS 上成功（本地复现通过），用户 `B:` 盘报 Windows `ERROR_INVALID_PARAMETER`（FAT/exFAT 可表示的最早时间是 1980-01-01）。错误从 `writeArchiveEntry` 返回，被 `archive.go` 包装成 `extract: %w`，中止同批后续文件（用户目录只有 `clang-format.exe`，`clang-tidy.exe` 未解出）。
- **事实 3（多资产现状）**：`detectorChain.Detect` 在多候选时返回 `("", candidates, err)`；`runner_select.go` 的 `resolveCandidate` 要求落到单个 URL；`Run` 是单 URL 流程（下载→校验→解压→单个 `RunResult`）；`installed.Entry` 的 `Asset/URL` 为单值。
- 规范引用：SR1403/SR1404（最小充分改动）；GR109（不吞写入错误——本次对 Chtimes 仍保留错误语义，不吞错）；SR1101/SR1102（引用不复制规则）；SR1204（实施前范围确认仍在）。

## 总体方案

### 1) 解压时间戳修复（小 bugfix）

`applyModTime` 增加下界：`modTime.IsZero()` 或早于 `1980-01-01T00:00:00Z`（FAT/exFAT 最小可表示时间，也是 zip 格式下限）时直接返回 `nil`，不再调用 `os.Chtimes`；其余时间保持现有 `os.Chtimes` 与错误返回（不吞错，GR109）。覆盖所有回写调用点：`writeArchiveEntry`、`extract-all` 的目录回写、`runner.go` 的外层回写、`writeReaderWithModTime`、下载缓存路径。

### 2) `download --all-assets`（新能力，最小范围）

- 参数：`download` 新增布尔开关 `--all-assets`。
- 语义：正常跑 detector 链得到候选集后：
  - 候选取法：`Detect` 返回成功单值 → 该单资产（行为同前）；返回 `("", candidates, err)` 且 `len(candidates) > 0` → 全部 candidates；`len(candidates) == 0` → 原错误照常返回。
  - 逐个资产走现有单资产处理流程（缓存/校验/进度/解压/`--file`/`--extract-all`/`--rename`），顺序按 release 资产顺序，串行执行。
  - `--to` 必须是目录目标（未显式或已存在目录、或以分隔符结尾）；显式文件目标时报错 `--all-assets requires a directory target`。
  - 失败策略：单个资产失败继续处理其余资产，最后输出失败清单并返回非零错误。
  - `--rename` 未匹配告警在整批结束后统一汇总（避免每个资产各自对别的工具的规则告警）。
- 多工具过滤写法：`--asset "REG:^(clang-format|clang-tidy|clangd|llvm-cov|llvm-profdata|llvm-symbolizer)-"` + `--system windows/amd64`（或默认本机平台）；文档给出该示例。

### 3) 版本后缀重命名：只补文档与回复

不新增代码；在 README/README.zh-CN 的安装示例补 `--name clang-format` 与 `--rename <glob>` 两种写法，并在 issue 回复里给出验证过的命令。

## 架构

```text
internal/install (owner)
  ├─ file_modes.go        // applyModTime: 跳过 <1980 或零值；其余 Chtimes 错误仍返回
  ├─ options.go           // Options.AllAssets bool
  ├─ runner_multi.go(新)   // RunAll(target, opts) ([]RunResult, error): 取候选集并逐个调用单资产流程
  └─ runner.go            // 把单 URL 主流程收敛为可复用函数；RunAll 复用；rename 表告警按整批聚合
internal/install/detect   // 不改公开接口：复用 Detect 的多候选返回
internal/cli
  └─ download_cmd.go      // --all-assets 绑定与透传（download options 映射）
internal/app
  └─ install.go           // DownloadTarget: AllAssets 时走 RunAll，否则原单资产路径
docs
  └─ README.md / README.zh-CN.md 示例补充
```

同一工作区同类实现参照：单资产入口在 `InstallRunner.Run`，CLI 选项在 `internal/cli/download_cmd.go`，装配在 `internal/cli/wiring.go`。

## 关键流程

```text
eget download --tag "PRE:llvm-" --asset "REG:^(clang-format|clang-tidy)-" --all-assets --to ./tools --rename "clang-format-*.exe=clang-format.exe,clang-tidy-*.exe=clang-tidy.exe" cpp-linter/clang-tools-static-binaries
  └─ app.DownloadTarget → opts.AllAssets=true → runner.RunAll
       ├─ finder.Find() → detector.Detect(assets)
       │    ├─ 单值 → [url]
       │    └─ (candidates, err) → candidates（多工具列表）→ [url1, url2, ...]
       └─ for url in urls: 下载 → 校验 → 解压/输出（沿用单资产逻辑，to 为目录）
             ├─ 单资产失败：记录并继续
             └─ 结束：输出失败清单；有失败则返回错误（退出码非 0）
```

## 安全、数据、运维与回滚

- 不涉凭据/Secret 变更；不改变安全边界。
- 数据：仅写用户指定的输出目录；不迁移持久数据；`installed.toml` 结构与 `install --add` 记录不变。
- 运维影响：`--all-assets` 会下载多个资产，网络与磁盘占用按候选数量线性增长；进度与失败清单在终端可见。
- 回滚：逐提交 revert，或重新安装上一版 release 二进制；无外部状态残留。

## 决策

- **D1（采纳）**：chtimes 修复放在 `applyModTime`，只跳过 Go 零值与 1980 年之前的不可表示时间；保留其余 `os.Chtimes` 错误向上返回。理由：根因是归档使用 epoch 时间，最小修复且不吞错（GR109）。
- **D2（采纳）**：放弃“版本感知资产排序/自动选最新”功能。理由：用户明确不需要，`--tag "PRE:llvm-"` 已解决选流。
- **D3（采纳）**：多资产只做 `download --all-assets`，候选集直接复用现有 detector 链的多候选输出，不改 `detect` 接口、不改 `installed` 记录模型和 `update`。理由：用户诉求是“一次拉取”，install/add/update 的单资产模型不在本次范围。
- **D4（采纳）**：多工具 OR 语义用 `REG:` 表达，不改 `--asset` 逗号 AND 语义。理由：兼容既有文档与行为。
- **D5（采纳）**：版本号后缀重命名不新增能力：`--name clang-format` 或 `--rename` glob 已满足，补文档与回复即可。

## 待确认事项

1. 开关名 `--all-assets` 是否可接受；是否需要同时支持 `install`（不带 `--add`）？
2. 失败策略：逐资产继续、最后汇总非零退出是否可接受？
3. 时间戳只跳过 1980 之前、其他 `Chtimes` 失败仍算致命错误，是否可接受？

## 结论与人工计划 Gate

- 本设计为 `Draft 0.1`，只确立方案与取舍，不授权实施。
- 等待人工确认（批准一句话即可）：确认后按“总体方案”三部分直接实施（改动小且清晰，计划可省略或按需补一行任务清单）；批准后才开始编码与提交。
- 实施验收：`go test ./internal/install ./internal/cli ./internal/app`（含新单测）通过；本机复现 `--all-assets` 命令与 `--name clang-format` 安装；issue #70 回复更新。
