# 开发任务看板（纵向切片）

> 状态图例：`[ ]` 待做 · `[~]` 进行中 · `[x]` 已完成（已附 Proof）· `[!]` 阻塞需人工
> 类型图例：`自动`（可连续推进）· `需确认`（必须停下来让人类拍板）

| ID | 状态 | 任务（端到端切片） | 类型 | 来源 | 依赖 | 验收 Proof 标准 |
| :--- | :---: | :--- | :---: | :---: | :---: | :--- |
| T1 | `[x]` | 搭建 `strict` 一键 `scripts/check` 门禁、`internal/cli` 核心契约与最小可跑骨架（`version` / `completion`） | 自动 | 立项 | 无 | 已通过：`scripts/check.ps1` 退出码 0（护栏扫描 + `gofmt` + `go vet` + `internal/cli` 单测全绿 + 6 平台 `CGO_ENABLED=0` 编译通过），初始提交 `f301aee` |
| T2 | `[x]` | 实现 `net` 组 5 子命令：`port`, `ip`, `probe`, `proxy`, `fs` 及单测 | 自动 | 立项 | T1 | 已通过：`go test -count=1 ./internal/netops/...`（21 个测试套件全绿，含跨平台解析、回环转发、TLS/DNS 探针、路径穿越与上传头回归）、独立验证者实机冒烟与 6 平台交叉编译通过 |
| T3 | `[x]` | 实现 `sys` 组 5 子命令：`sys`, `ps`, `du`, `tail`, `watch` 及单测 | 自动 | 立项 | T1 | 已通过：`go test -count=1 ./internal/sysops/...`（21 个测试套件全绿，含 NTFS Junction 防环路、日志截断/轮转追踪、`watch` 子标志透传与超时子进程树回收）、独立验证者实机冒烟与 6 平台交叉编译通过 |
| T4 | `[x]` | 实现 `file` 组 3 子命令：`cp`, `hash`, `pass` 及单测 | 自动 | 立项 | T1 | 已通过：`go test -count=1 ./internal/fileops/...` 全绿（含 `cp` 冲突重命名与嵌套排除、`hash` 兼容 `sha256sum -c`/UTF-16、`pass` 拒绝采样与单调 UUIDv7）、独立验证者实机冒烟与 6 平台交叉编译通过 |
| T5 | `[x]` | 实现 `dev` 组 3 子命令：`ts`, `codec`, `json` 及单测 | 自动 | 立项 | T1 | 已通过：`go test -count=1 ./internal/devops/...` 全绿（含离线 `time/tzdata`、`codec jwt` 大整数保精度与 `alg=none` stderr 告警、`json` 与 YAML 无损互转）、独立验证者实机冒烟与 6 平台交叉编译通过 |
| T6 | `[x]` | 全量集成验收、CLI 帮助文档走查、中文 `README.md` 与跨平台产物收尾 | 自动 | 立项 | T2,T3,T4,T5 | 已通过：16 子命令 + `version`/`completion` `--help` 逐一核对、`README.md` 与 `.baili/*` 更新完毕、`pwsh -NoProfile -File scripts/check.ps1` 退出码 0（全包单测 + 6 平台 `CGO_ENABLED=0` 构建全绿）、`scripts/build.bat all` 实测 6 目标产物均在 8.44–9.50 MB（无 C 工具链跳过 `-race`） |

## 变更说明
- 后续中途新增任务统一追加到表格末尾（`来源` 填 `插单`），保留原有编号不重排。
