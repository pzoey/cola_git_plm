# T14 权限及 Git 保护核查

日期：2026-11-28。对照 PRD §5、§10、§11.3、§16.7-§16.8、§24.5，详设 §8、§9.3，以及当时 `main`（`64ebd54`）源码。本轮只做核查并记录建议，不把对象权限改造成完整矩阵，不收口原生 Git/API，不改发版或成本的角色门禁。清单里 2026-11-27 的角色分配问题单独分析，根因尚未在库里被唯一证实，本轮不改代码。

先核过 T13 的 8 个待确认：已完整写入清单 T13、PRD §24.5「T13 实施后待确认」、详设 §24.5 同名小节，无需补写。

结论摘要：符合 16 条，偏差 8 条，缺口 14 条。最大风险是产品仓库的原生 Git/API/Tag 仍按 Gitea 仓库权限执行，产品版本团队成员可以直接 `git push` 到版本分支，绕过工作区、审批和 BOM 一致性协议。

工作量口径：小（约 0.5-1 天）、中（约 2-4 天）、大（约 1-2 周或需先做业务决策）。

## 1. 现行实现概要

- 身份仍是 Gitea 账号。ODM 角色（`odm_role` / `odm_user_role`）只决定菜单；业务数据范围由「数据权限配置」和 `DataScopeCond`（`services/odm/data_scope.go`）决定；项目团队、产品版本团队、客户团队互相独立。
- 页面级：`MenuNavigation`（`routers/web/odm/menu_nav.go:28`）既生成导航，也拒绝没有授权的 URL。管理后台 `/-/admin`、`/-/admin/odm` 另外要求 Gitea 站点管理员（`adminReq`，`routers/web/web.go:1048`、`:1204`）。
- 产品工程：`ProductTeam` 是业务权威，同步为系统组织下的 Gitea Team（`odm-pt-{id}`，仓库写权限 + 分支推送白名单）。项目团队变化不同步仓库。
- 内置角色 `system_admin` 在菜单和数据范围上被视为系统管理员（`IsSystemAdministrator`，`services/odm/menu_access.go:116`），但不等于 Gitea 站点管理员，也打不开 `/-/admin`。

## 2. 核查表

### 2.1 对象级列表 / 详情 / 附件 / 写入

| 编号 | 要求 | 代码位置 | 结论 | 建议修法与工作量 |
| --- | --- | --- | --- | --- |
| A1 | 列表必须在 SQL 中过滤，不得先查全量再在内存里筛 | `DataScopeCond`：`services/odm/data_scope.go:378`；客户、品牌、线索、需求、机会点、任务、产品、物料、供应商等列表已接入 | 符合（已接入对象） | - |
| A2 | 详情、搜索、统计按对象校验，无权时不得证实记录存在 | `EnsureCanReadData` / `ErrDataScopeDenied`：`data_scope.go:443`；产品用 `ErrProductNotExist`（`product_access.go:47`） | 符合（已接入对象） | - |
| A3 | 附件和下载必须走同一权限 | 机会点：`GetReadableProjectAttachment`；需求：`GetReadableRequirementAttachment`（`requirement_attachment.go:195`）；物料：`GetReadableMaterialFile`（`routers/web/odm/material_inquiry.go:120`） | 符合（这三类） | 工程工作区文件主要走工作区权限。若还有直接仓库文件/LFS 下载入口，随 Git 收口一并处理。中。 |
| A4 | 写入必须校验用户、归属、团队和动作，不能只靠隐藏按钮 | 审批中冻结：`EnsureBusinessWritable`（`approval_scope.go:118`）。不少更新（如 `UpdateCustomer`：`customer.go:100`）是「能读且未冻结即可写」。`SetCustomerStatus`（`customer.go:143`）连可读校验都没有（路由在 `/-/admin/odm`，受站点管理员限制）。`UpdateMaterial`（`material.go:276`）服务层不接收调用人，前台先走 `GetMaterialForUser` | 偏差 / 部分缺口 | 按 PRD §10.4 把「维护主数据」「维护项目」「处理任务」等写成服务层动作校验，不能用读权限代替写权限。中到大。状态变更至少补上可读校验：小。 |
| A5 | 未配置数据权限时的默认策略 | `ResolveDataScope`（`data_scope.go:238-242`、`:287-294`）：没有配置、停用或非法值视为全员可见 | 偏差（代码有意如此，与最小权限相反） | 先确认默认是「全员可见」还是「拒绝」。若改为拒绝，需同时给演示和内置角色配好范围，避免所有人进不去。中，且要业务确认。 |
| A6 | 物料、供应商按团队/部门过滤 | `dataScopeRules`（`data_scope.go:77-178`）没有 `material`、`supplier`。配成 team/department 时回退为全员可见（`:315-326`） | 缺口 | 明确锚点（创建人、采购角色或独立团队）后再补规则。中，先确认模型。 |
| A7 | 客户负责人/团队仅系统管理员可维护，成员身份不自动给业务权限 | `CanManageCustomerTeam`（`customer_team.go:20`）只认 Gitea `IsAdmin`，不认 ODM `system_admin` 角色 | 部分符合 | 若 ODM 系统管理员也应能维护，改为 `IsSystemAdministrator`。小。 |

### 2.2 RBAC 菜单与数据范围

| 编号 | 要求 | 代码位置 | 结论 | 建议修法与工作量 |
| --- | --- | --- | --- | --- |
| B1 | 角色控制菜单，数据范围单独配置，互不替代 | 角色说明与 `ResolveUserMenuTree`（`menu_access.go:134`）；`ResolveDataScope` 独立 | 符合 | - |
| B2 | 仅隐藏菜单不构成权限；直接 URL 也要拒绝 | `MenuNavigation`（`menu_nav.go:28-67`） | 符合 | - |
| B3 | 系统管理员拥有全部菜单和全部业务数据 | 站点管理员或 ODM `system_admin`：`IsSystemAdministrator`（`menu_access.go:116`）、`data_scope.go:248-264`。内置该角色不写 `odm_role_menu`，完全靠这一判断 | 符合（业务菜单和数据） | 见 B4。 |
| B4 | 普通用户不得通过隐藏菜单或直接 URL 获得组织管理能力 | `/-/admin`、`/-/admin/odm` 使用 `adminReq`（只要 Gitea 站点管理员）。ODM `system_admin` 看不到系统分组菜单（`buildNavigationNodes` 对 `/-/admin` 再按 `doer.IsAdmin` 过滤，`menu_navigation.go:111`、`:174`），也打不开这些页面 | 偏差 | 先确认「系统管理员」是只指 Gitea 站点管理员，还是也包括 ODM 角色。若包括，需要让管理路由改用 `IsSystemAdministrator`，并在导航里放出系统菜单。中。这与下方角色分配问题的现象有关。 |
| B5 | 组织架构不自动授予项目、产品或仓库权限 | 组织关系只用于审批人解析，不写入项目/产品团队 | 符合 | - |

### 2.3 产品版本白名单

| 编号 | 要求 | 代码位置 | 结论 | 建议修法与工作量 |
| --- | --- | --- | --- | --- |
| C1 | 版本团队是该版本的业务访问白名单；加入一个版本不自动获得同一产品其他版本的权限 | 业务层：`EnsureUserCanReadProductVersion` / `EnsureUserCanWriteProductVersion`（`product_access.go:93-122`）按版本团队判断。底层：同一产品共用一个仓库，Gitea Team 是整仓写权限（`product_team_sync.go:112`） | 业务层符合，底层缺口 | 见第 2.5 节。若要真正隔离读取，需要拆仓、或自定义读取代理，工作量都是大。至少应在产品上明确：Git 层目前不能隔离分支读取。 |
| C2 | 读取、暂存、正式提交、团队管理、工程审批、正式发布是不同动作，不得只用仓库写权限推导 | 团队管理限负责人（`product_access.go:124`）。暂存/提交走版本团队。正式发布和审批用 `ensureBOMVersionWriter`（版本团队写），不是独立发布角色。仓库写权限单独存在，且可绕过业务入口 | 偏差 | 把发布、审批、成本维护收成独立动作，并与 Git 收口一起做。中到大，部分取决于 AR/SR 确认。 |
| C3 | 分支保护不能被说成完整的分支读取隔离；白名单承诺必须与底层 Git 可读范围一致 | 只同步了推送白名单（`syncProductBranchProtection`，`product_team_sync.go:150-187`，`CanPush=true`，`EnableWhitelist=true`）。读始终是整仓 | 缺口（与 PRD 警告一致，尚未弥补） | 文档先写清「读整仓、写受推送白名单约束」。若必须读隔离，属于大改。 |

### 2.4 团队同步与撤权失败保护

| 编号 | 要求 | 代码位置 | 结论 | 建议修法与工作量 |
| --- | --- | --- | --- | --- |
| D1 | ProductTeam 为权威；同步有目标成员修订/哈希、状态、错误和重试；旧任务不得覆盖新成员集 | `RefreshProductTeamSyncTarget`、`MarkProductTeamSyncSucceeded`（`models/odm/product_team.go:205`，修订号不匹配则拒绝）、`SyncProductTeam`（`product_team_sync.go:35`） | 符合 | - |
| D2 | 撤权失败不得显示同步成功，并明确剩余风险；可重试 | 撤销失败会让整次同步失败并记 `error`。产品详情显示失败原因、剩余风险和「重新同步」（`templates/odm/product_detail.tmpl:357-396`） | 符合（对 Gitea Team 成员） | 核对范围目前只含 Team 成员，不含创建时留下的仓库协作者，见 E3。补协作者核对：小到中。 |
| D3 | 项目团队变化不触发仓库权限同步 | 只有产品团队同步 | 符合 | - |

### 2.5 原生 Git、API、Tag 绕过（关键风险）

| 编号 | 要求 | 代码位置 | 结论 | 建议修法与工作量 |
| --- | --- | --- | --- | --- |
| E1 | 禁止通过原生 Git/API/页面绕过工作区、审批和版本权限 | Git HTTP/LFS 仍走 Gitea 鉴权（`web.go:2214-2219`）。`HookPreReceive`（`routers/private/hook_pre_receive.go`）没有 ODM 校验。网页仓库、API `POST /repos/{owner}/{repo}/tags` 等同样只看仓库权限 | 缺口，高风险 | 建议分步：① 产品仓禁止网页编辑/PR/直接打 Tag，或跳转到工作区；② 预接收钩子只允许 ODM 正式提交（及受控发版 Tag）；③ 评审是否关闭个人 Git 推送，改由服务账号提交。大。 |
| E2 | 版本分支的推送白名单不能等于「可以直接推正式分支」 | `CanPush=true` 且白名单为该版本 Gitea Team。团队成员可以对版本分支 `git push`，绕过工作区、统一审批和 Git/BOM 一致性协议 | 缺口，高风险 | 与 E1 一起：受控分支改为禁止人员直推，只允许 ODM 提交过程写入。中到大。 |
| E3 | 仓库协作者不得在退出产品团队后仍保留权限 | `CreateRepositoryDirectly`（`services/repository/create.go:420-424`）在创建人不是仓库管理员时，会把创建人加为 Admin 协作者。产品团队同步只维护 Gitea Team，从不增删协作者 | 缺口，高风险 | 创建产品仓后去掉创建人协作者（权限只留在版本团队）；同步时核对并撤掉多余协作者；已有仓库做一次盘点。中。不迁已有业务数据的话，也只需清协作者。 |
| E4 | 组织 Owners 等「包含全部仓库」的团队不得自动获得新产品仓 | 创建仓库时，组织里 `IncludesAllRepositories` 的团队会被自动关联（`create.go:406-418`）。Owners 团队通常就是这样 | 缺口 | 创建产品仓后移出这类团队，或保证系统组织 Owners 只有真正的系统管理员。小到中。 |
| E5 | 正式发布 Tag 只能由发版过程创建，失败可恢复、不另打第二枚不同 Tag | 业务发版走 `ApproveProductRelease`。没有产品仓 Tag 保护；有仓库写权限的人可通过 API、网页或 `git push --tags` 打同名或冲突 Tag | 缺口 | 同步 Tag 保护规则，预接收钩子拒绝非发版路径的 Tag。中。 |
| E6 | API Token 权限等同账号，不能绕过项目、产品、客户及业务操作权限（PRD §16.8） | Token 复用 Gitea AccessToken、Scope 为 `all`。调用 Gitea 仓库 API 时只走仓库权限，不走 `DataScopeCond` 或产品团队 | 缺口 | 仓库类 API 按产品仓拦截或改走 ODM 服务；业务对象 API 必须走同一套数据权限。中到大。 |

### 2.6 审批人及 AR / SR 权限

| 编号 | 要求 | 代码位置 | 结论 | 建议修法与工作量 |
| --- | --- | --- | --- | --- |
| F1 | 审批人按规则解析，组织角色不自动给项目/产品权限 | `approval_approver.go`；创建审批与数据权限分离 | 符合（创建审批） | 任务类型审批尚未落地，见 T13。 |
| F2 | 正式发布由有权维护该版本的人发起，审批人按规则或待确认的 SR/角色 | `ensureBOMVersionWriter`：该版本团队成员可发起、通过、拒绝 | 偏差，即 T11 待确认第 1、4 条 | 确认后把发起和审批改为指定角色或 SR。中。在此之前不要自行收窄，以免演示走不通。 |
| F3 | 成本与价格档是否只限 SR 或特定角色（T10 第 6 条） | `GetProductVersionCost` / 维护价格档使用 `EnsureUserCanWriteProductVersion`（`product_cost.go:126`、`:251`），即版本团队成员。读成本也用了写权限 | 缺口 / 偏差 | 确认后拆成「读成本」和「维护价格档」两个动作。中。 |
| F4 | 订单引用已发布价格档是否还要产品团队权限（T12 第 7 条） | `project_order_source.go` 注释写明：能读该机会点下的线索即可，方便 AR 下单 | 缺口（有意保持，待确认） | 若 AR 下单是目标，维持并写进 PRD；若需要产品团队权限，再加校验。小到中。 |
| F5 | 代码中没有独立的 AR/SR 角色编码或岗位校验 | 内置角色有 `sales`、`sales_manager`、`rnd`、`product_owner` 等，但成本和发版逻辑都不读这些编码 | 缺口 | 先定义 AR/SR 与内置角色的对应，再在门禁中使用。中，依赖确认。 |

### 2.7 T10、T11、T12 留下的权限问题

| 编号 | 来源 | 现状 | 建议 |
| --- | --- | --- | --- |
| T10-6 | 成本与价格档是否只限 SR | 版本团队可见可改 | 同 F3，先确认再改。 |
| T11-1 | 正式发布是否只限 SR | 版本团队可发起和审批 | 同 F2。 |
| T11-4 | 发版审批与统一审批的关系 | T13 已核查：保持独立。审批人范围仍待确认 | 本轮不合并。 |
| T12-7 | 下单是否还要产品团队权限 | 只需能读线索 | 同 F4。 |

这四条已在清单和 PRD/详设 §24.5，不重复扩写。

## 3. 角色授权提示成功但未生效（2026-11-27）

现象：管理员在网页给账号 `one`（用户 ID 4）分配内置「系统管理员」角色（`system_admin`），页面提示成功；该账号登录后仍无业务菜单；查询账号与角色的关联时，角色编码、名称和启用状态均为空。

两个写入入口：

1. 角色成员：`POST /-/admin/odm/roles/{id}/members` → `AdminRoleMemberAdd`（`routers/web/odm/role.go:325`）→ `AddRoleMember` / `AddUserRole`。成功文案是「已添加成员 {用户名}」。即使用户已经是成员，也会提示成功（幂等，不再插入）。失败已经 `Flash.Error(err.Error())`。
2. 用户角色分配：`POST /-/admin/odm/users/{user_id}/roles` → `AdminUserRolesSave`（`role.go:458`）→ `SetUserRoles` / `ReplaceUserRoles`。成功文案是「角色分配已保存」。失败同样有错误提示。

写入路径在源码上看是完整的：校验角色存在且启用，按 `user_id` + `role_id` 插入 `odm_user_role`。读取菜单时，`system_admin` 不依赖 `odm_role_menu`，只靠 `UserHoldsRoleCode`（`models/odm/role.go:311`：`odm_user_role.role_id = odm_role.id` 且 `code = 'system_admin'` 且启用）。若这一行写对了，该账号应看到全部业务菜单（客户库、产品库等）。

同时存在三个容易混淆的点，还不能单靠阅读源码把「关联字段为空且没有业务菜单」收成唯一根因：

1. **ODM 系统管理员 ≠ Gitea 站点管理员。** 即使角色生效，系统分组（管理后台、角色管理、数据权限等）仍被藏掉，`/-/admin` 也会被 `adminReq` 拒绝。如果当时期待的是和管理员一样的后台菜单，会误报「没有菜单」。业务菜单（`/odm/...`）按设计应该出现。
2. **用户角色列表的展示查询较脆弱。** `ListRolesByUserIDs`（`models/odm/role.go:329`）用 `Select` + `Join` 映射到自定义结构。若驱动返回的列名带表前缀或 `Select` 未按预期覆盖，就可能出现「有关联行，但编码、名称、启用状态为空」。这可以解释列表上的空字段，但解释不了 `UserHoldsRoleCode` 失败（后者是直接按 `role_id` 和 `code` 查）。`GetUserRoleAssignment` 则是先取 `role_id` 再对勾选，不依赖这次 Join。
3. **没有当时的数据库行，无法证明 `role_id` 是否写成了正确的 `odm_role.id`。** 若 `role_id` 对不上，Join 不到角色，列表字段会空，菜单也不会出现。源码插入用的是路径里的角色 ID 或表单 `role_ids`，未见确定的写错点。

因此本轮不改代码。建议在验收环境直接查：

```sql
SELECT ur.id, ur.user_id, ur.role_id, r.code, r.name, r.enabled
FROM odm_user_role ur
LEFT JOIN odm_role r ON r.id = ur.role_id
WHERE ur.user_id = 4;
```

若 `role_id` 有值但 `r.code` 为空，是脏数据或写错 ID；若 `code = 'system_admin'` 仍无业务菜单，再查 `odm_menu_resource` 是否已同步（`registered=1 AND enabled=1`），以及该用户是不是被 `MustChangePassword` 挡住导航（`templates/base/head_navbar.tmpl:10`）。写入失败时，两个入口都已经把错误原因闪回页面，这一条验收标准目前已满足。

## 4. 建议修复顺序

1. **先用数据库核实角色分配问题**（小）。确认后再决定是否改展示查询，或把 ODM 系统管理员与站点管理员对齐（B4）。
2. **收口产品仓最危险的写旁路**（大，可拆步）：去掉创建人 Admin 协作者并纳入同步核对（E3/E4，中）；禁止人员直接推送受控分支和自由打 Tag（E2/E5，中到大）；预接收钩子只放行 ODM 正式提交（E1，大）。
3. **确认数据权限默认策略和物料/供应商范围**（A5/A6，先决策再改，中）。
4. **确认后再做 AR/SR 门禁**（F2-F5，T10/T11/T12，中）。未确认前不要收窄，以免演示链走不通。
5. **补对象写操作矩阵**（A4，中到大），避免「能看见就能改」。

不建议在本轮或未确认前改默认可见范围、发版审批人或禁止团队成员使用工作区提交。

## 5. 验收路径（本轮只核查，无代码补丁）

1. 打开 `docs/cola_plm_doc/T14_权限及Git保护核查.md`，按表抽查代码位置。
2. 用非站点管理员、无 ODM 角色的账号登录：顶部应没有业务菜单，直接打开 `/odm/customers` 应被拒绝。
3. 给该账号分配一个只开通「客户库」的角色：只出现客户菜单；在已配置为团队可见的环境中，不能打开别人的客户详情和附件。
4. 产品版本团队成员尝试：网页工作区提交（现有正式路径）、原生 `git push` 到版本分支、网页/API 创建 Tag。后两项按当前代码应仍可能成功，这是本轮记录的风险，不是回归失败。
5. 把成员移出产品团队后同步：产品详情在失败时应显示错误和剩余风险，且不得显示「已同步」。另查该产品仓是否仍留有创建人协作者。
6. 角色问题按第 3 节 SQL 核验，不要只看列表上的空字段。

## 6. 待确认（只记录，不实施）

1. 「系统管理员」是否包括 ODM 角色 `system_admin`，该角色要不要进入 `/-/admin`。
2. 数据权限未配置时，默认全员可见还是拒绝。
3. 物料、供应商的团队/部门范围锚点。
4. 成本、价格档、正式发布是否只限 SR 或指定角色（原 T10-6、T11-1）。
5. 订单引用价格档是否还要产品团队权限（原 T12-7）。
6. 产品仓是否允许人员使用原生 Git/API；若不允许，服务账号和钩子怎么落地。
7. 同一产品多个版本是否必须在 Git 层隔离读取，还是接受整仓可读、只在业务层按版本团队控制。
8. 被移出团队的人能否继续看历史数据（详设 Q-11）。
