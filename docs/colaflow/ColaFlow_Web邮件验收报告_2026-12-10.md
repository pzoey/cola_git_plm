# ColaFlow Web 邮件验收报告

2026-12-10 · GitHub `main` · [27a98b6](https://github.com/pzoey/cola_git_plm/commit/27a98b658e22750ebbb3088c06b67b192d0f7263)

## 结论

**本轮产品界面验收不通过，T32 暂不签收。** 截图能证明三栏布局、HTML 正文、已匹配联系人和已关联线索已经显示。产品层面的页面组织、信息编排、视觉一致性和连续操作仍有明显缺口，需要作为一项界面设计工作处理。源码符合唯一联系人匹配、同客户线索多条关联及工作事项从线索发起的主规则。「同一会话」存在已复现的数据库错误，收件、归入线索、草稿回复及发件的完整闭环仍待本机验证。

验收以专项规划 §15–22 的最终规则和 T32 正式清单为基准。使用用户提供的五张本机截图、GitHub 固定提交的文档与源码，以及隔离 SQLite 的会话查询复现。截图对应的二进制版本未确认。本轮未构建或启动完整 ColaFlow，未连接实际邮箱、用户数据库或线上 AI 服务，未修改仓库。[专项规划](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/docs/colaflow/%E9%82%AE%E4%BB%B6%E5%B7%A5%E5%85%B7%E4%B8%8E%E7%BA%BF%E7%B4%A2%E4%BF%A1%E6%81%AF%E6%B2%89%E6%B7%80%E4%B8%93%E9%A1%B9%E8%A7%84%E5%88%92.md#L144) · [T32 开发任务清单](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/docs/colaflow/01_%E6%BC%94%E7%A4%BA%E9%97%AD%E7%8E%AF%E8%B7%9F%E8%BF%9B%E4%BA%8B%E9%A1%B9%E6%B8%85%E5%8D%95.md#L803-L813) · [产品需求规格书](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/docs/colaflow/ColaFlow_%E4%BA%A7%E5%93%81%E9%9C%80%E6%B1%82%E8%A7%84%E6%A0%BC%E4%B9%A6_PRD.md#L1459-L1466) · [系统详细设计说明书](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/docs/colaflow/%E7%B3%BB%E7%BB%9F%E8%AF%A6%E7%BB%86%E8%AE%BE%E8%AE%A1%E8%AF%B4%E6%98%8E%E4%B9%A6.md#L2634-L2642)

## 产品界面验收

### P1　邮件工作台需整体重做界面组织与交互

| 维度 | 截图中的问题 | 复验时应看到的行为 |
| --- | --- | --- |
| 页面组织 | 收件箱、已发送、星标、归档和废纸篓在三栏里，草稿却打开个人设置式页面。撰写和邮箱配置也使用另一组导航，「个人设置」「收件箱」「撰写邮件」在不同层级反复出现。 | 文件夹共享同一个邮件工作台。写信或设置打开时，入口和返回路径清晰。退出后恢复进入前的邮箱、文件夹、筛选和选中邮件。 |
| 信息编排 | 阅读区先展示主题、四行邮件元数据和几排按钮，正文被推到下方。客户匹配与线索操作要越过正文、附件和会话才能看到。邮件列表给每封信同样多的预览空间，阅读状态和附件等用于扫读的信号不够突出。 | 初次打开邮件即可识别主题、发件人、附件及匹配状态。正文占主要阅读空间。回复、整理、AI 和线索操作按任务分组，业务入口在长邮件中也能找到。 |
| 视觉样式 | 同样大小的按钮同时承载回复、归档、废纸篓和 AI 分析，主次难辨。桌面端三栏占满宽屏，撰写又变成拉得很宽的通用表单，切换时版心、层级和间距变化明显。 | 工作台、编辑页与设置页沿用统一的字号、控件、间距和强调规则。选中、未读、当前文件夹、主操作和风险操作可以快速区分。 |
| 操作连续性 | 从查看询盘到往下找关联入口，再打开回复，最后取消回收件箱，用户需要重新找原邮件。草稿空态只显示一句提示，丢失了可继续操作的邮件工作区。 | 用同一封询盘完成「阅读 → 关联或归入线索 → 回复 → 存草稿 → 回到原信」。回复和草稿之间切换可恢复内容，返回可恢复原上下文，空态、失败和处理中有清晰反馈。 |

原型建议先覆盖「收件与阅读」「询盘关联线索」「回复与草稿」三条日常路径，邮箱设置补充作低频流程。用同一封长询盘和一封带附件的邮件走完流程后，再确定布局与控件。截图与代码分别支持上述页面结构和入口位置的判断，动态操作仍需在原型和开发版本中走查。

[工作台交互要求](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/docs/colaflow/%E9%82%AE%E4%BB%B6%E5%B7%A5%E5%85%B7%E4%B8%8E%E7%BA%BF%E7%B4%A2%E4%BF%A1%E6%81%AF%E6%B2%89%E6%B7%80%E4%B8%93%E9%A1%B9%E8%A7%84%E5%88%92.md#L64-L82) · [工作台导航](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/templates/user/settings/mail_workspace.tmpl#L1-L32) · [草稿页面](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/templates/user/settings/mail_drafts.tmpl#L1-L22) · [撰写与取消](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/templates/user/settings/mail_compose.tmpl#L26-L35)

[阅读区区块顺序](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/templates/user/settings/mail_detail.tmpl#L66-L91) · [关联操作模板](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/templates/user/settings/mail_relations.tmpl#L1-L49) · [正文滚动样式](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/templates/user/settings/mail_styles.tmpl#L33-L49)

## 功能验收发现

### P1　同一会话查询失败，已复现

模型和 v476 迁移使用 `ReferenceIDs`，项目锁定的 XORM v1.4.3 将它映射为 `reference_i_ds`。会话查询直接使用 `reference_ids`。实际执行该版本的映射器，再在临时 SQLite 中执行仓库查询条件，得到 `no such column: reference_ids`。用映射后的列名查询可以找到关联邮件。阅读区仅在会话服务返回错误时显示截图中的「会话暂不可用」。没有关联往来的邮件会正常省略会话区块。[v476 迁移](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/modelmigration/v30/v476.go#L14-L25) · [数据库映射配置](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/models/db/engine_init.go#L48-L58) · [会话查询](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/services/mail/thread.go#L63-L90) · [阅读区错误分支](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/routers/web/user/setting/mail_workspace.go#L135-L144)

修复时统一模型、查询和已有 v476 数据库的实际列名，保留已经收取的 References。复验至少覆盖一封原信及其回复、同主题独立邮件，以及新装和已迁移数据库。[现有会话回归用例](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/services/mail/folders_test.go#L43-L72)

### P2　业务对象与文档还有交付缺口

邮件菜单和操作权限已登记，邮件按登录用户归属查询。专项 §14 同时要求邮件纳入业务对象管理表，本次查看的业务对象注册清单没有邮件对象。跨组织查看依赖 T33，留待该专项验证。另有旧说明仍指导管理员开通自动转工作事项，PRD §18.1 仍描述已退出的邮件业务处理状态，专项首页的「待评审，不安排代码开发」与正式清单的进度也冲突。应将旧说明明确标成历史，现行入口和验收统一引用 T32。[业务对象要求](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/docs/colaflow/%E9%82%AE%E4%BB%B6%E5%B7%A5%E5%85%B7%E4%B8%8E%E7%BA%BF%E7%B4%A2%E4%BF%A1%E6%81%AF%E6%B2%89%E6%B7%80%E4%B8%93%E9%A1%B9%E8%A7%84%E5%88%92.md#L133-L146) · [业务对象注册清单](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/services/odm/business_object_registry.go#L265-L332) · [邮件按钮权限](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/services/odm/menu_buttons.go#L60-L71) · [旧自动化说明](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/docs/colaflow/mail-work-item-automation.md#L1-L19) · [PRD 旧状态与现行规则](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/docs/colaflow/ColaFlow_%E4%BA%A7%E5%93%81%E9%9C%80%E6%B1%82%E8%A7%84%E6%A0%BC%E4%B9%A6_PRD.md#L1437-L1472)

## 逐项结果

| 任务 | 本轮判定 | 依据与剩余验证 |
| --- | --- | --- |
| T32.1 旧业务转换停用 | 静态符合核心规则 | 旧手工转单、转跟进和相应配置路由返回 410，历史日志保留。个人定时任务继续执行收件。历史数据、普通账号授权和实际收件待本机验证。[路由](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/routers/web/web.go#L1062-L1093) · [停用处理](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/routers/web/user/setting/mail_automation.go#L84-L87) · [收件调度](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/services/cron/tasks_personal_mail.go#L12-L15) |
| T32.2 三栏工作台 | 产品界面不通过 | 三栏与 HTML 正文已显示。页面组织、信息编排、视觉样式和操作连续性需补齐，见产品界面验收。`27a98b6` 修正了 AJAX 读取响应的调用链。快速切信、返回、刷新、深链接和窄屏待复测，草稿与撰写上下文见上文。 [前端修复](https://github.com/pzoey/cola_git_plm/commit/27a98b658e22750ebbb3088c06b67b192d0f7263) |
| T32.3 联系人与线索 | 截图和静态核对符合核心规则 | 截图有「已匹配」和关联线索。服务只接受邮箱唯一命中的联系人、状态只确认一次，服务端也会按客户和数据权限重新校验线索。首次确认、同客户多线索、解除关联及跨客户拒绝待复测。[联系人和线索服务](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/services/odm/mail_lead.go#L188-L309) |
| T32.4 归入线索 | 静态已有，运行待验 | 只处理用户选定的文字和附件，事务内写入来源，按请求令牌控制重复。截图的示例邮件没有附件，无法证明附件复制、独立下载权限和解除关系后的留存。[归入线索服务](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/services/odm/lead_mail_capture.go#L178-L250) |
| T32.5 人工 AI | 待复验 | 截图可见翻译和摘要入口，源码含五类人工预览。此前需求提取返回过 502，`e562ea0` 已改用原文片段编号并细化错误诊断，当前证据没有同一封邮件重新提取成功的结果。 [需求提取修复](https://github.com/pzoey/cola_git_plm/commit/e562ea0e2941a8d520b1e4634a62b42ac1643d87) · [AI 路由](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/routers/web/web.go#L1075-L1086) |
| T32.6 撰写与草稿 | 交互不通过，运行待验 | 截图可见撰写表单和空草稿页。返回上下文和草稿工作台组织需补齐。草稿恢复、全部回复、附件、SMTP 投递与发送防重待验证。Markdown 富文本默认关闭，按专项的 MIME 验收条件开放。[撰写和草稿要求](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/docs/colaflow/%E9%82%AE%E4%BB%B6%E5%B7%A5%E5%85%B7%E4%B8%8E%E7%BA%BF%E7%B4%A2%E4%BF%A1%E6%81%AF%E6%B2%89%E6%B7%80%E4%B8%93%E9%A1%B9%E8%A7%84%E5%88%92.md#L229-L234) |
| T32.7 本地文件夹与会话 | 会话不通过 | 星标、归档和废纸篓入口可见，恢复原归档状态以及对远端邮箱无影响待验证。会话查询缺陷已复现。[整理用例](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/services/mail/folders_test.go#L14-L41) |
| T32.8 完整验收 | 未通过 | 仓库已有验收脚本和用例说明。本轮独立复现了一个缺陷，完整构建、两类数据库迁移、实际收发和角色权限负例未执行。[本机闭环验收](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/docs/colaflow/%E9%82%AE%E4%BB%B6%E5%B7%A5%E5%85%B7%E4%B8%8E%E7%BA%BF%E7%B4%A2%E4%BF%A1%E6%81%AF%E6%B2%89%E6%B7%80%E4%B8%93%E9%A1%B9%E8%A7%84%E5%88%92.md#L243-L269) |

## 下次验收的最短路径

先走查邮件工作台原型的三条日常路径，再将以下功能验证用于开发版本。

1. 更新到修复会话后的版本并重建前端。在同一邮箱用两封标准邮件头关联的邮件验证「同一会话」，再用同主题独立邮件作反例。快速切换邮件并检查浏览器返回、刷新和整页链接。
2. 用原询盘重跑「提取需求」并核对原文依据，再用一封带小附件的测试邮件完成「确认客户联系人 → 关联同客户线索 A、B → A 只归入一段文字，B 只归入一个附件」。确认另一客户的同名线索不可关联，重复提交不新增记录，解除关联后已归入内容仍在。
3. 从线索登记一个打样工作事项，再回邮件「全部回复 → 保存草稿 → 重开并发送」。检查收件人与抄送去重、附件恢复、已发送只出现一条、往来归入同一会话。用无授权账号补查菜单、按钮、他人邮件和附件的访问边界。
4. 在空白 SQLite 和包含旧数据的 MySQL 开发库分别检查迁移及历史邮件可读。其余文件夹、窄屏和富文本验收按专项 §22 执行。[验收环境及回归用例](https://github.com/pzoey/cola_git_plm/blob/27a98b658e22750ebbb3088c06b67b192d0f7263/docs/colaflow/%E9%82%AE%E4%BB%B6%E5%B7%A5%E5%85%B7%E4%B8%8E%E7%BA%BF%E7%B4%A2%E4%BF%A1%E6%81%AF%E6%B2%89%E6%B7%80%E4%B8%93%E9%A1%B9%E8%A7%84%E5%88%92.md#L243-L269)
