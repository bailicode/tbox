# Saber Agent Guide

Pure-Go (`CGO_ENABLED=0`) cross-platform daily & ops CLI toolkit (`github.com/bailicode/saber`).
Guardrail (`strict`): never call `os.Exit` or `log.Fatal` inside `internal/`; run `pwsh -NoProfile -File scripts/check.ps1` before finishing any task.

## Baili Workflow

本项目使用 `.baili/` 维护统一开发档案（本地 Markdown，零外部依赖）：
- 定位与术语：`.baili/PROJECT.md`
- 结构与命令：`.baili/MAP.md`
- 任务看板：`.baili/TODO.md`
- 决策与护栏：`.baili/DECISIONS.md`

常用命令：`/baili`（导航）、`/baili-scan`（更新结构）、`/baili-clean`（文档规则去噪）、`/baili-add`（插单）、`/baili-do`（单步执行）、`/baili-dodo`（过夜连跑）、`/baili-fix`（修 Bug 固护栏）、`/baili-done`（验收收尾）。
