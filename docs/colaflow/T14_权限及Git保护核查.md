# T14 权限及 Git 保护核查

日期：2026-11-28。对照 PRD §5、§10、§11.3、§16.7-§16.8、§24.5，详设 §8、§9.3，以及当时 `main`（`64ebd54`）源码先做核查。同日后续按 Tom 选定范围实施：网页角色授权写入和产品仓写旁路已收口（提交 `6c7adaa`，基于 `f236bfd`），无新迁移。不把对象权限改造成完整矩阵，不改发版或成本的角色门禁。多版本共仓的读取隔离本轮只记录。

先核过 T13 的 8 个待确认：已完整写入清单 T13、PRD §24.5「T13 实施后待确认」、详设 §24.5 同名小节，无需补写。

结论摘要：核查当时符合 16 条，偏差 8 条，缺口 14 条。随后已收口网页角色写入（E 之外的清单 bug）以及 E2、E3、E4、E5 和 E1 中的预接收直推/打 Tag 路径。剩余：E6 仓库 API 与 Token、多版本共仓读取隔离、组织 Owners 的隐式管理/读取、钩子被替换时的失效风险。最大风险已从「团队成员可直推版本分支」降为上述剩余项。

工作量口径：小（约 0.5-1 天）、中（约 2-4 天）、大（约 1-2 周或需先做业务决策）。

## 1. 现行实现概要

- 身份仍是 Gitea 账号。ODM 角色（`odm_role` / `odm_user_role`）只决定菜单；业务数据范围由「数据权限配置」和 `DataScopeCond`（`services/odm/data_scope.go`）决定；项目团队、产品版本团队、客户团队互相独立。
- 页面级：`MenuNavigation`（`routers/web/odm/menu_nav.go:28`）既生成导航，也拒绝没有授权的 URL。管理后台 `/-/admin`、`/-/admin/odm` 另外要求 Gitea 站点管理员（`adminReq`，`routers/web/web.go:1048`、`:1204`）。
- 产品工程：`ProductTeam` 是业务权威，同步为系统组织下的 Gitea Team（`odm-pt-{id}`，仓库级写权限用于读取和工作区提交的官方推送）。受控分支推送白名单为空，人员不能直推；官方写入带 `GITEA_ODM_OFFICIAL_WRITE`。项目团队变化不同步仓库。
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
| C3 | 分支保护不能被说成完整的分支读取隔离；白名单承诺必须与底层 Git 可读范围一致 | 写：受控分支和通配规则改为空白名单，预接收钩子拒绝非官方推送（`6c7adaa`）。读始终是整仓 | 读隔离仍是缺口；写路径已收口 | 多版本共仓读取隔离本轮不做。若必须读隔离，属于大改。 |

### 2.4 团队同步与撤权失败保护

| 编号 | 要求 | 代码位置 | 结论 | 建议修法与工作量 |
| --- | --- | --- | --- | --- |
| D1 | ProductTeam 为权威；同步有目标成员修订/哈希、状态、错误和重试；旧任务不得覆盖新成员集 | `RefreshProductTeamSyncTarget`、`MarkProductTeamSyncSucceeded`（`models/odm/product_team.go:205`，修订号不匹配则拒绝）、`SyncProductTeam`（`product_team_sync.go:35`） | 符合 | - |
| D2 | 撤权失败不得显示同步成功，并明确剩余风险；可重试 | 撤销失败会让整次同步失败并记 `error`。产品详情显示失败原因、剩余风险和「重新同步」。`6c7adaa` 起同步还会撤多余协作者和「包含全部仓库」的团队 | 符合 | 已有产品仓需重新同步后才会清掉旧协作者。 |
| D3 | 项目团队变化不触发仓库权限同步 | 只有产品团队同步 | 符合 | - |

### 2.5 原生 Git、API、Tag 绕过（关键风险）

| 编号 | 要求 | 代码位置 | 结论 | 建议修法与工作量 |
| --- | --- | --- | --- | --- |
| E1 | 禁止通过原生 Git/API/页面绕过工作区、审批和版本权限 | `HookPreReceive` 对产品仓拒绝非官方写入（`6c7adaa`）。工作区提交和从发布创建分支带官方标记。Git HTTP 仍先走 Gitea 鉴权，但推送会被钩子拒绝。网页/API 打 Tag 受空白名单 Tag 保护约束；发版过程直接 `CreateAnnotatedTag`，不走人员白名单 | 直推和打 Tag 已收口；E6 的仓库 API 仍有剩余 | 剩余：不经 receive-pack 的仓库 API、钩子被替换、组织 Owners 隐式权限。 |
| E2 | 版本分支的推送白名单不能等于「可以直接推正式分支」 | `syncProductBranchProtection` 改为空白名单（`CanPush=true`，`EnableWhitelist=true`，团队不进白名单），另加通配规则 `*` | 已收口 | 已有产品仓需重新同步后白名单才会被清空。 |
| E3 | 仓库协作者不得在退出产品团队后仍保留权限 | 创建、派生和团队同步都会撤掉全部仓库协作者（`HardenProductRepositoryAccess`） | 已收口 | 已有产品仓需重新同步。 |
| E4 | 组织 Owners 等「包含全部仓库」的团队不得自动获得新产品仓 | 创建后和同步时移出未映射的团队，包括 `IncludesAllRepositories` 的 Owners。只保留该产品已映射的 `odm-pt-*` 团队 | 已收口（读取/管理界面仍可能受组织 Owners 隐式权限影响） | 钩子仍拒绝 Owners 的非官方 `git push`。 |
| E5 | 正式发布 Tag 只能由发版过程创建，失败可恢复、不另打第二枚不同 Tag | 产品仓同步通配 Tag 保护（空白名单）。`git push --tags`、网页和 API 的 `CreateNewTag` 会受保护拦截。`ApproveProductRelease` 仍直接打附注 Tag，失败可按原逻辑重试 | 已收口 | 发版路径不经过人员 Tag 白名单，这是有意的。 |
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

若 `role_id` 有值但 `r.code` 为空，是脏数据或写错 ID；若 `code = 'system_admin'` 仍无业务菜单，再查 `odm_menu_resource` 是否已同步（`registered=1 AND enabled=1`），以及该用户是不是被 `MustChangePassword` 挡住导航（`templates/base/head_navbar.tmpl:10`）。Tom 后来确认当时用手写 SQL 授权就可以了，网页提示成功但很可能没有写入。根因是 `FormStrings` 在 urlencoded 表单上把已解析的 `role_ids` 丢掉，分配保存变成清空角色却仍提示成功；已在 `6c7adaa` 修复。写入失败时页面仍提示失败原因；清空全部勾选会明确提示已清空。

## 4. 建议修复顺序

1. 角色分配写入和产品仓写旁路已在 `6c7adaa` 实施，待环境验收。
2. **确认数据权限默认策略和物料/供应商范围**（A5/A6，先决策再改，中）。
3. **确认后再做 AR/SR 门禁**（F2-F5，T10/T11/T12，中）。未确认前不要收窄，以免演示链走不通。
4. **补对象写操作矩阵**（A4，中到大），避免「能看见就能改」。
5. 若需要，再处理 E6 仓库 API / Token，以及多版本共仓读取隔离。

不建议在未确认前改默认可见范围或发版审批人。

## 5. 验收路径

1. 重新编译并重启后再验。
2. 用网页给测试账号分配已启用角色并保存，查 `odm_user_role` 应有正确行；失败时页面提示原因；清空勾选应提示已清空。
3. 用非站点管理员、无 ODM 角色的账号登录：顶部应没有业务菜单，直接打开 `/odm/customers` 应被拒绝。
4. 新建产品后，仓库不应再有创建人 Admin 协作者，也不应挂上 Owners 等「包含全部仓库」的团队；受控分支推送白名单应为空。
5. 产品版本团队成员：网页工作区正式提交应成功；原生 `git push` 到版本分支、网页或 API 创建 Tag 应被拒绝；发版审批打 Tag 应成功。
6. 已有产品在「重新同步」或 `gitea doctor check --run odm-sync-product-teams --fix` 后再核对协作者、团队、保护和钩子。
7. 把成员移出产品团队后同步：产品详情在失败时应显示错误和剩余风险，且不得显示「已同步」。

## 6. 待确认（只记录，不实施）

1. 「系统管理员」是否包括 ODM 角色 `system_admin`，该角色要不要进入 `/-/admin`。
2. 数据权限未配置时，默认全员可见还是拒绝。
3. 物料、供应商的团队/部门范围锚点。
4. 成本、价格档、正式发布是否只限 SR 或指定角色（原 T10-6、T11-1）。
5. 订单引用价格档是否还要产品团队权限（原 T12-7）。
6. 产品仓人员直推本轮已按「不允许」收口（官方写入走工作区和发版，不另引入服务账号）。若以后要保留受控例外，再单独立项。仓库 API / Token（E6）仍待处理。
7. 同一产品多个版本是否必须在 Git 层隔离读取，还是接受整仓可读、只在业务层按版本团队控制。本轮不实施读取隔离。
8. 被移出团队的人能否继续看历史数据（详设 Q-11）。

## 7. 2026-11-28 收口实施（提交 `6c7adaa`）

- 网页角色授权：`FormStrings` 在普通 urlencoded 表单上丢弃已解析的多值字段，角色分配保存变成清空却提示成功。已修复；空提交改为明确提示已清空。
- 产品仓：创建、派生和团队同步调用 `HardenProductRepositoryAccess`，撤掉协作者和未映射团队（含 `IncludesAllRepositories`），加上通配 Tag 保护和空白名单的通配/版本分支保护。
- 预接收钩子：产品仓拒绝未带官方标记的引用更新。工作区 `ChangeRepoFiles` 和从发布创建分支使用 `ContextWithOfficialGitWrite`。
- 无新迁移。已有产品仓需重新同步后生效。
- 剩余风险：组织 Owners 隐式读取/管理界面权限；钩子被替换则直推保护失效；E6 仓库 API / Token；多版本共仓读取隔离未做。
