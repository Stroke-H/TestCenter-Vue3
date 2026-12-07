# 网页实现参考手册：16个主题选编

2026-12-01，TestCenter 对固定上游文档的中文转述与裁剪；并非官方完整指南、实时兼容数据或可直接执行的代码。来源与许可见 [NOTICE.md](../NOTICE.md)。所有建议均需结合当前页面、Vue/Element Plus 合同和目标浏览器验证；未核实的新特性不取代现有可用功能。

## 1. 组件尺寸驱动布局

来源主题：`css/size-aware-styling`。组件可能位于侧栏、分栏或卡片中，适配条件应考虑可用容器尺寸而不仅是屏幕宽度。考虑在明确的父容器上使用 inline-size containment，并在子元素应用容器查询。默认纵向布局应可用；不支持时保留简单布局或已有媒体查询。不要给自身依赖内容决定高度的容器随意加双轴 containment。

## 2. 平滑尺寸与间距

来源：`css/fluid-scaling`。容器单位可用于字体、内边距等平滑变化，但须设置合理最小/最大值。文字在浏览器200%缩放时仍需可读且不遮挡；不要为了维持卡片高度反向缩小文字。没有容器单位支持时保留 rem/常规媒体查询，不强迫统一更换全站字号。

## 3. 响应式数据表

来源：`ui-atoms/responsive-table`。保持列头、行头与数据的语义关系；必要时提供有名称、键盘可操作的滚动容器和 sticky 表头。窄空间可横向滚动或显式设计紧凑/卡片布局，不能只隐藏列头而丢失每格含义。超长单元格应有可访问的完整内容入口。ElTable 的结构与虚拟化、固定列由组件合同管理，不照抄原文的原生 table 全局样式。

## 4. 模态与非模态浮层

来源：`ui-components/dialog`。先区分阻断页面的确认/表单弹窗、可同时操作页面的面板和菜单/提示层。保留可访问名称、合理初始焦点、关闭入口、Esc 行为、焦点返回与未保存内容保护。破坏性操作初始焦点偏向取消；不要因为改样式移除原有人工确认。现有 ElDialog/ElMessageBox 已提供的机制不要重复造一套。新原生 dialog 的 showModal、closedby、声明式 invoker 命令不是同一支持级别，不能混为普遍可用。

## 5. 弹窗与底层滚动

来源：`ui-behaviors/prevent-page-scroll-under-modal-dialog`。原生 dialog 的 modal/inert 不保证所有滚动行为都被阻止；容器与 backdrop 的滚动链要分别考虑。针对原生 dialog 的 overscroll 建议不能机械用于 Element Plus。特别是非滚动容器的行为无法只用属性语法检测判断；需要目标浏览器实测。不要擅自全局修改 body/html overflow 或关闭已有组件滚动锁，避免页面跳动、滚动位置丢失与 sticky 异常。

## 6. 下拉层防裁切

来源：`ui-atoms/viewport-aware-dropdowns`。检查浮层容器、定位锚点、边缘翻转、滚动与缩放后的定位。原生 popover/anchor positioning 是可选的渐进增强，不是必须移除现有 Popper/Element Plus 的理由。普通展开按钮组不是完整 ARIA menu；不要只加 menu/menuitem 而缺键盘导航合同。兼容或复杂语义未核实时继续使用现有受控组件。

## 7. 中文等 IME 输入与回车

来源：`forms/ime-safe-enter-submit`。自定义 Enter 提交、搜索、重命名时，应避免把输入法候选确认当提交；检查 composition 状态，并对目标 Safari 的事件顺序做实测，必要时采用经验证的 keyCode 229 或事件时间戳兼容方案。textarea 的 Shift+Enter 与原生 form 隐式提交需分别处理，避免重复提交。保留可点击提交按钮和 label，不为了快捷键删除原生可访问路径。

## 8. 输入框随内容增长

来源：`forms/form-fields-automatically-fit-contents`。当用户确实要求自适应时，可评估 field-sizing:content；固定横向尺寸、合理最小/最大高度能防止输入框抖动和无限扩展。注意全局 width/height、flex/grid 拉伸的影响。支持不足时保留固定尺寸/滚动，或复用 ElInput 的现有 autosize；不要无需求替换稳定的输入体验。

## 9. 交互之后再验证

来源：`forms/validate-input-after-interaction`。不要在页面刚打开或用户尚未完成首次输入时立即显示红色错误。按 blur、提交等明确时机使用现有表单校验；原生 user-invalid 只是可选手段。错误提示需说明怎么修正，不仅靠颜色；提示、规则和按钮布局应稳定，不因显示/隐藏错误把用户正在点击的按钮移走。浏览器验证不能替代后端验证或权限控制。

## 10. 视觉错误与辅助技术同步

来源：`accessibility/accessible-error-announcement`。关联 label、提示与当前错误；aria-invalid、aria-describedby 与实际错误展示时机一致。必要时用一个适度的 polite live region 宣告新错误；提交失败后让焦点到首个错误或错误摘要。原始源码中的桥接脚本由构建宏注入，本选编不包含该实现，不声称已得到完整可复制组件；优先复用项目表单组件并进行屏幕阅读器与键盘验证。

## 11. 离屏重内容渲染

来源：`performance/defer-rendering-heavy-content`。长日志、报告或密集页面应先定位实际瓶颈。content-visibility:auto 可减少真正离屏块的布局/绘制，配合合适占位尺寸避免滚动跳动；不要给首屏关键内容随意加它。它不会减少数据请求、JSON解析或 DOM 节点数量，也不等于分页/虚拟列表。检查键盘与辅助技术跨离屏边界的可达性；隐藏内容与“仍可被页面搜索找到”的需求不是一回事。

## 12. 拆分长任务

来源：`performance/break-up-long-tasks`。大循环、文本处理和批量 DOM 更新应按时间预算分片，让浏览器有处理输入和绘制的机会。scheduler.yield 只切分当前任务，不等于有优先级的任务队列。使用前独立验证支持；可用普通异步分片等已验证方案降级，不无条件依赖新 API。不能把分片当作节流、取消、分页或数据量控制的替代。

## 13. 深浅主题

来源：`visual-design/dark-mode`。复用项目现有主题状态和设计 token；原生控件的 color-scheme 应与页面实际支持的主题一致，不能只换背景色。若读取系统主题，需处理后续变化并清理监听。light-dark、图片、accent 和滚动条的支持分别验证；先保留明确色值与现有主题 fallback。没有用户要求时不新增全局开关或重写根样式。

## 14. 文本排版与可读性

来源：`visual-design/improve-text-layout-and-legibility`。短标题可评估 text-wrap:balance，正文可评估 pretty，不能给海量日志或整个页面统一启用高成本排版。浏览器支持、长文本与缩放都要检查；不支持时普通换行仍应可读。不通过引入新库来强求某种换行效果；长 ID、URL、数字与中英文混排需要各自的溢出策略。

## 15. 动效与减少动态效果

来源：`ui-behaviors/motion`。优先轻量 opacity/transform，尊重 prefers-reduced-motion，默认无动画时内容也必须处于可用终态。自动持续运动需可暂停，避免快速闪烁。减少动态效果可能使 animationend/transitionend 不触发，因此不能把完成清理、焦点或弹窗状态仅依赖动画事件。View Transitions、滚动驱动动画与新动画事件属性各自验证，不强制采用。

## 16. 卡片结构与交互

来源：`ui-components/card`。语义、布局和交互分开考虑：导航用链接，动作使用按钮，选择用关联标签的原生选择控件或现有组件。不能把其他按钮/输入控件嵌在一个覆盖全卡片的链接里，也不要用遮罩使内部操作不可点击。保持媒体、标题、内容、动作的合理阅读顺序；选择/hover/focus 不应通过改变边框宽度、字重或 padding 导致卡片跳动。固定高度、三行省略等需求仍按用户明确要求实现，不被自适应建议覆盖。

## 本选编的知识边界

上游源文档中的 BASELINE_STATUS、FEATURE、FEATURE_FALLBACKS、GUIDE_REF 等构建宏及关联指南没有被运行或拼接；本文件是对上述16份完整已读源文件的独立转述，不冒充其构建输出。未包含的片段或关联主题不作为本文件运行依赖，也不据其缺失推导兼容结论。需要该主题完整实现时先保留现有行为，核实官方文档；引入额外外部技能/脚本/必需资料则重新履行 safe-skills 审查。
