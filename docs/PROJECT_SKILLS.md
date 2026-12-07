# TestCenter 项目技能维护登记

## 安装边界

整体门槛以 `.cursorrules` 第十一节与 `AGENTS.md` 为准。外部 Skill 的发现不代表安装授权；用户已明确授权的具体目标不重复确认，但仍须先审查准确内容。所有待审源码、拟安装版本、逐文件 SHA-256 与详细报告只存于忽略的 `artifacts/skill-reviews/`，不得发布到 GitHub、Issue 或远端审计服务。

## 本地维护项（2026-11-30）

以下是本次拟维护清单；只有对应审查记录完成、无未决分歧并核对安装字节后才可启用，实际安装状态以本地安装清单为准。

| 项目技能 | 来源/版本 | 用途与限制 |
|---|---|---|
| `testcenter-find-skills` | 改编自 `vercel-labs/skills` 的 `skills/find-skills`，commit `281623211e5a315d8c60dc08bf5cd911c1d8fd46`，项目版 1；MIT 及 Vercel 归属保留于技能内 LICENSE | 公开通用词只读发现和比较；不执行 Skills CLI，不自动安装、全局写入、升级、遥测或远端审计 |
| `safe-skills` | 用户提供的 2026-11-30 安全审查规范；本地指令型流程 | 安装/移植/升级前强制显式使用；完整检查清单与报告模板；不执行候选、不扩大运行权限 |
| `project-skill-authoring` | 本项目维护流程，项目版 1 | 承接用户规范中的项目化交接；仅处理已审且已有安装授权的准确版本 |

Skill 本体不包含脚本、依赖包、MCP 或 hooks。不新增宿主配置、不修改现有上下文恢复 Hook；其索引会按现有机制从项目目录重新读取。`safe-skills` 的显式调用策略采用 Codex `agents/openai.yaml` 中 `allow_implicit_invocation: false`；其他宿主专有的 `disable-model-invocation` 原意作为 metadata 记录，不作为 Codex 安全保障。

## 固定来源与证据

- 原始来源：`https://github.com/vercel-labs/skills/tree/281623211e5a315d8c60dc08bf5cd911c1d8fd46/skills/find-skills`。
- 原版 Skill SHA-256：`c00eeea0e13e74fe4a9d84ba0a8542205a1b736d65f13134fe1a6647eb14976f`。
- 隔离根目录：`artifacts/skill-reviews/find-skills-281623211e5a315d8c60dc08bf5cd911c1d8fd46/`。
- `source-manifest.json` / `repository-tree.json`：原始范围与逐文件身份；`review-manifest.json`：准确拟安装文件与规则依赖；`installed-manifest.json`：安装后核对记录；`review-report.md`：原版、项目版各自的结论与独立复核记录。
- 原始完整 Skill 目录只有 `SKILL.md`。仓库 CLI、依赖锁、npm 发布物及第三方候选的动态链路未整体审核、不属于本次安装内容，也未获执行授权。

## 运行与维护责任

### Modern Web Guidance（2026-12-01）

新增维护项 `testcenter-modern-web-guidance`，来源 `GoogleChrome/modern-web-guidance-src`，准确 commit `48ba14347211a0e4bbabe69e5762b04da76c1570`，项目版1。用于网页 UI、CSS、表单、性能与无障碍，配套16个常用主题的中文离线知识选编，不是官方 CLI 或全量指南搜索服务。沿用现有 Vue 3 / Element Plus 规范，不改业务功能，不安装依赖或全局插件，不自动运行遥测、legacy-scan 或 latest 更新。

上游软件许可为 Apache-2.0，guides 文档为 CC-BY-4.0；本次仅采纳文档适配，采用 CC-BY-4.0 并保留 `NOTICE.md` 归属和修改说明。原始资料、准确拟安装清单、独立审查及安装后清单位于本地忽略的 `artifacts/skill-reviews/modern-web-guidance-48ba14347211a0e4bbabe69e5762b04da76c1570/`。原版和项目版分别下结论，不将未审 CLI 运行链宣称通过；任一知识正文、必需引用、依赖或联网范围变化需按 safe-skills 复核。

检索仅通过宿主已有且已授权的联网工具，搜索词不含业务或私密内容；技能静态审查不是宿主检索服务内部实现的安全证明。安装没有授予业务 API、文件外发、设备控制、凭据读取或外部发布权限。

维护责任由 TestCenter 项目维护者承担；任何 Agent 在变更、移植或升级本地版本前均须按 safe-skills 复核。不得用外部 update 覆盖本项目版本。比较旧/新逐文件清单、依赖、域名、权限和钩子，缺失旧版本或差异不明则重新完整审查；不自动跟随 main/latest。
