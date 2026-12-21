# 配置说明

本文档用于说明 `eget` 配置文件。README 中只保留简要介绍；需要完整字段和目录语义时，以本文档为准。

## 配置查找顺序

`eget` 会按以下顺序解析配置文件：

1. `EGET_CONFIG`
2. `{EGET_CONFIG_DIR}/eget.toml`
3. 旧路径 `~/.eget.toml`
4. 当前目录 `eget.toml`
5. XDG / home fallback 路径，例如 `~/.config/eget/eget.toml`

`EGET_CONFIG` 只影响 `eget.toml` 文件位置；`EGET_CONFIG_DIR` 会影响默认配置目录，包括 `.env`、`eget.toml`、`installed.toml` 和 `sdk.installed.json`。

创建默认配置：

```bash
eget config init
```

默认写入：

```text
~/.config/eget/eget.toml
```

`eget` 还会加载同目录下的 dotenv 文件：

```text
~/.config/eget/.env
```

如果设置了 `XDG_CONFIG_HOME`，dotenv 路径也会跟随配置目录：

```text
$XDG_CONFIG_HOME/eget/.env
```

如果设置了 `EGET_CONFIG_DIR`，dotenv 路径为：

```text
{EGET_CONFIG_DIR}/.env
```

`.env` 文件是可选的。它会在 `eget.toml` 之前加载，因此配置文件可以继续通过 gookit/config 的环境变量展开引用敏感信息或内部配置：

```dotenv
GITHUB_TOKEN=...
PROXY_URL=http://127.0.0.1:7890
EGET_SELF_UPDATE_SOURCE=https://example.com/tools/eget/
EGET_WEB_TOKEN=your-console-token
```

```toml
[global]
github_token = "${GITHUB_TOKEN}"

[http_proxy]
url = "${PROXY_URL}"
```

这里设置的都是普通环境变量，因此 `eget web` 会读取**当前配置目录**（设置了 `EGET_CONFIG_DIR` 时即该目录）下 `.env` 中的 `EGET_WEB_TOKEN`；`--token` 仍然优先，其次 `EGET_WEB_TOKEN`，再取 `[web].token`，三者都没有才自动生成。

不要把 `.env` 提交到版本库。

## GitHub Token 解析

`api.github.com` 请求按以下顺序取认证 token：

1. `--github-token` / `[global] github_token`（支持 `@<文件路径>` 引用）
2. 环境变量 `EGET_GITHUB_TOKEN`、其次 `GITHUB_TOKEN`（同样支持 `@<文件路径>`）
3. `gh auth token` —— 复用 GitHub CLI 已保存的登录 token（即使它存在 OS keyring 里）
4. `git credential fill`（`github.com`）—— 复用当前 git credential helper（如 Git Credential Manager）保存的登录凭据

工具类 fallback 每个进程至多执行一次，helper 的交互提示已禁用并带短超时，不会卡住请求。全部取不到
时保持匿名请求（未认证 API 限额 60 次/小时），这就是出现 "403 API rate limit exceeded" 的原因。

第 3–4 步取到的 token 只用于 `api.github.com` 请求。如果 GitHub 返回 `401 Bad credentials`（gh 登录
过期、或 git 凭据已失效），eget 会改用匿名重试该请求、只提示一次，并在本进程内不再使用该 token——
过期的本机登录因此不会再让本来能匿名工作的命令失败。设置环境变量 `EGET_DISABLE_EXTERNAL_TOKEN=1`，
或配置文件 `[global] disable_external_token = true`，可完全跳过本机登录复用。你自己配置的 token
（第 1–2 步）不会被丢弃：它的 401 会照旧报错，因为那是你自己的凭据问题。

## 配置导入导出

在旧机器导出可迁移配置：

```bash
eget config export portable.toml
```

默认不会导出整个 `[global]`，因为它通常包含目标目录、缓存目录、代理和 token 等机器相关配置。确实需要完整备份时显式添加：

```bash
eget config export --with-global complete.toml
```

省略输出文件时，命令只向 stdout 输出纯 TOML，适合重定向或管道处理。输出文件与当前活动配置指向同一个文件时会拒绝执行，避免截断源配置。导入到新机器：

```bash
eget config import portable.toml
eget config import --force portable.toml
```

目标配置已存在时默认要求交互确认，`--force` 跳过确认。来源文件与目标配置指向同一个文件时会拒绝执行。来源文件不含 `[global]` 时保留目标机器当前的 `[global]`；来源文件包含 `[global]` 时替换它。其它顶层配置块都以来源文件为准整体替换，不做 package 逐项合并。导入会先完整校验 TOML，再安全替换目标文件；重新序列化会丢失来源文件原有的注释和排版。

## 写回行为

修改配置的操作（`eget add`、`eget config set`、`eget rm --purge`）是**就地改写**而不是整篇重新序列化，合并逻辑由
[`gookit/ext/tomlkit`](https://github.com/gookit/ext/tree/main/tomlkit) 提供：

- 解析内容没有变化的表，保留原文（含注释、键顺序与格式）；
- 发生变化的表，内部未改动的键行（连同其注释）原样保留，只有变更/新增的键重新渲染；
- 从配置中移除的表整体删除；
- 只包含默认值的表，不会被写进本来没有它的文件。

合并结果在写盘前会再解析一次校验：若无法回环解析，则回退为整篇原子重写，绝不会写出损坏的配置。

> `eget config import` 是例外：它按设计整体替换目标文件，因此不保留源文件的注释与格式。

## 配置块

支持的配置块：

- `[global]`: 全局默认值、网络和缓存配置。
- `[http_proxy]`: 首选的全局 HTTP 层代理配置。
- `[api_cache]`: provider 元数据 API 响应缓存。
- `[cache_mirror]`: 局域网缓存 mirror 客户端配置。
- `[web]`: `eget web` 控制台的默认值（host、token、allow_host、read_only、auto_open、cache_root 等）。token 可选：`--token` 优先，其次 `EGET_WEB_TOKEN`，再取 `[web].token`，都没有才自动生成。
- `[ghproxy]`: GitHub URL 重写代理。
- `["owner/repo"]`: ~旧版直接 package 配置~。
- `[packages.<name>]`: 命名 package 配置。
- `[pkg_templates.<name>]`: 可复用的 package URL template 配置。
- `[sdk.<name>]`: SDK 下载和 index 配置。
- `[ext.<name>]`: 外部包管理器配置。

## Global 配置

示例：

```toml
[global]
target = "~/.local/bin"
gui_target = "~/Applications"
cache_dir = "~/.cache/eget"
user_agent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/148.0.0.0 Safari/537.36"
system = ""
sys7z_path = ""
chunk_concurrency = 0
batch_concurrency = 0
ignore_update_packages = []
sdk_target = "~/.local/sdks"
sdk_ext_map = { windows = "zip", linux = "tar.gz", darwin = "tar.gz" }
ext_package_mode = "off"
```

字段说明：

- `target`: CLI 工具默认安装目录。
- `gui_target`: 免安装 GUI 应用默认安装目录。macOS 默认 `~/Applications`（这类应用是 `*.app` bundle），其他平台没有默认值。
- `cache_dir`: 缓存根目录。原始下载缓存、API cache、SDK 下载缓存和 SDK index 都基于此目录派生。
- `proxy_url`: 旧版 HTTP 层代理 fallback。优先使用 `[http_proxy].url`；只有未配置 `[http_proxy]` 时才会读取 `global.proxy_url`。
- `user_agent`: HTTP 请求默认 `User-Agent`。为空时使用内置浏览器 UA；配置后覆盖默认值。
- `system`: 默认目标平台，格式为 `GOOS/GOARCH`，例如 `windows/amd64`。
- `sys7z_path`: 可选 7z 可执行文件路径。为空时会从 `PATH` 依次查找 `7z`、`7zz`、`7za`。
- `chunk_concurrency`: 远程下载分块并发数。`0` 表示使用内置默认行为。
- `batch_concurrency`: 批量 package 操作和更新检查并发数。`0` 自动选择最多 6 个 worker，`1` 强制串行，大于 `1` 表示最多使用该数量的 worker。
- `ignore_update_packages`: 在 `list --outdated`、`update --check`、`update --all` 中跳过的 package 名称。也可以在 package 配置里用 `ignore_update = true` 单独声明，这样的配置更内聚、便于分享。
- `sdk_target`: SDK 安装根目录。SDK 配置里的相对 `target` 会基于该目录解析。
- `sdk_ext_map`: SDK 默认归档扩展名映射，key 使用 Go OS 名称。SDK 级别 `ext_map` 会覆盖它。
- `ext_package_mode`: 外部管理器安装的包是否参与 `list` / `update`。`off`（默认）保持现有行为且不启动任何管理器进程；`on` 让两个命令默认包含全部已配置管理器，等价于默认带 `--with-ext all`。其他取值会报错。

目录语义：

- `download` 未指定 `--to` 时默认使用 `cache_dir`。
- `install` 和 `download` 会优先复用 `{cache_dir}/pkg-cache/` 中已有的 package 下载缓存。
- API cache 文件写入 `{cache_dir}/api-cache/`。
- SDK 归档下载缓存写入 `{cache_dir}/sdk-downloads/`。
- SDK index JSON 缓存写入 `{cache_dir}/sdk-index/`。

## HTTP Proxy

使用 `[http_proxy]` 配置全局 HTTP 层代理：

```toml
[http_proxy]
enable = true
url = "http://127.0.0.1:10801"
exclude = ["mydev.com", "*.corp.local", "10.0.0.0/8"]
```

字段说明：

- `enable`: 是否启用配置中的 HTTP 代理。`false` 会禁用该配置代理。
- `url`: GitHub 查询、远程下载和 SDK 请求使用的代理地址。为空时禁用该配置代理。
- `exclude`: host 匹配规则，匹配到的请求会跳过配置代理。

app 级 `--no-proxy` 选项会在单次运行中禁用配置代理。`NO_PROXY=1`、`NO_PROXY=true`、`NO_PROXY=yes` 或 `NO_PROXY=on` 也会禁用配置代理。其他逗号分隔的 `NO_PROXY` 值，例如 `NO_PROXY=mydev.com,*.corp.local`，会合并到 `exclude`。

请求 `localhost`、回环地址、私网地址（RFC 1918 与 IPv6 ULA）和链路本地地址时始终直连：无论代理来自配置还是环境变量，都不需要额外写 `exclude` 规则，本地服务与局域网镜像可直接访问。

未配置 `[http_proxy]` 时仍会读取 `global.proxy_url` 作为旧版 fallback。`[http_proxy]` 是首选配置，并且存在时优先于 `global.proxy_url`。

## API Cache

示例：

```toml
[api_cache]
enable = true
cache_time = 1800
```

字段说明：

- `enable`: 是否缓存已知 provider 的元数据响应，默认值为 `true`；设置为 `false` 可关闭 API cache。
- `cache_time`: 缓存有效期，单位为秒。

> API cache 会缓存 GitHub API、GitLab/Gitea release API、SourceForge files 列表等已知 provider 的 `GET` 响应。缓存文件目录为 `{cache_dir}/api-cache/`。

## Cache Mirror

`[cache_mirror]` 让 `install`、`download` 和 `sdk install` 在回源下载前先尝试局域网内 `eget web` 提供的缓存镜像。

```toml
[cache_mirror]
enable = true
url = "http://192.168.1.10:8787"
timeout = 5
fallback = true
token = "<eget web 启动时打印的 token>"
```

字段说明：

- `enable`: 是否在回源下载前启用 cache mirror 查询。
- `url`: mirror 服务基础地址，通常指向 `eget web --host 0.0.0.0 --token <token>` 启动的服务（默认端口 `8787`）。
- `timeout`: mirror 连接、TLS 握手和响应头超时时间，单位为秒。小于等于 `0` 时使用默认 5 秒。该值不限制完整文件 body 下载耗时，因此大文件在服务端开始响应后可以继续下载超过该时长。
- `fallback`: 为 `true` 时，mirror miss 或错误后继续回源；为 `false` 时，mirror miss 或错误会直接终止下载。
- `token`: mirror 服务端的控制台 token，与服务端 `eget web` 实际使用的值相同（来自 `--token`、`EGET_WEB_TOKEN` 或服务端 `[web].token`）。mirror 端点受该 token 保护，因此另一台机器必须携带；不带 token 的请求会被回答 `401`。

第一版 mirror 协议使用基于缓存相对路径的 path-key，因此可以直接复用 mirror 机器上已有的老缓存文件。mirror 只是下载优化，不是信任根；已有 checksum 配置仍会在后续流程中执行校验。

### 已知工具的全离线安装

联网机器先正常查询或安装目标，让同一个 cache root 下的 `api-cache` 和 `pkg-cache` 都完成预热，然后启动镜像服务：

```bash
eget install owner/tool
eget web --host 0.0.0.0 --token "$EGET_WEB_TOKEN"
```

离线客户端已知道 repo、package alias 或 pkg-template target 时，使用严格模式：

```toml
[cache_mirror]
enable = true
url = "http://192.168.1.10:8787"
fallback = false
```

`fallback = false` 会同时禁止 provider metadata 和资产下载回源。缺少 metadata 时错误包含 `cache mirror metadata miss`；metadata 存在但缺少资产时错误包含 `cache mirror miss`。`api_cache.enable = false` 只关闭普通 API cache 策略，不会禁用 metadata mirror；mirror 命中的 metadata 仍会暂存到本地 `api-cache`，供当前解析和后续复用。

一期只支持客户端已经知道的 target，不支持从 mirror 服务搜索或列出可安装工具。package/version/platform catalog 属于后续独立阶段。

`[cache_mirror]` 是客户端侧的 mirror 查询配置。服务端访问保护是 `eget web` 的运行时配置：

```bash
eget web --host 0.0.0.0 --token "$EGET_WEB_TOKEN"
```

`eget web` 默认输出 text 请求日志；需要结构化 JSON lines 时再增加 `--json-log`。

mirror 端点受控制台 token 保护。另一台机器通过 `[cache_mirror] token` 传入同一个值；留空时每个 mirror 请求都会得到 `401`，随后由 `fallback` 决定是回源还是报错终止。

远程客户端还要通过服务端的 **Host 白名单**：`eget web` 只接受 `localhost`、`127.0.0.1`、`::1`、`0.0.0.0` 和监听用的 `--host` 值，不匹配时在**校验 token 之前**就返回 `403 host not allowed`。客户端用 IP 或主机名访问时，需在服务端用 `--allow-host 192.168.1.10` 列出该名称，或在 `[web]` 中设 `allow_host = ["*"]`。服务端的长参数也可以全部收进 `[web]`：

```toml
[web]
host = "0.0.0.0"
token = "<the token>"
allow_host = ["*"]
```

之后只需 `eget web` 即可提供 mirror。

## Web 控制台

`[web]` 是 `eget web` 服务端的默认值，命令行参数优先，其取值同时作用于 cache mirror 端点。

示例：

```toml
[web]
host = "0.0.0.0"
token = ""
allow_host = ["192.168.1.10", "*.lan"]
read_only = false
allow_mutations = false
auto_open = false
cache_root = "all"
no_cache_index = false
```

字段说明：

- `host`: 监听地址。默认 `127.0.0.1`；非 loopback 时必须有 token 来源。
- `token`: 可选的控制台与 cache mirror token。优先级：`--token` > `EGET_WEB_TOKEN` > 此处；都没有时 loopback 监听下自动生成。以明文保存，请确保配置文件仅所有者可读。`eget config export`（不加 `--with-global`）会剔除该键。
- `allow_host`: 追加允许的 `Host` 头，与逗号分隔的 `--allow-host` 合并。单个 `"*"` 允许任意 Host（关闭防 DNS rebinding 的白名单，仅在可信内网使用）。
- `read_only`: 只提供读取接口。
- `allow_mutations`: 非 loopback 监听时启用写入接口的必要开关。
- `auto_open`: 启动后用默认浏览器打开控制台。
- `cache_root`: cache mirror 范围：`all`、`pkg`、`api`、`sdk`、`sdk-index`。
- `no_cache_index`: 禁止缓存目录列表。

端口只能用 `--port` 指定（`0` 表示随机空闲端口），刻意不放进 `[web]`。

## GitHub Proxy

示例：

```toml
[ghproxy]
host_url = ""
fallbacks = []
```

字段说明：

- `host_url`: 主代理地址，例如 `https://ghfast.top/`。
- `fallbacks`: 主代理失败后按顺序尝试的备用代理地址。

> `http_proxy` 和 `ghproxy` 不是同一种能力。`[http_proxy]` 是 HTTP 层代理，`ghproxy` 是 GitHub 下载 URL 重写。`ghproxy` 只由 `download --ghproxy` 使用，不会重写 `api.github.com` 请求。旧版 `global.proxy_url` 只是 `[http_proxy].url` 的 fallback。

```bash
eget dl --ghproxy https://github.com/owner/repo/releases/download/v1.2.3/tool.zip
```

## Package 配置

推荐使用 `[packages.<name>]` 管理命名 package。

示例：

```toml
[packages.markview]
repo = "inhere/markview"
target = "~/.local/bin"
tag = "nightly"
asset_filters = ["windows"]
extract_all = true
strip_components = 1
```

常用字段：

- `repo`: package 来源。支持 GitHub 风格 `owner/repo`、直接 URL、SourceForge、已支持的 forge 前缀和 `template:<id>`。
- `target`: 当前 package 的安装目录。
- `system`: 当前 package 的目标平台，格式为 `GOOS/GOARCH`。
- `tag`: 版本 tag 或 release tag 偏好。也可以是标签模式（`PRE:` / `SUF:` / `REG:`；普通值为锚定前缀），会解析出标签匹配的最新 release，适合标签共享前缀的 monorepo 产品。
- `tag_policy`: `update` 如何使用 `tag`。`latest` 跟随仓库级最新，`tag` 钉住精确标签，`pattern` 重新解析匹配模式的最新标签。
- `source_path`: SourceForge files 路径过滤，例如 `stable`。
- `file`: 文件过滤或输出文件名，具体语义取决于命令上下文。
- `asset_filters`: 用于匹配 release asset 的子串列表。
- `download_source`: 下载源码归档，而不是 release asset。
- `extract_all`: 解压选中归档中的全部文件。
- `strip_components`: 解压全部文件时剥离归档内路径前缀层数。
- `is_gui`: 按 GUI package 处理，使用 `gui_target` 相关语义。
- `install_mode`: 可选 GUI 安装模式。配合 `is_gui = true` 时，最终选中的 `.exe` / `.msi` 默认按 `installer` 处理；如果最终选中的 asset 或归档内文件名包含 `portable`，则自动按免安装模式处理。可在这里设置 `portable` 或 `installer` 覆盖 package 自动判断；一次性安装可使用 `install --gui --install-mode portable|installer ...`。
- `quiet`: 减少当前 package 的输出。
- `select_first`: 存在多个资源候选时自动选择第一项。
- `upgrade_only`: 仅当 package 已安装时才更新。
- `ignore_update`: 在 `list --outdated`、`update --check`、`update --all` 中跳过当前 package。适合没有 tag 信息可比较的静态 URL package。显式 `eget update <name>` 更新该 package 时会提示跳过，不会执行检查。

也兼容旧版直接配置：

```toml
["inhere/markview"]
tag = "nightly"
```

新配置建议优先使用 `[packages.<name>]`，因为它有明确的本地 package 名称。

### Template Package Source

`repo = "template:<id>"` 用于普通 release provider 以外的独立下载站。它通过配置读取最新版本、渲染下载 URL、可选读取 checksum manifest，然后继续复用普通安装、更新和 installed store 流程。

Claude Code 示例：

```toml
[packages.claude]
repo = "template:claude"
latest_url = "https://downloads.claude.ai/claude-code-releases/latest"
latest_format = "text"
url_template = "https://downloads.claude.ai/claude-code-releases/{version}/{os}-{arch}{libc}/claude{ext}"
os_map = { windows = "win32", linux = "linux", darwin = "darwin" }
arch_map = { amd64 = "x64", arm64 = "arm64" }
ext_map = { windows = ".exe", linux = "", darwin = "" }
libc_map = { glibc = "", musl = "-musl" }
checksum_url_template = "https://downloads.claude.ai/claude-code-releases/{version}/manifest.json"
checksum_format = "json"
checksum_json_path = "platforms.{os}-{arch}{libc}.checksum"
install_action = "run-asset"
install_args = ["install", "latest"]
```

YAML latest metadata 示例：

```yaml
version: v1.2.3
released_at: 2026-05-25T10:20:30+08:00
```

```toml
[packages.markview]
repo = "template:markview"
latest_url = "https://example.com/tools/markview/latest.yaml"
url_template = "https://example.com/tools/markview/markview-{version}-{os}-{arch}{ext}"
os_map = { windows = "windows", linux = "linux", darwin = "darwin" }
arch_map = { amd64 = "amd64", arm64 = "arm64" }
extract_file = "markview"
```

字段说明：

- `latest_url`: 最新版本 metadata 地址。
- `latest_format`: `text`、`json` 或 `yaml`。为空时会根据 `latest_url` 的 `.yaml`、`.yml`、`.json`、`.txt` 后缀自动推断；未知后缀按 `text` 处理。YAML 会读取 `version` 和可选的 `released_at`。
- `latest_json_path`: `latest_format = "json"` 时用于提取版本的点分路径。
- `version_regex`: 可选正则；有捕获组时使用第一个捕获组，否则使用完整匹配。
- `url_template`: 下载 URL 模板。
- `os_map` / `arch_map` / `ext_map` / `libc_map`: 将当前平台变量映射到下载站命名。
  - template package 中 `{ext}` 默认在 Windows 为 `.exe`，Linux/macOS 为空字符串；只有下载站使用 `.zip`、`.tar.gz` 等其他后缀时才需要设置 `ext_map`。
- `checksum_url_template`: checksum metadata 地址模板。
- `checksum_format`: `text` 或 `json`。
- `checksum_json_path`: `checksum_format = "json"` 时用于提取 checksum 的点分路径，可使用模板变量。
- `checksum_regex`: 可选 checksum 正则提取。
- `install_action = "run-asset"`: 下载和 checksum 校验成功后，执行下载到本地的 asset 本身。
- `install_args`: 传给安装器的参数数组。`install_action = "run-asset"` 时传给被执行的 asset；GUI installer 模式下 EXE 安装器直接使用这些参数，MSI 会追加在 `msiexec /i ... [/qn /norestart]` 之后（也可用 TOML 内联数组形式通过 `eget config set` 写入）。

`url_template`、`checksum_url_template` 和 JSON path 模板支持变量：

- `{name}`: template id。
- `{version}`: latest 或命令行指定的版本。
- `{os}`: 经过 `os_map` 处理后的 OS。
- `{arch}`: 经过 `arch_map` 处理后的 arch。
- `{ext}`: 经过 `ext_map` 处理后的扩展名；未设置 `ext_map` 时 Windows 默认 `.exe`，Linux/macOS 默认空字符串。
- `{libc}`: Linux 下检测到 libc 后经过 `libc_map` 处理的值；非 Linux 或未检测到时为空。

`run-asset` 不是通用 `post_install`。它只执行当前下载并已通过 checksum 校验的 asset，参数必须是数组，不会经过 shell，也不会执行额外脚本。template 的 `latest_url` 和 `checksum_url_template` 是任意站点 metadata，请求会复用 `[http_proxy]`、`disable_ssl` 等 HTTP 配置，但不会被强制归类为 provider API cache。

### pkg_templates

`[pkg_templates.<name>]` 用于复用一组 package template 字段，适合内部工具发布规则一致、只有工具名不同的场景。

```toml
[pkg_templates.mydev]
latest_url = "http://mydev.lan/tools/{name}/latest.yaml"
latest_format = "yaml"
url_template = "http://mydev.lan/tools/{name}/{name}-{os}-{arch}{ext}"
ext_map = { windows = ".exe", linux = "", darwin = "" }

[packages.markview]
repo = "pkg-template:mydev:markview"
```

也可以直接使用短别名：

```bash
eget add mydev:markview
eget install mydev:markview
eget install --add mydev:markview
```

短别名只在 `mydev` 匹配已配置的 `[pkg_templates.mydev]` 时生效。落盘配置保留轻量引用 `repo = "pkg-template:mydev:markview"`，不会把 URL 展开写入 package。

## SDK 配置

使用 `[sdk.<name>]` 配置 SDK 归档下载。

也可以通过内置模板快速写入 SDK 配置：

```bash
eget sdk config add --all
eget sdk config add --all --mirror mirror
eget sdk config add jdk --mirror zulu
```

示例：

```toml
[sdk.go]
aliases = ["golang"]
target = "gosdk/go{version}"
url_template = "https://mirrors.aliyun.com/golang/go{version}.{os}-{arch}.{ext}"
index_url = "https://mirrors.aliyun.com/golang/"
index_format = "html"
filename_pattern = "go{version}.{os}-{arch}.{ext}"
strip_components = 1
ext_map = { windows = "zip", linux = "tar.gz", darwin = "tar.gz" }
```

字段说明：

- `aliases`: SDK 别名。例如 `[sdk.go]` 配置 `aliases = ["golang"]` 后，可以使用 `eget sdk install golang@1.22.0`。
- `target`: 安装目录模板。相对路径会基于 `global.sdk_target` 解析。
- `url_template`: 归档下载 URL 模板。
- `index_url`: 远端 HTML 或 JSON index 地址。
- `index_format`: index 格式，通常为 `html` 或 `json`。
- `index_parser`: JSON index 解析器，当前支持 `go-json`、`node-json` 和 `zulu-json`。
- `index_path_prefix`: HTML index 链接路径前缀过滤。
- `filename_pattern`: HTML index 归档文件名模板。
- `strip_components`: 解压时剥离归档内路径前缀层数。
- `os_map`: 将 Go OS 名称映射为 SDK 发布包使用的 OS 名称。
- `arch_map`: 将 Go arch 名称映射为 SDK 发布包使用的 arch 名称。
- `ext_map`: 将 Go OS 名称映射为 SDK 归档扩展名。会覆盖 `global.sdk_ext_map`。

`target`、`url_template`、`filename_pattern` 支持变量：

- `{name}`: SDK 名称。
- `{version}`: 选中的版本。
- `{os}`: 经过 `os_map` 处理后的 OS。
- `{arch}`: 经过 `arch_map` 处理后的 arch。
- `{ext}`: 经过 `ext_map` 处理后的归档扩展名。

HTML index 支持两种常见结构：

- 直接归档文件链接，例如 `go1.22.0.linux-amd64.tar.gz`。
- 版本目录链接，例如 `v20.11.1/`。配置了 `url_template` 后，eget 会从目录名提取版本号，并生成当前平台归档 URL。

SDK 使用细节见 [sdk-usage.md](sdk-usage.md)。

## Manager 配置

`[ext.<name>]` 描述如何驱动一个外部包管理器，从而让它的包参与 `list` 与 `update`。内置 7 个适配器（npm、pnpm、uv、pipx、cargo、bun、scoop）；同名配置块会覆盖内置项，`enabled = false` 移除它，新名字则新增一个管理器。

```toml
[ext.npm]
bin           = "npm"
list_args     = ["ls", "-g", "--depth=0", "--json"]
outdated_args = ["outdated", "-g", "--json"]
upgrade_args  = ["update", "-g"]
upgrade_all_args = ["update", "-g"]
parser        = "npm-json"
enabled       = true
timeout       = 60

[ext.scoop]
bin            = "scoop"
list_args      = ["list"]
outdated_args  = ["status"]
upgrade_args   = ["update"]
parser         = "lines-regex"
list_regex     = '^(?P<name>\S+)\s+(?P<version>\S+)'
outdated_regex = '^(?P<name>\S+)\s+(?P<version>\S+)\s+(?P<latest>\S+)'
```

字段说明：

- `bin`: 可执行文件名或绝对路径。工具装了但不在 `PATH` 时用绝对路径。
- `list_args`: 列出已安装包的参数。留空表示不支持列出。
- `outdated_args`: 列出过期包的参数。留空表示该管理器无法检测过期（例如 cargo）：它仍会出现在 `list`，但不参与 `--outdated` 与 `update --all`。
- `upgrade_args`: 升级指定包名的参数。
- `upgrade_all_args`: 整体升级的参数。未指定包名时使用，例如 `tool upgrade --all`、`upgrade-all`。
- `parser`: 取值 `npm-json`、`pnpm-json`、`pipx-json`、`uv-tool-text`、`cargo-text`、`bun-text`、`lines-regex`。
- `list_regex` / `outdated_regex`: 配合 `lines-regex` 解析器使用，支持命名分组 `name`、`version`、`latest`。
- `enabled`: 设为 `false` 移除该管理器。
- `timeout`: 单条命令超时秒数，默认 60。

外部包不会写入安装记录。`eget list` 以 `manager:package` 展示，Source 列为管理器名；`eget ext list` 展示各管理器的可执行文件、可用性与包数量。

## 安装记录文件

Package 安装记录默认写入：

```text
~/.config/eget/installed.toml
```

SDK 安装记录默认写入：

```text
~/.config/eget/sdk.installed.json
```

设置 `EGET_CONFIG_DIR` 后，这两个记录文件会改为 `{EGET_CONFIG_DIR}/installed.toml` 和 `{EGET_CONFIG_DIR}/sdk.installed.json`。

SDK 安装记录单独存储，是因为 SDK 常见多版本并存，而普通 package 通常是单个当前安装产物。

## 完整示例

更完整的配置示例见 [example.eget.toml](example.eget.toml)，包含 package、Go、Node、Python 和 JDK 试验性 SDK 配置。
