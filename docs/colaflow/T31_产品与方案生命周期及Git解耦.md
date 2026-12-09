# T31 产品与方案生命周期及 Git 解耦专项

**仓库：** pzoey/cola_git_plm  
**基线：** 2026-12-09 main  
**状态：** 业务方向已确认，待开发安排  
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

### 2.4 团队与权限

- 取消产品和方案独立的业务团队成员维护入口。
- 项目团队（odm_project_team / odm_project_team_member）是业务协作人员权威来源。
- 产品/方案读写权限由 DataScope/RBAC 与所属机会点/项目的业务关系计算。
- 产品创建人、修改人等审计信息保留，但不作为团队关系。
- 历史 product_team/product_team_member 暂不删除。若其继续用于 Gitea Team 权限映射，只作为技术同步适配，成员目标由项目团队计算，不再单独维护。
- 必须确保无 Git 产品仍可按业务项目权限访问；不能因删除产品团队入口而把产品变成全员可见。

### 2.5 Fork

- 产品复用采用 Fork 创建独立新 Product，不采用多个项目共享同一产品的模式。
- Fork 复制所选产品/方案快照和 BOM；物料仍引用统一物料主档。
- 新产品拥有独立编号、方案、BOM、权限上下文及后续工程生命周期。
- 不复制团队、工作事项、工作任务、审批、订单和正式发布记录。
- 前期 Fork 不调用 Gitea Fork API；工程文件继承另走明确的工程派生流程。

## 3. 当前代码约束（已静态查看）

以下是当前 main 中已确认的耦合点，开发前仍需全仓检索所有调用方：

1. models/odm/product.go：Product.RepoID 当前为 NOT NULL UNIQUE；CreateProduct 拒绝 RepoID<=0；readableProductCond、UserCanReadProduct 和 UserCanReadProductVersion 通过 product_team/product_team_member 判权。
2. models/odm/product_version.go：ProductVersion.BranchID 当前为 NOT NULL；CreateProductVersion 当前要求 branch_id > 0。
3. models/odm/product_team.go：产品团队按 ProductVersion 建立，并保存 Gitea Team 同步目标、同步状态。
4. services/odm/product.go：createProduct 当前创建 Repository、读取默认分支、创建 Product 和 ProductVersion、创建 ProductTeam，并同步 Gitea Team。
5. models/odm/bom.go：odm_bom 以 product_version_id 关联；BOMUpdateRecord 有 workspace_uuid 和 commit_sha；CreateBOMUpdateRecord 当前强制 workspace_uuid 非空。
6. PRD/详设旧章节将产品版本描述为 Git Branch，并在产品详情显示产品团队，需要由本专项最新规则覆盖。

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

### T31.5 项目团队与权限调整
- 产品详情移除产品团队成员 Tab、维护按钮及相应业务 API 入口。
- 盘点产品列表、详情、方案、BOM、附件、报价和工程操作权限。
- 产品读写权限改为通过产品所属线索/机会点/项目关系解析项目团队，并结合现有 DataScope/RBAC。
- 必须处理产品没有项目关联、项目团队变更、多个业务关联和系统管理员等边界；默认拒绝不明确的访问，不允许退化为全员可见。
- Gitea Team 如果短期保留，作为技术同步适配：从项目团队生成目标成员，项目团队变化时重新计算并幂等同步。
- 历史产品团队记录和 Gitea Team 暂时保留；不做物理删除。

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
| 1 | T31.1 模型与全仓依赖盘点 | 无 | 先识别硬耦合和迁移风险 |
| 2 | T31.2 产品与初始方案创建 | T31.1 | 形成无 Git 的产品业务主链 |
| 3 | T31.3 状态驱动建仓/建分支 | T31.1、T31.2 | 保留正式工程能力 |
| 4 | T31.4 方案 BOM 与历史 | T31.2 | 支持前期方案评估 |
| 5 | T31.5 团队与权限切换 | T31.1、T31.2 | 无产品团队仍安全可用 |
| 6 | T31.6 页面及术语调整 | T31.2—T31.5 | 形成一致业务体验 |
| 7 | T31.7 Fork | T31.2、T31.4 | 支持独立产品派生 |

## 6. 不在本专项范围
- 不移除 Gitea/Git，不替换文件版本控制引擎。
- 不重写现有工程 Workspace、Commit、Tag、Release。
- 不将数据库关系变更强制转换为 Git Commit。
- 不新建独立 Solution 主表或第二套 BOM 主表。
- 不建设多项目共享产品、复杂产品合并或跨项目方案合并。
- 不建设 AI 自动产品匹配。
- 不删除历史产品团队表、历史 Gitea Team 或既有仓库。
- 不在本专项中顺带调整供应链菜单结构。

## 7. 交付与验收边界

本专项文档用于安排开发，不代表代码已经修改。开发者应按当前 main 重新核对模型、迁移、服务、路由、模板和权限调用。提交代码后由 Tom 按既定约定自行安排构建、测试、数据库升级和业务验收；开发交付不擅自扩大为部署或验收工作。
