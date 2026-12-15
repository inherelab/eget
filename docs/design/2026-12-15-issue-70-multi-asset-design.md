<!-- template_id: design; template_version: 1.2.0 -->
# eget 多资产下载与解压时间戳修复 设计

> 状态：Draft 0.2 / 待人工计划批准

## 修订记录

| 版本 | 日期 | 作者 | 摘要 |
|---|---|---|---|
| 0.1 | 2026-12-15 | inhere | 初稿：issue #70 三点跟进——解压时间戳回写（chtimes）失败修复、`download --all-assets` 多资产选择、版本后缀重命名沿用现有 `--name`/`--rename` |
| 0.2 | 2026-12-15 | inhere | 按独立评审（6.3-astra，BLOCKED：3 blocking / 6 corrective）修订：新增批量检测契约（平台精确匹配、无兜底、与 `--select-first`/`--fallback-versions` 互斥）；批内输出冲突用 staging 判重；固定跨层接口与 `installOptionsFromDownload` 映射；验收改 `go test ./...`；修正时间戳根因与回滚描述；注明时间戳修复已单独落地 `cec6f3d` |

> 仅语义变化递增版本；纯 identity/provenance/元数据纠正沿用原版本，并在 Git/进度记录中留痕。

## 公开声明

- 思考模式：`RIGOROUS`
- 核心目标：解决 issue #70 最新回复里的两个实际问题（用户在非 NTFS 卷上解压报 `chtimes` 失败并中断后续文件；一次拉取同一 release 的多个工具资产），并回答“版本号后缀如何自动去掉”。
- scope freeze（allowed_scope）：`internal/install`、`internal/install/detect`（批量检测契约）、`internal/cli`（`download` 开关绑定与选项映射）、`internal/app`（批量下载入口）、README 两份文档、issue 回复。
- non_goals：见“范围与非目标”。expansion_policy：`DEFER_OR_REQUEST`。
- review budget：1 轮修订后确认（本机工具档；评审由 6.3-astra 子代理完成，已出 BLOCKED 报告并据此修订本节 0.2）。
- 停止条件：需要改变既有外部接口语义、`installed` 记录 schema 或涉及持久数据迁移时停止并请求确认；新增 `download` 开关在 scope 内。

## 背景与目标

issue #70 跟进（用户 mzhboy 2026-12-15 回复）后需求发生变化：

1. **不再需要“同 release 多版本资产自动选最新”**：用户确认加 `--tag "PRE:llvm-"` 后已自动选最新，只是装出来的文件名带版本号 `clang-format-23.exe`，希望自动得到 `clang-format.exe`。
2. **一次拉取多个工具资产**：该 release 里每个工具是独立资产（`clang-format-23_windows-amd64.exe`、`clang-tidy-23_...`、`clangd-23_...`、`llvm-cov-23_...` 等十余个），用户希望一条命令按工具名列表拉取。
3. **实测发现 bug**：用 `--file "clang-format.exe,clang-tidy.exe"` 解 bundle 时在用户机器（`B:\llvm-tools`）报 `❌ ERROR: extract: chtimes llvm-tools\bin\clang-format.exe: The parameter is incorrect.`，且只解出了第一个文件，后续文件被中断。

用户结果：多工具可一条命令拉到指定目录且不静默相互覆盖；解压写入归档时间戳不再因卷不支持该时间而失败；版本后缀可用现有选项优雅去掉，并写进文档与 issue 回复。

## 名词

- **批量候选**：`download --all-assets` 下，同时满足“通过 `--asset` 过滤链”且“资产名精确匹配目标 OS 与架构（`osMatch && archMatch`）”的资产 URL 集合。
- **staging 目录**：批量下载时为每个资产准备的临时输出子目录（`<to>/.eget-all-assets-<rand>/<asset-index>`），用于在移入最终路径前判定批内同路径冲突。
- **解压时间戳回写**：解压后调用 `applyModTime` 把归档条目的 `ModTime` 写回文件（`internal/install/file_modes.go`）。

## 范围与非目标

范围：

- `internal/install/file_modes.go`：`applyModTime` 跳过 Go 零值及 1980-01-01（UTC）之前的时刻，补单测（**已作为 `cec6f3d` 独立落地**）。
- `internal/install/detect`：新增批量检测契约（如 `MultiDetector.DetectAll([]string) ([]string, error)`），不改变现有 `Detect` 行为；补 `detect` 包测试。
- `internal/install`：`Options.AllAssets`；`InstallRunner.RunAll`（可选接口 `MultiRunner`）；staging 判重与移动；失败汇总；`--rename` 告警整批聚合。
- `internal/cli/download_cmd.go`（开关绑定）、`internal/cli/options.go` 的 `installOptionsFromDownload`（选项映射）、`internal/app/install.go`（批量下载入口与 fake 测试）。
- 文档：README（中英文）补 `--name` 去版本后缀与 `--all-assets` 示例；回复 issue #70。
- 验收：开发期 focused 测试，完成后全仓 `go test ./...`。

非目标：

- 不做“同 release 内同工具多版本自动选最新”（用户已确认不需要）。
- 不改 `install --add`、`update`、`installed.toml` 记录模型与 web 控制台：它们仍是单资产模型；`--all-assets` 仅属于 `download`。
- 不改 `--asset` 逗号 AND 链语义，不新增 OR 运算符（多工具用单个 `REG:` 表达）。
- 不改 bundle 资产的 `--file`/`--extract-all`/`--rename` 单资产语义。

## 已确认事实与规范

- **事实 1（版本后缀重命名已可用，无需改代码）**：本机 master 实测 `eget install --tag "PRE:llvm-" --asset clang-format --to <dir> --name clang-format ...` 得到 `<dir>/clang-format.exe`；`--rename "clang-format-*.exe=clang-format.exe"` 同样得到 `clang-format.exe`。实现依据：`internal/install/runner_output.go` 的 `shouldUsePreferredExecutableName`（前缀匹配且剩余 token 命中 `hasVersionToken`）与 `renamedByGlobPattern`；`install --add` 会持久化 `name`/`rename`，`update` 继续生效。
- **事实 2（chtimes 失败根因与推断边界）**：bundle `clang-tools-23_windows-amd64.tar.gz` 的条目 mtime 是 1970-01-01（`tar -tvzf` 实测）；原 `applyModTime` 只跳过 `time.Time{}` 零值，对 epoch 时间仍调用 `os.Chtimes`。NTFS 上成功（本机复现通过）；用户 `B:` 卷报 Windows `ERROR_INVALID_PARAMETER`，推断其卷不接受 1980 之前的文件时间（未直接确认该卷文件系统）。错误从 `writeArchiveEntry` 返回，被 `archive.go` 包装成 `extract: %w`，中止同批后续文件（用户目录只有 `clang-format.exe`，`clang-tidy.exe` 未解出）。
- **事实 3（多资产生现状）**：`detectorChain.Detect` 的 `(candidates, err)` 不能直接当“平台匹配集合”：`systemDetector.Detect` 还会返回仅 OS 匹配、架构未定的候选，OS 完全不匹配时的全部资产（`no candidates found`），且 priority/libc 命中会收敛为单值；链中前置 detector 单命中会在 `detect/detectors.go:57-67` 提前返回、跳过系统检测。`Run` 是单 URL 流程；`installed.Entry` 的 `Asset/URL` 为单值。
- **事实 4（跨层现状）**：`app.Service.Runner` 静态类型 `install.Runner` 仅声明 `Run`；`DownloadTarget` 返回 `(RunResult, error)`；`download` 选项映射在 `internal/cli/options.go` 的 `installOptionsFromDownload`；`internal/cli/handlers.go` 的 `download` 分支直接返回 `DownloadTarget` 的错误（`cmd/eget/main.go` 据此退出 1）。
- **事实 5（其他调用点）**：`applyModTime` 的调用点包括 `archive.go`（`writeArchiveEntry`、extract-all 目录回写）、`runner.go` 外层回写、`file_modes.go` 的 `writeReaderWithModTime`、`runner_download.go` 缓存路径（已有意用 `_ =` 忽略）、`system7z.go` 相关路径；本次修复只改 helper 判断，不改变各调用点的错误传播策略。
- 规范引用：SR1403/SR1404（最小充分改动）；GR109（不吞写入错误——helper 仍返回 Chtimes 错误，不吞）；GR110（CLI 经真实分发测试）；SR1101/SR1102；SR1204（实施前范围确认仍在）。

## 总体方案

### 1) 解压时间戳修复（已实现 `cec6f3d`）

`applyModTime`：`modTime.IsZero()` 或 `modTime.Before(1980-01-01T00:00:00Z)` 时返回 `nil`，不调用 `os.Chtimes`；其余时间保持现有 `os.Chtimes` 与错误返回。修复保证只覆盖“跳过下界之前的时刻”：UTC 比较下，负时区本地 1980-01-01 凌晨对应的 UTC 时刻可能仍被保守跳过（仅 mtime 元数据，可接受）；其他卷错误（如只读/权限）仍按原调用点语义返回或忽略。

### 2) `download --all-assets`（新能力，仅 download）

- **开关**：`download` 新增布尔 `--all-assets`；与 `--select-first`、`--fallback-versions > 0` 互斥，组合时报错；`--prerelease`/`--tag`/`--system`/`--asset`/`--file`/`--extract-all`/`--rename` 照常可用。
- **批量检测契约**（`internal/install/detect`）：新增 `DetectAll(assets []string) ([]string, error)`（由 chain 与 system detector 实现；现有 `Detect` 不变）：
  - 顺序应用所有 `--asset` 过滤器（AND），单命中不提前短路；
  - 平台过滤只保留 `osMatch && archMatch` 的资产；**不做** os-only 候选、全量兜底、priority/libc 收敛（批量语义 = 全部匹配）；
  - `--system all` 时取过滤后可安装资产全集；
  - 结果为空 → 返回 `no assets match <goos>/<goarch>` 错误，不降级下载其他平台资产。
- **输出与冲突**：
  - `--to` 必须为目录：未设置/空 → 当前目录；已存在目录、或将新建且 basename 无扩展名的路径 → 目录（不存在则创建）；已存在普通文件、或 basename 带扩展名的路径 → 错误；`--to -` → 错误。示例统一写 `--to ./llvm-tools`（无扩展名按目录）。
  - 批内同一路径不得被两个资产产出：每个资产先写到 `<to>/.eget-all-assets-<rand>/<index>/`（复用现有单资产流程，仅输出根换成 staging），完成后把其产出文件逐个 `moveFile` 到最终相对路径；移动前检查批内已产出路径集合（Windows 下大小写不敏感归一）；若本资产任一产出路径已在集合中 → 该资产记为失败（错误 `output conflict: <path> already produced by <asset>`），删除其 staging、不覆盖先前资产产物；否则移动并登记。与历史运行遗留文件的关系同单资产（允许覆盖）；staging 根目录在整批结束时（含失败）由 defer 清理。
- **状态隔离**：每个资产使用独立的 `opts` 副本；每轮开始把 `Verify` 重置为 CLI 原值（通常为空），再由该资产的 asset digest 填充；`checksumAsset(url, assets)` 始终使用 finder 返回的完整 release 资产集与原 finder。
- **失败与退出**：逐资产执行，单个失败继续后续资产；整批结束后向 stderr 打印一次失败清单（URL + 错误），并返回 `N of M assets failed` 错误（由 `download` 分支原样返回 → 进程退出 1，清单不重复打印）。
- **`--rename` 告警**：沿用现有近似判定（按最终输出 basename 是否包含规则目标名，不精确追踪命中的来源规则），整批结束后用全部产出文件一次性调用 `warnUnmatchedRenamePatterns`；整批零产出时不告警。
- **多工具过滤写法**：`--asset "REG:^(clang-format|clang-tidy|clangd|llvm-cov|llvm-profdata|llvm-symbolizer)-"` + `--system windows/amd64`（或默认本机平台）；文档给出该示例。

### 3) 版本后缀重命名：只补文档与回复

不新增代码；在 README/README.zh-CN 的安装示例补 `--name clang-format` 与 `--rename <glob>` 两种写法，并在 issue 回复里给出验证过的命令。

## 架构

```text
internal/install/detect (owner: 批量检测契约)
  └─ detectors.go         // 新增 DetectAll：链不短路 + 平台精确匹配(只 matches) + 无兜底
internal/install (owner)
  ├─ file_modes.go        // applyModTime 下界（已落地 cec6f3d）
  ├─ options.go           // Options.AllAssets bool
  ├─ runner_multi.go(新)   // RunAll(target, opts) ([]RunResult, error)：
  │                       //   候选 → staging 输出 → 批内冲突判重 → moveFile → 失败汇总
  │                       //   可选接口 type MultiRunner interface { RunAll(string, Options) ([]RunResult, error) }
  └─ runner.go            // 单 URL 主流程收敛为可复用函数；仍实现 Runner.Run（接口不变，fakes 不受影响）
internal/cli
  ├─ download_cmd.go      // --all-assets 绑定
  ├─ options.go           // installOptionsFromDownload 映射 AllAssets
  └─ handlers.go          // download 分支：AllAssets 时调 app.DownloadAllTarget，否则原路径
internal/app
  └─ install.go           // 新增 DownloadAllTarget(target, opts) ([]RunResult, error)：
                          //   runner 断言 MultiRunner 后调 RunAll；未实现时返回错误
docs
  └─ README.md / README.zh-CN.md 示例补充
```

同工作区同类实现参照：单资产入口在 `InstallRunner.Run`（`internal/install/runner.go`），CLI 选项绑定在 `internal/cli/download_cmd.go`，映射在 `internal/cli/options.go`，装配在 `internal/cli/wiring.go`。

## 关键流程

```text
eget download --tag "PRE:llvm-" --asset "REG:^(clang-format|clang-tidy)-" --all-assets --to ./llvm-tools
  └─ cli handlers.download → app.DownloadAllTarget → runner.(MultiRunner).RunAll
       ├─ finder.Find() → detector.DetectAll(assets)          // 精确平台匹配，无兜底
       │    └─ 候选 [url1, url2, ...]；空 → 错误
       ├─ stagingRoot = <to>/.eget-all-assets-<rand>（defer 清理）
       └─ for i, url := range urls:
             ├─ 单资产流程（独立 opts 副本，输出根 = stagingRoot/<i>）  // 下载→校验→解压
             ├─ 单资产失败：记入失败清单，继续
             └─ 成功：产出路径逐一判重 → 冲突则记失败并删本资产 staging
                                  → 不冲突则 moveFile 到最终路径并登记
       └─ 结束：一次打印失败清单；有失败返回 "N of M assets failed"（退出码 1）
```

## 安全、数据、运维与回滚

- 不涉凭据/Secret 变更；不改变安全边界。
- 数据：只写用户指定的输出目录与 staging 子目录；不迁移持久数据；`installed.toml` 结构与 `install --add` 记录不变；历史运行遗留的同名文件仍按单资产语义允许覆盖。
- 运维影响：`--all-assets` 下载量随候选数线性增长；staging 会在输出目录下临时占用空间（同批产出大小），进程被杀时该隐藏目录可能残留，需要手动删除（正常结束/失败都会清理）。
- 回滚：逐提交 revert 或重装上一版 release 二进制。注意：revert 不恢复已被覆盖的历史输出文件，不清理下载缓存（`{cache_dir}/pkg-cache` 等）或异常退出残留的 staging 目录。

## 决策

- **D1（采纳，已实现）**：chtimes 修复放在 `applyModTime`，跳过 Go 零值与 UTC 1980-01-01 之前的时刻；其余 `os.Chtimes` 错误向上返回，不吞错（GR109），调用点传播策略不变。
- **D2（采纳）**：放弃“版本感知资产排序/自动选最新”功能。理由：用户明确不需要，`--tag "PRE:llvm-"` 已解决选流。
- **D3（采纳）**：多资产只做 `download --all-assets`，不改 `installed` 记录模型、`install --add` 与 `update`。
- **D4（采纳）**：多工具 OR 语义用 `REG:` 表达，不改 `--asset` 逗号 AND 语义。
- **D5（采纳）**：版本号后缀重命名不新增能力：`--name clang-format` 或 `--rename` glob 已满足，补文档与回复即可。
- **D6（采纳）**：批量候选集由新的 `DetectAll` 契约给出（精确 OS+arch、无兜底、全量保留），不复用 `Detect` 的多候选返回值；`--all-assets` 与 `--select-first`/`--fallback-versions` 互斥。
- **D7（采纳）**：批内输出冲突用 staging 判重，冲突资产失败且不覆盖先前资产产物。

## 待确认事项

1. 开关名 `--all-assets`、仅 `download`、与 `--select-first`/`--fallback-versions` 互斥，是否可接受？
2. 批内冲突策略（staging 判重、冲突资产失败不覆盖）是否可接受？
3. 批量模式不做 priority/libc 收敛（全部匹配资产都拉，包括同 OS 的 gnu/musl 变体）是否可接受？
4. 时间戳修复 `cec6f3d` 已落地，确认其范围（跳过 1980 前时间、其他 Chtimes 错误仍传播）即可；如需回滚单独 revert。

## 结论与人工计划 Gate

- 本设计为 `Draft 0.2`，只确立方案与取舍，不授权多资产部分实施；时间戳修复已在 `cec6f3d` 独立落地。
- 等待人工确认（批准一句话即可）：确认后按“总体方案” 2)、3) 实施；改动超过 3 个逻辑文件，确认即视为 SR1204 范围确认。
- 实施验收：开发期跑 focused 测试（`go test ./internal/install ./internal/install/detect ./internal/cli ./internal/app -run <相关>`），完成后全仓 `go test ./...` 通过；本机复现 `--all-assets` 命令与 `--name clang-format` 安装；issue #70 回复更新。
