# 开发任务看板（纵向切片）

> 状态图例：`[ ]` 待做 · `[~]` 进行中 · `[x]` 已完成（已附 Proof）· `[!]` 阻塞需人工
> 类型图例：`自动`（可连续推进）· `需确认`（必须停下来让人类拍板）

| ID | 状态 | 任务（端到端切片） | 类型 | 来源 | 依赖 | 验收 Proof 标准 |
| :--- | :---: | :--- | :---: | :---: | :---: | :--- |
| T1 | `[x]` | 搭建 `strict` 一键 `scripts/check` 门禁、`internal/cli` 核心契约与最小可跑骨架（`version` / `completion`） | 自动 | 立项 | 无 | `scripts/check.ps1` 退出码 0（护栏扫描 + `gofmt` + `go vet` + `internal/cli` 单测全绿 + 6 平台 `CGO_ENABLED=0` 编译通过） |
| T2 | `[ ]` | 实现 `net` 组 5 子命令：`port`, `ip`, `probe`, `proxy`, `fs` 及单测 | 自动 | 立项 | T1 | `go test ./internal/netops/...` 全绿且 `scripts/check` 退出码 0 |
| T3 | `[ ]` | 实现 `sys` 组 5 子命令：`sys`, `ps`, `du`, `tail`, `watch` 及单测 | 自动 | 立项 | T1 | `go test ./internal/sysops/...` 全绿且 `scripts/check` 退出码 0 |
| T4 | `[ ]` | 实现 `file` 组 3 子命令：`cp`, `hash`, `pass` 及单测 | 自动 | 立项 | T1 | `go test ./internal/fileops/...` 全绿且 `scripts/check` 退出码 0 |
| T5 | `[ ]` | 实现 `dev` 组 3 子命令：`ts`, `codec`, `json` 及单测 | 自动 | 立项 | T1 | `go test ./internal/devops/...` 全绿且 `scripts/check` 退出码 0 |
| T6 | `[ ]` | 全量集成验收、CLI 帮助文档走查与跨平台产物收尾 | 自动 | 立项 | T2,T3,T4,T5 | 16 子命令 + `version`/`completion` 全量集成测试与 `scripts/check` 退出码 0 |

## 变更说明
- 后续中途新增任务统一追加到表格末尾（`来源` 填 `插单`），保留原有编号不重排。
