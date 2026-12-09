# T31 产品与方案生命周期及 Git 解耦专项

**仓库：** pzoey/cola_git_plm  
**基线：** 2026-12-09 main  
**状态：** T31.1、T31.5 代码已提交，待本机验收；T31.5A 为新增待开发任务，其余待开发  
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
- 初始权限映射建议：项目负责人映射为 Repository Admin，普通项目成员映射为 Write；若现有项目团队角色明确支持只读成员，再映射为 Read。不得把所有成员都提升为 Admin。
- 产品没有已审批项目归属时，按当前已提交 T31.5 的边界，仅创建人及系统管理员可访问；不得扩大为全员可读。
- 既有产品团队及 Gitea Team 是历史兼容数据，不再是运行时权限来源。先将有效项目团队权限同步为 Repository Collaborators，再核对并移除产品专属 Gitea Team 的仓库授权；确认无其他用途后，分阶段删除旧表、模型、同步任务和专属 Gitea Team。不得误删仍被其他仓库使用的通用 Gitea Team。
- Fork 创建独立产品后，Git 权限只从新产品所属项目团队计算，不继承来源产品的 Collaborators 或团队授权。

### 2.5 Fork

### 2.5 Fork

- 产品复用采用 Fork 创建独立新 Product，不采用多个项目共享同一产品的模式。
- Fork 复制所选产品/方案快照和 BOM；物料仍引用统一物料主档。
- 新产品拥有独立编号、方案、BOM、权限上下文及后续工程生命周期。
- 不复制团队、工作事项、工作任务、审批、订单和正式发布记录。
- 前期 Fork 不调用 Gitea Fork API；工程文件继承另走明确的工程派生流程。

## 3. 当前代码约束与已提交实现

1. T31.1 已提交迁移 468：\`odm_product.repo_id\` 可空并保留唯一索引；方案无分支用 \`branch_id=0\`、\`branch_name=""\` 表达。详见 main 提交 \`b5c214c\`。
2. T31.5 已提交项目团队业务授权：产品权限改为按已审批线索归属的机会点团队计算；无已审批绑定时仅创建人及系统管理员按规则访问。详见 main 提交 \`adadc3b\`。
3. 当前 T31.5 实现仍保留 \`product_team\` 作为技术同步记录，并继续使用 Gitea Team。该实现是过渡状态，不符合本轮最新简化决策；由 T31.5A 移除中间层。
4. \`ProductProjectScope\` 等逻辑已成为产品业务访问权限基础；后续保持项目团队边界，不回退到产品团队成员判权。
5. \`ProductVersion\` 仍以 \`branch_id=0\`、空 \`branch_name\` 表示无 Git 分支；所有工程操作需识别此状态。
6. \`odm_bom\` 以 product_version_id 关联；BOMUpdateRecord 的 workspace_uuid / commit_sha 约束仍是 T31.4 待处理点。
7. PRD/详设旧章节中关于产品团队、Gitea Team 和产品版本即 Git Branch 的描述，均以本专项最新决策为准。

## 4. 开发任务拆分

## 4. 开发任务拆分

### T31.1 数据模型与历史兼容
- repo_id 改为可空唯一列；NULL 表示未创建 Repository。禁止用 0 占位。
- branch_id 第一阶段保留 NOT NULL，以 0 表示未绑定 Branch；branch_name 为空字符串表示未绑定。服务层必须识别占位状态。
- 全仓检索 RepoID、BranchID、BranchName 的强制校验、查询、模板和 Gitea 调用。
- 迁移保留所有已有有效 ID 和历史关系，不回填、不清空、不重建。
- MySQL/SQLite 迁移策略由实际模型和注册序列决定，不预设迁移号。

### T31.2 产品与初始方案创建
- 新建产品时在一个数据库事务内创建 Product 和至少一个 ProductVersion。
- 默认 Product=planning，初始方案=draft/discussing。
- 不创建 Repository、Branch、Release 或 ProductTeam。
- 产品编码、产品分类 Schema、方案 Schema 的校验沿用现有服务。
- 事务失败时 Product 和初始方案均不留下半成品。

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

### T31.5A 取消产品团队技术中间层，Git 直接授权 Repository Collaborators（新增待开发）

**目标：** 在已完成 T31.5 业务权限切换的基础上，彻底移除产品团队对象和 Gitea Team 中间层。项目团队是唯一人员来源；Git Repository 直接维护协作者权限。

1. **移除产品团队运行时对象**
   - \`odm_product_team\`、\`odm_product_team_member\` 不再作为运行时业务对象或技术同步对象。
   - 移除 ProductTeam、ProductTeamMember 模型注册、查询/写入服务、成员 API、同步目标与 revision/hash 状态机制。
   - 不再为产品或方案创建任何 ProductTeam 记录。
   - 历史表可在权限迁移完成前暂存；确认迁移完成后通过独立迁移清理废弃表及索引。

2. **取消 Gitea Team 中间层**
   - 不再为产品或方案创建、维护专属 Gitea Team。
   - 不再通过 Gitea Team 将项目成员授权到产品仓库。
   - 不误删组织中仍被其他业务仓库使用的通用 Team；仅清理经核实为产品专属且无其他仓库依赖的旧 Team。

3. **直接使用 Repository Collaborators**
   - 以已审批线索 → 机会点 → 项目团队为唯一人员来源，结合项目成员角色计算每个产品 Repository 的目标协作者集合。
   - 对每个有效 Repository，直接调用 Gitea Repository Collaborators 能力添加、更新或移除协作者及权限。
   - 初始权限映射建议：项目负责人 Admin，普通项目成员 Write；只有项目团队本身支持只读角色时才映射 Read。不得把所有成员都提升为 Admin。
   - 系统管理员仍按系统级权限处理，不因此自动成为每个 Repository 的普通 Collaborator。
   - 项目团队成员新增、移除、角色变化及产品项目归属变化时，触发关联仓库权限重算；保留启动时及周期性补偿，确保同步失败可发现、可重试。
   - 产品尚无 Repository 时跳过 Git 同步；产品首次建仓时立即根据当时项目团队生成 Collaborators。
   - 产品业务访问仍由 ProductProjectScope / DataScope / RBAC 判定；Gitea Collaborators 只负责 Git 仓库访问，不反向成为业务数据权限来源。

4. **历史仓库权限迁移**
   - 先按当前已审批项目归属计算所有已有产品仓库的目标 Collaborators 并同步。
   - 核对同步结果及旧 Gitea Team 对仓库的授权来源，再移除产品专属 Gitea Team 的仓库授权，避免权限空窗或误撤销其他来源的授权。
   - 对无已审批项目归属的产品，遵循 T31.5 现有创建人/管理员边界；不得因迁移而向所有人开放。
   - 历史 ProductTeam 表/记录和旧 Gitea Team 只有在迁移核对完成后才清理。清理过程应可追溯，不能直接批量删除未知用途的 Team。

5. **验收边界**
   - 新增产品/方案不创建 ProductTeam 或 Gitea Team。
   - 项目团队成员可按角色直接成为对应 Repository Collaborator。
   - 移除成员或降低角色后，仓库权限同步撤销或降级。
   - 无 Repository 的产品不触发 Gitea API。
   - 已有工程仓库在迁移前后权限等价，不出现无意扩大或收缩。
   - 产品业务数据权限继续由项目团队关系和 DataScope/RBAC 控制。
   - 代码中不再有产品业务授权依赖 ProductTeam/Gitea Team 的路径。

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

## 6. 不在本专项范围
- 不移除 Gitea/Git，不替换文件版本控制引擎。
- 不重写现有工程 Workspace、Commit、Tag、Release。
- 不将数据库关系变更强制转换为 Git Commit。
- 不新建独立 Solution 主表或第二套 BOM 主表。
- 不建设多项目共享产品、复杂产品合并或跨项目方案合并。
- 不建设 AI 自动产品匹配。
- 不删除既有 Repository/Branch/Release；产品团队历史表和专属 Gitea Team 仅在 T31.5A 完成权限迁移核对后清理。
- 不在本专项中顺带调整供应链菜单结构。

## 7. 交付与验收边界

本专项文档用于安排开发，不代表代码已经修改。开发者应按当前 main 重新核对模型、迁移、服务、路由、模板和权限调用。提交代码后由 Tom 按既定约定自行安排构建、测试、数据库升级和业务验收；开发交付不擅自扩大为部署或验收工作。
