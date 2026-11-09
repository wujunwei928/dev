# AGENTS.md

本仓库的 agent 约定。Claude Code 通过根目录 CLAUDE.md 引用本文件。

## Agent skills

### Issue tracker

Issues 与 specs 发布到 GitHub Issues（wujunwei928/dev），全部通过 gh CLI 操作。见 `docs/agents/issue-tracker.md`。

### Triage labels

五个规范 triage 角色使用默认标签字符串（needs-triage / needs-info / ready-for-agent / ready-for-human / wontfix）。见 `docs/agents/triage-labels.md`。

### Domain docs

single-context 布局：根目录 `GLOSSARY.md` + `docs/adr/`（懒创建）。见 `docs/agents/domain.md`。
