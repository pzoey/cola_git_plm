# T31 产品与方案生命周期及 Git 解耦专项

**仓库：** pzoey/cola_git_plm  
**基线：** 2026-12-09 main  
**状态：** T31.1、T31.5 代码已提交，待本机验收；T31.5A 已提交、T31.2 已实现，均待本机验收；其余待开发
**关联文档：** [PRD §44](ColaFlow_产品需求规格书_PRD.md#44-产品方案与-git-生命周期解耦-2026-12-09-最新确认)、[系统详设 §44](系统详细设计说明书.md#44-product方案与-git-生命周期解耦技术设计-2026-12-09)、[唯一开发任务清单 T31](01_演示闭环跟进事项清单.md#t31-产品与方案生命周期及-git-解耦-2026-12-09)

## 1. 背景与目标

当前 odm_product 创建时强制创建 Gitea Repository；odm_product_version 创建时强制绑定 Git Branch；产品版本团队同时承担业务成员管理和 Gitea Team 权限同步。随着业务流程调整，产品和方案在前期客户沟通、规格设计、BOM 估算阶段不应被 Git 资源创建所阻塞。

本专项以最少改动为原则，保留现有 Product、ProductVersion、BOM、Release 和 Git 工程底座，通过产品/方案状态控制 Git 资源的创建时机，并取消独立产品团队成员维护。

目标不是移除 Git，而是让 Git 从产品/方案的创建前置条件变成正式工程阶段按需使用的文件版本管理能力。

## 2. 已确认的业务决定

### 2.1 产品与方案

- Product 是独立业务主档，前期不要求 Repository。
- 创建 Product 时必须同步创建至少一个 ProductVersion；该对象在业务界面称为「方案」。
- 第一阶段继续使用 odm_product_version，不新建 odm_solution 平行主表。
- 一个 Product 可以有多个方案；方案拥有独立规格、扩展字段、BOM、状态和历史。
- 正式发布记录才称为「版本」；Git Branch 不再直接称为业务方案。

### 2.2 Git 生命周期

- Product 初始状态 planning，不创建 Repository。
- Product 进入 development 时创建或绑定 Repository。
- 方案初始状态 draft/discussing，不创建 Branch。
- 某个方案进入 development 时创建或绑定 Branch；同一产品其他方案可以继续停留在前期阶段。
- 正式工程的 Workspace、Commit、Tag、Release 继续使用现有机制。
- Git 只追踪工程文件；业务关系、BOM 权威数据及其变更记录由数据库负责。业务数据变化不要求生成 Git Commit。

### 2.3 方案 BOM 与历史

- 前期方案阶段必须可维护 BOM 物料、数量、单位、备注及预估单价。
- 复用 odm_bom、odm_material 和 product_version_id 关系，不新建平行 BOM 主表。
- planning 阶段可直接保存数据库 BOM，不要求 Commit Workspace。
- 直接变更必须记录操作者、时间、变更前后内容和原因；CommitSHA 为空，不伪装成 Git 提交。
- 方案重要调整应保存完整历史快照，至少包括方案字段、Schema 版本和当时 BOM 明细。
- 正式工程阶段仍使用现有 Workspace 和正式 BOM 门禁；正式发布成本快照规则不变。

### 2.4 团队与权限（最新决策：不保留产品团队及 Gitea Team 中间层）

- 项目团队（\`odm_project_team\` / \`odm_project_team_member\`）是唯一业务人员管理来源。
- 产品和方案不维护任何独立团队、成员、负责人名单或产品级成员关系。产品创建人、修改人仅作为审计信息。
- 产品业务访问权限直接根据产品所属的已审批线索/机会点关系，解析对应项目团队，并结合现有 DataScope/RBAC 判定。
- Git 权限不再经过 \`odm_product_team\`、\`odm_product_team_member\` 或 Gitea Team。对已创建 Repository 的产品，系统直接把所属项目团队成员同步为该 Repository 的 Collaborators。
- 项目团队成员新增、移除或角色变化时，重新计算该项目关联产品仓库的 Collaborators；产品尚无 Repository 时不执行 Git 权限操作。
- 负责人和普通成员沿用 Write；不增加 Gitea 仓库 Admin 权限。系统管理员通过原生系统权限访问。
- 产品没有已审批项目归属时，按当前已提交 T31.5 的边界，仅创建人及系统管理员可访问；不得扩大为全员可读。
- 未正式上线，不迁移旧产品团队数据、不双轨。撤销能明确识别的旧产品仓库 Team 授权并移除两个废弃表；不批量删除原生 Gitea Team 或其他业务授权。
- Fork 创建独立产品后，Git 权限只从新产品所属项目团队计算，不继承来源产品的 Collaborators 或团队授权。

### 2.5 Fork

- 产品复用采用 Fork 创建独立新 Product，不采用多个项目共享同一产品的模式。
- Fork 复制所选产品/方案快照和 BOM；物料仍引用统一物料主档。
- 新产品拥有独立编号、方案、BOM、权限上下文及后续工程生命周期。
- 不复制团队、工作事项、工作任务、审批、订单和正式发布记录。
- 前期 Fork 不调用 Gitea Fork API；工程文件继承另走明确的工程派生流程。

## 3. 当前代码约束与已提交实现

1. T31.1 已提交迁移 468：\`odm_product.repo_id\` 可空并保留唯一索引；方案无分支用 \`branch_id=0\`、\`branch_name=""\` 表达。详见 main 提交 \`b5c214c\`。
2. T31.5 已提交项目团队业务授权：产品权限改为按已审批线索归属的机会点团队计算；无已审批绑定时仅创建人及系统管理员按规则访问。详见 main 提交 \`adadc3b\`。
3. T31.5A 移除产品团队运行时对象和 Gitea Team 中间层，采用原生仓库直接协作者；迁移 469 不复制旧权限。
4. \`ProductProjectScope\` 等逻辑已成为产品业务访问权限基础；后续保持项目团队边界，不回退到产品团队成员判权。
5. \`ProductVersion\` 仍以 \`branch_id=0\`、空 \`branch_name\` 表示无 Git 分支；所有工程操作需识别此状态。
6. \`odm_bom\` 以 product_version_id 关联；BOMUpdateRecord 的 workspace_uuid / commit_sha 约束仍是 T31.4 待处理点。
7. PRD/详设旧章节中关于产品团队、Gitea Team 和产品版本即 Git Branch 的描述，均以本专项最新决策为准。

## 4. 开发任务拆分

### T31.1 数据模型与历史兼容
- repo_id 改为可空唯一列；NULL 表示未创建 Repository。禁止用 0 占位。
- branch_id 第一阶段保留 NOT NULL，以 0 表示未绑定 Branch；branch_name 为空字符串表示未绑定。服务层必须识别占位状态。
- 全仓检索 RepoID、BranchID、BranchName 的强制校验、查询、模板和 Gitea 调用。
- 迁移保留所有已有有效 ID 和历史关系，不回填、不清空、不重建。
- MySQL/SQLite 迁移策略由实际模型和注册序列决定，不预设迁移号。

### T31.2 产品与初始方案创建（已实现，待本机验收）
- 产品库「新建产品」和线索「新建并绑定产品」复用无 Git 建档服务：同事务保存一个 planning 产品和一个 draft 方案；从线索发起时，绑定也在同一事务，任一步骤失败整体回滚。
- 复用迁移 468：产品仓库为 NULL，方案分支 ID 为 0、名称为空；不创建 Repository、Branch、Release 或团队，也不同步仓库协作者。
- 原有编码和分类 Schema 校验照旧。规划中产品可编辑主档资料，但不能通过普通编辑进入工程状态；线索方案清单显示尚无分支的草稿方案。
- 已有工程升级和派生路径不变。状态驱动建仓、建分支留给 T31.3，前期 BOM 维护留给 T31.4。

### T31.3 状态控制与 Git 资源创建
- Product planning→development 时调用幂等建仓服务。
- 方案 confirmed→development 时调用幂等建分支服务。
- 首个工程方案可映射默认分支，后续方案创建独立分支。
- 状态只有在 Repo/Branch 成功绑定后才允许变更成功。
- 处理 Gitea 成功、数据库失败、请求重试、名称冲突、资源已存在但未绑定等异常。
- Release、Workspace、Commit 只对有效 Git 资源开放。

### T31.4 前期方案 BOM 与历史
- 复用 odm_bom 与物料主档；planning 阶段允许直接维护 BOM。
- 不创建 Commit Workspace，不生成虚假 CommitSHA。
- 直接 BOM 修改与业务历史必须同事务处理。
- 检查 odm_bom_update_record 当前 WorkspaceUUID 强制校验和 UpdateStatus 语义；选择最小兼容扩展，明确区分 planning 直接变更与工程工作区变更。
- 方案重要调整保存可还原的完整快照（方案 ext_json/schema_version、描述、BOM 明细、变更说明、操作者、时间）。优先复用现有审计；不足时新增最小快照表，不建设通用版本控制引擎。
- 工程阶段继续走现有 Workspace、审批/提交及正式 BOM 生效机制。

### T31.5 项目团队业务授权（代码已提交，待本机验收）

- 已通过 \`adadc3b\` 将产品业务访问范围改为按已审批线索关联的机会点团队计算，并处理无项目归属产品的创建人/系统管理员访问边界。
- 已移除产品团队独立业务维护入口、路由及成员管理能力；历史产品团队记录暂时保留。
- 当前提交仍保留 ProductTeam 作为 Gitea Team 技术同步记录。该实现是过渡状态，不再符合最新简化决策；不得视为最终架构。

### T31.5A 取消产品团队技术中间层，Git 直接授权 Repository Collaborators（已实现，待本机验收）

**目标：** 在已完成 T31.5 业务权限切换的基础上，彻底移除产品团队对象和 Gitea Team 中间层。项目团队是唯一人员来源；Git Repository 直接维护协作者权限。

1. **权限来源**：沿用已审批线索 → 机会点团队及产品数据权限。负责人和成员为 Write，不升为 Admin。无已审批归属仍沿用创建人/系统管理员边界；无仓库时跳过 Git 权限。
2. **直接授权**：一个仓库同步一次，不按方案重复建 Team。协作者行分别保存原生直接权限和机会点授权，生效取较高值；调岗或退出时只撤销机会点授权。产品的业务权限仍由 T31.5 的 DataScope/RBAC 控制。
3. **触发与保护**：已有建仓入口在建档成功后同步；进出项目或团队变化重算，启动及每五分钟补偿。保留分支和标签保护，工程正式写入仍走工作区和发布；Gitea 不再默认把建仓人加为仓库 Admin。
4. **未上线清理**：迁移 469 清理 `product_team` / `product_team_member` 和能够明确定位的旧产品仓库 Team 授权。新授权从当前项目团队计算，不复制旧成员、不双轨；不批量删除原生 Gitea Team，不动已有仓库、分支和 Release。
5. **本机验收**：同一机会点下普通成员和负责人均为直接 Write；移除成员只撤销机会点授权，有独立授权者仍可按原授权访问；无仓产品不写 Git 权限；工程分支/标签不能通过普通 Git 推送绕过工作区。

### T31.6 页面与业务术语
- 新建产品表单必须包含至少一个初始方案，可在同一表单填写方案名称/编号及方案 Schema 字段。
- 产品详情的「版本/配置版本」在工程方案语义下统一显示「方案」；正式发布记录显示「版本」。
- 方案列表展示业务状态，不展示 Branch 名称等 Git 术语。
- planning 产品显示方案、BOM、历史等业务能力；工程文件、Commit、Release 等操作在无 Git 资源时隐藏或禁用，并给出进入工程开发的明确入口。
- 产品团队成员区域移除；团队成员信息从当前业务项目团队上下文查看，不在产品上维护。

### T31.7 产品 Fork
- 从已有产品选择来源方案/修订快照，创建独立 Product 和至少一个新方案。
- 复制产品通用字段、方案 Schema 数据、BOM 明细和预估成本；物料引用保持原 material_id。
- 记录来源 Product 和来源方案/修订。已有 source_product_id、source_release_id、source_commit_sha、source_git_tag 优先复用；若无法表示无 Release 的来源方案，增加最小来源方案引用。
- 不复制团队、任务、工作事项、审批、订单、Release。
- 新产品初始状态为 planning，不自动创建 Repository 或 Branch。

## 5. 推荐实施顺序

| 顺序 | 任务 | 依赖 | 目的 |
|---|---|---|---|
| 1 | T31.1 模型与全仓依赖盘点 | 无 | 已提交，待本机验收 |
| 2 | T31.5 项目团队业务授权 | T31.1 | 已提交，待本机验收 |
| 3 | T31.5A 直接 Repository Collaborators 授权 | T31.5 | 移除 ProductTeam/Gitea Team 中间层 |
| 4 | T31.2 产品与初始方案创建 | T31.1、T31.5 | 形成无 Git 的产品业务主链 |
| 5 | T31.3 状态驱动建仓/建分支 | T31.2、T31.5A | 保留正式工程能力并同步项目权限 |
| 6 | T31.4 方案 BOM 与历史 | T31.2 | 支持前期方案评估 |
| 7 | T31.6 页面及术语调整 | T31.2—T31.5A | 形成一致业务体验 |
| 8 | T31.7 Fork | T31.2、T31.4、T31.5A | 支持独立产品派生 |

## 6. 不在本专项范围
- 不移除 Gitea/Git，不替换文件版本控制引擎。
- 不重写现有工程 Workspace、Commit、Tag、Release。
- 不将数据库关系变更强制转换为 Git Commit。
- 不新建独立 Solution 主表或第二套 BOM 主表。
- 不建设多项目共享产品、复杂产品合并或跨项目方案合并。
- 不建设 AI 自动产品匹配。
- 不删除既有 Repository/Branch/Release；不兼容旧产品团队数据；仅撤销可以明确归属的专属 Team 仓库授权。
- 不在本专项中顺带调整供应链菜单结构。

## 7. 交付与验收边界

本专项文档用于安排开发，不代表代码已经修改。开发者应按当前 main 重新核对模型、迁移、服务、路由、模板和权限调用。提交代码后由 Tom 按既定约定自行安排构建、测试、数据库升级和业务验收；开发交付不擅自扩大为部署或验收工作。
