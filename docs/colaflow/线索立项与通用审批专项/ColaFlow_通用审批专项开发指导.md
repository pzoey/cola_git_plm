# ColaFlow 通用审批专项开发指导

日期：2026-12-11｜状态：设计指导，待业务规则确认｜基线：`pzoey/cola_git_plm` main `0ad50c79dc7dc9d175834cb98eb6e5910a367039`

> 首次线索创建已单列 [T34](T34_线索创建与评审.md)，采用立项式的「线索评审」。下文 §6 和 APR-05 保留原通用审批接入设想，T34 的交付以开发任务清单为准。

原型：`ColaFlow_通用审批交互原型.html`（顶部流程、中间只读单据、底部操作，线索立项/追加事项/客户三种示例）；`ColaFlow_线索创建与追加原型_v2.html`（首次立项、追加批次与独立审批）。原型均为模拟，不是现有业务实现。本指导新增转办、前置加签及送审快照要求；不直接修改原型、生产代码或 GitHub 文档。

## 1. 目标和范围

审批保持业务无关：负责流程、人员、决策、权限、记录和结果通知；业务模块提供送审数据、只读展示及审批结果生效逻辑。页面统一为「头—单据—尾」，中间展示完整送审内容。审批人无业务编辑权限，需要修改时退回申请人。保留原流程版本、全员会签、撤回/重提、执行失败重试和组织人员解析。不引入新工作流引擎、不重做审批配置、不在本次迁移独立发版审批、不增加后置加签/或签/会签比例。

## 2. 已有源码核查及改造定位

所有链接指向本次核查基线，实施时应先对照最新 main，勿直接覆盖后来提交。

| 文件 | 已有实现 / 缺口 |
|---|---|
| [models/odm/approval.go](https://github.com/pzoey/cola_git_plm/blob/0ad50c79dc7dc9d175834cb98eb6e5910a367039/models/odm/approval.go) | 四张表；实例有 ApproverSnapshot、DefinitionID/Version、ParentInstanceID、执行状态，无业务快照；任务状态 pending/approved/returned/cancelled，任务唯一键 instance_id+step_index+assignee_id；记录唯一键 instance_id+task_id+action+operator_id。 |
| [services/odm/approval.go](https://github.com/pzoey/cola_git_plm/blob/0ad50c79dc7dc9d175834cb98eb6e5910a367039/services/odm/approval.go) | CreateBusinessWithApproval、SubmitExistingBusinessForApproval、createApprovalInstance、createApprovalStepTasks、DecideApprovalTask、advanceApprovalInstance、adminDecideApproval、WithdrawApproval、GetApprovalInstanceForUser。当前 advance 仅计数 pending，决定动作使用 bool；先读任务再锁实例，决定更新只校验 pending，存在转办后旧审批人并发提交风险。创建路径 AfterCreate 晚于 createApprovalInstance，快照可能漏掉子表。 |
| [services/odm/approval_transfer.go](https://github.com/pzoey/cola_git_plm/blob/0ad50c79dc7dc9d175834cb98eb6e5910a367039/services/odm/approval_transfer.go) | 已有离职交接管理员转办，修改当前任务 assignee，记录 transfer，限制角色节点接收人及重复人员。不可直接放开管理员入口供普通人使用；抽取共用事务原语，保留离职交接的权限边界。 |
| [services/odm/approval_business.go](https://github.com/pzoey/cola_git_plm/blob/0ad50c79dc7dc9d175834cb98eb6e5910a367039/services/odm/approval_business.go) | ApprovalBusinessAdapter 已有 Code/OwnerColumn/Finalize；markBusinessRecordApproved 通用置 is_approved 后特判 project/requirement；afterApprovalDecision 还包含 lead/project Git 权限同步。复用 adapter，逐步把现有业务特判放回业务适配器，不改变原业务生效语义。 |
| [services/odm/approval_scope.go](https://github.com/pzoey/cola_git_plm/blob/0ad50c79dc7dc9d175834cb98eb6e5910a367039/services/odm/approval_scope.go) | EnsureBusinessWritable 对已生效记录提前放行；适用于创建审批，不能直接用于已生效线索追加事项的冻结。EnsureBusinessReadable 同时校验业务权限及有效标记。审批查看应走审批实例授权，不扩大业务库权限。 |
| [routers/web/odm/approval.go](https://github.com/pzoey/cola_git_plm/blob/0ad50c79dc7dc9d175834cb98eb6e5910a367039/routers/web/odm/approval.go) | loadApprovalInstanceDetail 拼装流程和记录，机会点团队、requirement heritage 仍读取实时业务；MyApprovalDecide 当前 action != return 一律视为通过，必须改为严格白名单；MyApprovalDetail 仅取首个本人待办，新增加签后要准确绑定 task_id。 |
| [templates/odm/approval_detail.tmpl](https://github.com/pzoey/cola_git_plm/blob/0ad50c79dc7dc9d175834cb98eb6e5910a367039/templates/odm/approval_detail.tmpl) | 审批处理位于侧边栏，以流程/记录为主体；改为顶部流程、中央单据、底部操作。普通及管理端共用容器，不混淆权限。 |
| [services/odm/approval_notify.go](https://github.com/pzoey/cola_git_plm/blob/0ad50c79dc7dc9d175834cb98eb6e5910a367039/services/odm/approval_notify.go) | 复用事务提交后钉钉/待办通知；加签、恢复、转办只提醒实际新办理人；失败不回滚业务。 |

既有核查文档：[T13_统一审批核查.md](https://github.com/pzoey/cola_git_plm/blob/0ad50c79dc7dc9d175834cb98eb6e5910a367039/docs/colaflow/T13_统一审批核查.md)。本次对上述核心路径进行静态阅读，未遍历全部业务写入口、迁移及前端共享组件，实施时需补齐影响面。

## 3. 送审快照：一轮审批一份 JSON

### 3.1 保存什么

是 JSON 化存储，但不是把整个业务数据库或整张 ORM 表直接序列化。应保存**本次申请的完整业务单据数据（业务主表字段、与本次审批相关的子表明细、扩展字段、附件引用、用于显示的关联名称/单位/枚举标签）**。不复制无关历史、权限数据、口令或全部二进制附件。对于变更单据，包含必要的原值和拟变更值；追加事项仅包括本次追加范围及足够的线索背景。

建议直接在 `odm_approval_instance` 扩展 `business_snapshot_json`（大文本，按现有 DB 方言及迁移机制选 TEXT/LONGTEXT 等足够容量的类型）、`business_snapshot_version`（默认 0 表示旧记录无快照）。JSON envelope 内有 `document_type`、`schema_version`、`captured_at`。不必为每个审批节点复制，不必新建快照表；审批实例和快照天然一对一。附件通过不可变文件 ID/版本、名称、大小、内容哈希引用；不得把临时 URL 当历史证据。附件删除、下载、预览必须通过实例授权且保留实际版本，尚无版本化存储能力时需先固化受控副本。

示例（字段名为方案，不是现有表结构）：

```json
{
  "document_type": "lead_initial",
  "schema_version": 1,
  "captured_at": "2026-12-11T08:00:00+08:00",
  "subject": {"business_type": "lead", "business_id": 2101},
  "document": {
    "title": "春季水光唇釉开发",
    "project": {"id": 83, "name": "春季彩妆系列"},
    "customer": {"id": 18, "name": "示例客户"},
    "owner": {"id": 11, "name": "张敏"},
    "requirements": [{"id": 3001, "title": "配方研发", "category": "配方研发", "owner": {"id": 12, "name": "李晨"}, "due_date": "2026-12-23", "deliverable": "配方及色样", "acceptance": "提供六色色样供客户确认", "depends_on": [], "ext_json": {}}],
    "attachments": [{"file_id": "sample-001", "version_id": "v1", "name": "客户需求.pdf"}]
  }
}
```

### 3.2 何时生成、如何保证一致性

- 首次提交：同一个 DB 事务内，写主单据及子表 → 冻结送审范围/检查版本 → 业务 adapter 构建 JSON → 创建实例、审批人快照、首节点任务和 submit 记录 → 提交事务 → 通知。失败整单回滚；绝不从浏览器直接接收权威快照。
- 现有 CreateBusinessWithApproval 内 `AfterCreate` 晚于 `createApprovalInstance`；不能简单在 createApprovalInstance 开头取快照。应在业务子表全部保存后、提交事务前一次固化，或引入明确的 PrepareSubmission 阶段，逐一核对现有 AfterCreate 依赖，不能盲目调换顺序。重提路径同样事务内构建，锁业务聚合/批次并再次检查 pending，防止并发双提交。
- 审批中：送审字段及子项冻结；转办、加签、管理员操作都不得改快照。批准时由业务适配器校验冻结范围/版本并生效，不能将 JSON 直接反序列化覆盖业务库；审批结论与后续执行状态继续分离。
- 退回/撤回：本轮结束，解冻本轮草稿；原快照不变。修改后重提生成新的实例和快照，保留 ParentInstanceID。
- 无配置流程的对象沿用当前直接生效行为，不凭空生成审批实例。对于明确要求审批的入口继续沿用 RequireFlow 防绕过。
- 历史无快照记录：迁移不伪造旧快照；显示「历史审批无送审快照」。如有查看当前业务链接，明确标记非送审原文并执行原业务访问控制。旧的进行中实例按兼容逻辑继续处理；不把当前数据冒充提交时数据。

### 3.3 接口边界

扩展既有 ApprovalBusinessAdapter（名称建议）：`BuildSnapshot(ctx, submission)` 返回有版本的业务 DTO；`ValidateSubmission(ctx, submission)` / `ApplyApproved(ctx, instance)` / `ReleaseSubmission(ctx, instance)` 分别用于范围校验、生效和退回/撤回解冻。现有 `Finalize` 继续做事务后幂等副作用，审批引擎不解析业务字段。Web 层单独维护 `document_type + schema_version -> readonly renderer` 白名单，按 DTO 复用业务详情组件，禁止数据库动态模板路径或任意 HTML。通用容器只接收渲染结果和审批上下文。旧 adapter 的 owner 解析与无快照兼容路径保留；逐个对象迁移，不允许新送审静默漏快照。

## 4. 四种动作与任务状态机

| 动作 | 语义 | 首版备注规则（建议） |
|---|---|---|
| approve 同意 | 主审批任务完成；本节点全员通过才进入下一节点 | 选填 |
| return 不同意/退回 | 主审批人结束本轮，原申请人修改后重提 | 必填 |
| transfer 转办 | A 当前任务移交 B；A 不再审批 | 必填 |
| add_sign 前置加签 | A 暂停，B 先审，B 完成后 A 恢复审批 | 必填 |

原有 500 字服务端意见长度限制建议统一到 UI。转办/加签调用复用统一选人弹窗，单选可搜索，显示部门/角色，不能选自己、无效账号或本节点重复办理人；转办沿用角色节点资格约束，加签为补充审阅，建议不强制同角色但需具备企业内授权及审批单据访问资格。首版不支持嵌套加签、后置加签、批量加签。加签人只提供同意/不同意意见，两种都返回 A；A 对正式同意/退回负责。此语义为建议，需用户确认；如要求加签人有独立退回权，则仅调整加签不同意分支，不让原节点自动通过。

### 4.1 转办

复用现有任务行，保留逻辑节点及 task_id，原任务仍 pending，更新 assignee_id/name，递增 `assignment_version`，追加结构化记录（from_user_id、to_user_id、操作者、原因、时间、请求幂等键）。原审批人退出待办，无权再办理；可在「已处理/参与过」查看其有权保留的历史送审单据。禁止接收人已在当前节点拥有任务，遵守现有唯一约束；检查当前转办链防止 A→B→A 循环（首版建议）。原流程快照不改。交接管理员权限继续走独立入口，复用同一事务原语和记录结构。

### 4.2 前置加签

在 `odm_approval_task` 增加 `task_kind`（normal/add_sign）、`parent_task_id`（加签关联的主任务）、`assignment_version`（默认 0）；新增任务状态 `waiting_add_sign`。正常 A pending -> waiting_add_sign；创建 B 加签任务 pending，step_index 与 A 相同，parent_task_id 指向 A。会签中其他审批人可照常处理各自任务。B 提交意见后，记录 B approved/returned（这里仅为加签意见，不代表整单结果），A 恢复 pending；不调用正常节点推进函数，不自动通过 A。B 只能同意/不同意意见，不允许再转办或加签（首版）；原 A 暂停时无可执行动作，管理员可按现有授权处理但需原子关闭加签链。A 再次加签前须无未完成子任务；首版可限制同一实例、同一节点同一人员不得重复加签，兼容现有任务唯一键。

必须更新 `CountPendingApprovalTasks` / `advanceApprovalInstance`：节点可推进的条件为所有 normal 任务 approved，且没有 pending/waiting_add_sign 的阻塞任务；不能仅统计 pending，否则暂停中的 A 可能被跳过。加签完成不触发 finalizer。实例仍 pending，CurrentStep 和 ApproverSnapshot 不变。管理员通过/退回、申请人撤回、普通审批人退回要原子关闭所有未完成任务（包括 waiting_add_sign）；其他待办不残留。原审批人恢复后定向通知。

### 4.3 动作接口、并发和记录

- `MyApprovalDecide` / 管理端路由动作必须严格 switch，未知 action 返回错误，严禁 `action != "return"` 默认通过；可共用通用 `ExecuteApprovalAction` 服务，保留旧接口兼容。动作输入包含 task_id、action、comment、target_user_id（转办/加签）、expected_assignment_version、request_id。服务端校验 CSRF、身份和权限，不以页面隐藏按钮代替权限。
- 在事务中先锁实例，再重读/锁任务；校验实例 pending、CurrentStep、任务 pending、当前 assignee 与 actor、assignment_version。使用带 assignee/status/version 条件的 CAS 更新，防止旧页面同意、重复加签及转办与通过竞争。旧交接接口也采用相同锁顺序和 CAS。动作、记录、任务状态、实例推进同事务；提交后通知。
- 当前记录唯一键 `(instance_id, task_id, action, operator_id)` 会限制同人多次合法转办及多次加签；本次迁移增加唯一 `action_request_key`（可空或历史行生成 legacy:<id>），去掉旧约束前确认现有自动记录幂等语义，使用显式系统事件键（如实例/步骤/动作）和请求键替代，保留历史记录。相同请求键重试不重复办理；键相同但参数不同应拒绝。审批记录只追加，不覆盖。
- `GetApprovalInstanceForUser` 当前只看发起人及现存任务 assignee；转办后需从结构化历史参与人恢复受控只读访问，管理员单独权限入口不变。历史参与权不等于业务对象读写权，更不等于当前决定权。
- 同步 `ListApprovalTasksForUser*`、`CountApprovalTasksForUser`、菜单 badge、通知收件人、待办/已办理列表、管理后台状态、审批流程头部。查询联结实例 pending/current_step，排除暂停/终态任务；加签 B 出现在待办，A 只显示等待加签，不计待办。现有普通退回后其他 pending 行可能残留，应修复并兼容过滤旧数据。

## 5. 页面开发要求

以通用审批 HTML 原型的三段布局为标准，不复制一套独立业务系统 UI。抽取现有标准组件并保持 ColaFlow 页面密度、排版、字体、色彩和交互一致。

- 顶部（通用）：返回入口、标题、审批号、申请人/时间、状态、流程版本；横向节点显示当前/完成/未开始；可展开人员、意见与历史记录；转办显示 A→B；加签显示 A 等待、B 审阅、A 恢复。移动端适当换行或折叠。历史流程以提交时快照为准，动态任务和记录叠加显示。
- 中部（业务）：主要空间，按业务原有详情的分组、字段、Grid、子单据、附件来展示。无保存、编辑、删除、执行或正式发布按钮；所有数据来自当轮 snapshot。线索立项展示需求、计划事项、负责人、日期、依赖、交付成果、验收标准、方案/产品关系及附件；追加单据只展示本次增量/原值新值；客户展示本轮基本信息等必要字段。没有 renderer 的旧记录明确降级为历史无快照状态或安全的结构化只读展示，不渲染原始 JSON 大块文本作为正式界面。
- 底部（通用）：意见文本框及「不同意（退回）」「转办」「加签」「同意」；转办、加签弹窗复用统一选人组件。显示服务端返回的 allowed_actions；无处理权限/暂停/已结束时隐藏审批按钮，可显示本人历史意见；发起人仍可撤回/重提，管理员仍用明确的管理员操作提示。桌面底栏固定或 sticky，中部独立滚动，底栏不遮挡末尾内容；移动端操作可折叠，长单据保持可阅读。按钮提交禁重复，冲突提示刷新而非误报成功。

建议将 `approval_detail.tmpl` 拆为通用 header / document shell / action footer 三个模板，加业务 renderer 注册和只读 DTO。统一个人端及管理端详情入口，不为每个业务重写整个审批页面。

## 6. 与线索立项、追加事项的衔接

线索创建原型是业务侧目标，不是本次审批引擎自动实现的功能。

- 首次立项：线索及初始事项作为一个聚合审批；在一个事务里建立未生效线索和事项、快照、审批实例；通过时统一生效并按原有 requirement 事件机制生成/启动工作任务，不为同一事项重复开启独立创建审批；退回仅解除本轮草稿冻结。计划负责人、验收标准等由线索业务服务校验。
- 后续追加：线索已经生效，不应把 lead.is_approved 重置为 false，也不能以整条 lead 作为待审批冻结对象。建议业务层建立独立且可追踪的「事项追加批次」送审标识（单次一组事项），批次 ID 作为审批 subject，归属线索 ID 作为上下文；如果既有代码已有批次/变更单对象，优先复用，不重复建表。现有审批配置按业务对象编码，追加批次如作为独立业务类型需注册对象、适配器及流程；也可扩展提交 subject 与流程编码解耦，但不要在引擎硬编码 lead 分支。默认建议一条线索同时仅一个未决追加批次，已生效工作照常进行，历史批次永久保留。
- 追加审批通过只激活本批次事项并记录事件，退回只解冻本批次草稿，原线索、原已生效事项、任务执行不受影响。已有事项调整以变更事项关联原项处理，不直接覆盖已生效记录。线索到方案、产品的转化与 Git 权限属于业务侧，不写进通用审批核心。
- 先完成审批核心与单据快照，再接线索专项，避免两个原型同时大规模改动造成重复审批或提前生效。批次数据结构与事项生成规则需在独立线索开发任务中核对实际代码。

## 7. 实施任务拆分

| 编号 | 内容 | 交付边界 |
|---|---|---|
| APR-01 | 快照字段迁移、适配器接口、首次/重提事务、历史兼容 | 先接客户等简单单据，确保原流程可用 |
| APR-02 | 四动作统一路由、锁内校验、任务/记录迁移、转办 | 保留原交接入口及角色资格；修复旧路由默认通过 |
| APR-03 | 前置加签、主任务暂停恢复、会签推进及终止清理 | 同意/不同意意见按确认规则；通知、待办和权限同步 |
| APR-04 | 通用审批页面三段式、只读 renderer、选人和流转展示 | 客户/机会点/工作事项等现有对象逐个接入，旧页面兼容 |
| APR-05 | 线索立项和追加事项适配 | 业务模块负责聚合单据、冻结、生效与事件；不重写核心 |

建议按以上顺序开发，提交应标明任务编号与实际涉及的迁移、文件；按项目既定方式直接提交 main，由用户自行运行和验收。本指导不要求开发机器人跑编译或测试；以下为人工验收清单，而非已执行结果。涉及迁移的任务应先核对当前最大迁移版本号，不在指导中预占号码。

## 8. 人工验收重点

1. 同意/退回行为、会签、管理员操作、撤回/重提与现行一致；未知动作不能被误判为同意。
2. A 转 B 后 A 待办消失且旧页面 POST 拒绝，B 获得待办且能审批；同人重复请求不多生成记录；交接管理员权限不被放宽。
3. A 加签 B，A 等待、B 待办；其他会签者可处理；B 完成意见后 A 恢复且下一节点尚未启动；A 同意且全部正常会签完成才推进。A/B 均不能利用旧页面越权；撤回/退回/管理员操作清除暂停及待办。
4. 同一审批快照不随客户名称、员工名称、字段标签或业务数据后续变化而改变；退回修改重提后新旧快照可分别查看；历史无快照记录明确标识；附件权限及历史版本正确。
5. 线索初次审批显示全部计划及验收标准，审批前不得执行未生效事项；追加审批只作用于当前批次，原工作照常执行，事件不重复。执行失败可重试不重开审批。
6. 桌面与手机的头部、业务中部、底部可读；审批无编辑入口，审批接口无法写业务字段；通知、待办数量、流转记录与实际任务一致。

## 9. 尚需确认的设计决策与边界

- 前置加签人的不同意，是意见返回原审批人，还是直接退回发起人？本指导默认前者，因为「你先看看我再看」；不把该建议当作已确认业务规则。
- 首版限制单人前置加签、禁止加签人再转办/加签、转办禁止循环，转办角色资格保持现有约束；转办/加签原因必填均为建议。
- JSON 采用实例内大文本存储及版本化 DTO；历史不补伪快照；完整附件版本能力、各对象详情组件的复用方式及追加批次当前代码尚未逐项核对。若发现现有机制可复用，优先复用。
- 本次仅开发指导和源码静态核查，未实现迁移、未更新原型、未编译或运行测试、未向 GitHub 提交。开发前需核对 main 后续变化。
