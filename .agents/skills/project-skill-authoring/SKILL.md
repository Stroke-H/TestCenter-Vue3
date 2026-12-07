---
name: project-skill-authoring
description: 将已完成 safe-skills 审查且获得本次安装授权的技能维护为 TestCenter 项目本地版本；核对准确字节、许可、适用范围和升级差异。仅用于技能项目化，不替代审查，不处理业务功能开发。
---

# 项目技能维护

1. 读取 `.cursorrules`，显式使用 `safe-skills`。只有原版或拟安装项目化版本具有与当前准确内容匹配、无未解决分歧的 `eligible_for_project_adaptation` 记录，且用户已授权本次目标安装时，才能继续。审查结论不等于安装或运行授权。
2. 以最小任务范围维护项目版本。保留准确 upstream commit、许可与归属，记录保留/移除内容和维护责任；不用全局安装，不自动创建 hooks、MCP、后台服务或新的 shell/凭据执行入口。
3. 先在忽略的 `artifacts/skill-reviews/` 中形成最终文件与逐文件摘要。原版、拟采纳版分开。变动后重新审核受影响文件、依赖和行为，再核对最终清单；安装到 `.agents/skills/` 的字节必须与已审版本逐项相同，不能在安装时重新下载 latest。
4. 校验名称、description、宿主 metadata、相对引用和许可。安全说明不能只由检索 Skill 自己决定；整体 Rule 的门槛始终生效。Codex 显式调用策略使用 `agents/openai.yaml`，不依赖其他宿主专有字段。
5. 将版本、用途、限制与审核记录位置登记在 `docs/PROJECT_SKILLS.md`。运行合成失败路径验证，不执行未审候选；记录无法验证项。安装后核对新增/缺失/符号链接和 SHA-256，交付说明实际安装范围、执行范围与更新责任。
6. 升级必须比较原清单和内容；旧版本缺失、来源漂移、动态依赖、权限或联网范围变化时重新完整审查。不要把技能用于绕过现有授权、schema、Worker、凭据隔离或 release gate；不存在的项目保障不能声称存在。
