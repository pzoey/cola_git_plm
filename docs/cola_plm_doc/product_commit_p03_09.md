# P03-09：ODM Web 工程资料业务化 Commit 提交

**开发仓库：** https://github.com/pzoey/cola_git_plm  
**开发分支：** main  

## 一、开发目标

将 Gitea 原生 Web 文件操作及 Commit 能力改造为 ODM 产品工程资料管理功能。

用户不需要 Git 客户端，也不需要理解 Git Index、暂存区等技术概念。

用户在 ODM 产品工程工作台中完成：

1. 选择工程资料。
2. 上传、替换或删除文件。
3. 形成待提交工程资料清单。
4. 填写工程资料变更标题、原因及说明。
5. 确认提交。
6. 系统调用 Gitea 原生 Git 能力，一次性生成一个 Commit。

核心原则：

- 一次业务确认产生一个 Git Commit。
- 提交前不修改正式 Branch。
- 所有提交文件属于同一个产品及产品版本。
- Git Commit 是产品工程资产的版本凭证。
- 不重复实现 Git 文件存储、Tree、Commit、Push。

## 二、现有 Gitea 能力及复用方式

### 1. 临时文件存储

复用：

- `models/repo/upload.go`
- `repo_model.NewUpload()`
- `repo_model.GetUploadByUUID()`
- `repo_model.DeleteUploads()`

上传文件存入 Gitea 现有临时文件目录，取得 UUID。

不直接使用现有原生上传路由作为 ODM 业务接口，需要增加产品、用户和工作区校验。

特别注意：原生 Upload 模型只有 UUID、Name 等信息，不具备 ODM 工作区归属关系。必须由 ODM 工作区记录维护文件 UUID 与业务上下文的关联。

### 2. Git 文件提交

复用：

`services/repository/files/update.go`

核心方法：

`files_service.ChangeRepoFiles()`

核心参数：

`files_service.ChangeRepoFilesOptions`

其中：

- LastCommitID：提交基线。
- OldBranch：原分支。
- NewBranch：目标分支。
- Message：Commit Message。
- Files：本次全部文件操作。
- Author / Committer：提交人信息。

文件操作使用：

`files_service.ChangeRepoFile`

支持的操作包括：

- create
- update
- delete
- rename

本次优先实现新增、替换、删除。

一次提交将全部文件操作放入同一个 Files 数组，统一调用 ChangeRepoFiles。

不允许逐文件调用 ChangeRepoFiles。

### 3. 不复用的能力

不直接复用以下原生业务流程：

- `routers/web/repo/editor.go` 的 EditFilePost
- `routers/web/repo/editor.go` 的 DeleteFilePost
- `routers/web/repo/editor.go` 的 UploadFilePost

原因：这些入口每次操作都会立即产生 Commit，不符合 ODM 待提交工作区要求。

也不将 `TemporaryUploadRepository` 长期保留在多个 HTTP 请求之间。它是 Gitea 一次性文件提交过程使用的临时 Git 仓库，提交结束后自动清理。

## 三、整体业务流程

### 阶段 A：工程资料操作

用户进入：

`/odm/products/{id}`

在工程资料页签进行操作：

- 上传新文件。
- 替换已有文件。
- 删除已有文件。
- 新建文本文件。
- 编辑文本文件。

以上操作均不修改正式 Git Branch。

文件操作只写入 ODM 待提交工作区：

- 新增文件：保存上传文件及目标路径。
- 替换文件：保存新文件及原文件路径。
- 删除文件：记录删除意图，不实际删除 Git 文件。

### 阶段 B：待提交工作区

工作区展示用户已经选择的工程资料变更。

每条记录包括：

| 字段 | 说明 |
|---|---|
| 文件名称 | 文件名称 |
| 文件路径 | Git Tree 中的目标路径 |
| 操作类型 | 新增、替换、删除 |
| 文件大小 | 文件大小 |
| 操作时间 | 加入工作区时间 |
| 操作 | 移除待提交操作 |

用户可以移除某项待提交操作。

移除操作只清理临时文件和工作区记录，不修改 Git Branch。

本阶段所有待提交操作属于一个工作区。

用户确认后，工作区内全部操作作为一次 Commit 提交。

不需要额外提供 Git 暂存区、Stage、Unstage 等技术概念。

### 阶段 C：Commit Form

提供独立的 ODM 工程资料变更表单。

字段：

| 字段 | 必填 | 说明 |
|---|---|---|
| 变更标题 | 是 | 本次工程资料变更名称 |
| 变更原因 | 是 | 为什么需要修改 |
| 变更说明 | 否 | 具体修改内容 |
| 产品 | 自动 | 当前产品 |
| 产品版本 | 自动 | 当前版本 |
| Branch | 自动 | 当前版本关联 Branch |
| 待提交文件 | 自动 | 工作区内全部文件操作 |
| 提交人 | 自动 | 当前登录用户 |
| 提交时间 | 自动 | 系统时间 |

注意：

1. 不增加七种 LTC 跟进类型选择。
2. 不把 ODM 项目工作事项当成 Git 版本对象。
3. 当前阶段不实现项目、工作事项的数据库关联。
4. 变更原因允许用户描述本次工程资料修改的业务动机。

Commit Message 统一格式：

    变更标题

    变更原因：
    用户填写的原因

    变更说明：
    用户填写的说明

    产品版本：V1.2

产品名称、版本编号等信息由系统生成，不要求用户重复填写。

## 四、ODM 工作区数据模型

新增一个 ODM 工作区对象。

建议文件：

`models/odm/commit_workspace.go`

表名：

`odm_commit_workspace`

字段建议：

| 字段 | 类型 | 说明 |
|---|---|---|
| id | BIGINT | 主键 |
| workspace_uuid | VARCHAR | 工作区唯一标识 |
| product_id | BIGINT | 产品 ID |
| product_version_id | BIGINT | 产品版本 ID |
| repo_id | BIGINT | Repository ID |
| owner_user_id | BIGINT | 工作区创建人 |
| branch_name | VARCHAR | 目标 Branch |
| base_commit_id | VARCHAR | 创建工作区时的 Branch 最新 Commit |
| changes_json | TEXT | 待提交文件操作清单 |
| status | VARCHAR | open / committing |
| expires_at | DATETIME | 工作区过期时间 |
| created_at | DATETIME | 创建时间 |
| updated_at | DATETIME | 更新时间 |

约束：

- 每个用户、每个产品版本原则上只允许存在一个活动工作区。
- 工作区与产品、产品版本、Repository、Branch 必须一致。
- 工作区记录负责关联现有 Upload UUID。
- 不新增独立的工程文件二进制存储机制。
- 不新增 Commit 业务表。
- Git Commit 仍是正式历史记录的权威来源。

`changes_json` 示例：

    [
      {
        "path": "engineering/formula.xlsx",
        "operation": "create",
        "upload_uuid": "uuid",
        "base_blob_sha": "",
        "size": 102400
      },
      {
        "path": "engineering/specification.pdf",
        "operation": "update",
        "upload_uuid": "uuid",
        "base_blob_sha": "original_blob_sha",
        "size": 204800
      },
      {
        "path": "engineering/old-design.pdf",
        "operation": "delete",
        "upload_uuid": "",
        "base_blob_sha": "original_blob_sha",
        "size": 0
      }
    ]

文件清单只记录当前有效的待提交操作。

同一路径不允许存在相互冲突的重复操作。

如果新增文件尚未提交就被用户删除，应直接取消该待提交操作并清理临时上传文件。

## 五、Controller 与路由

新增：

`routers/web/odm/commit.go`

建议路由：

| HTTP | URL | 功能 |
|---|---|---|
| GET | `/odm/products/{id}/workspace` | 查看待提交工作区 |
| POST | `/odm/products/{id}/workspace/upload` | 上传待提交文件 |
| POST | `/odm/products/{id}/workspace/file` | 新建、替换、删除文件操作 |
| POST | `/odm/products/{id}/workspace/remove` | 移除待提交操作 |
| POST | `/odm/products/{id}/workspace/discard` | 放弃整个工作区 |
| GET | `/odm/products/{id}/commit` | 展示 Commit Form |
| POST | `/odm/products/{id}/commit` | 正式提交 |

路由注册在：

`routers/web/web.go`

统一使用登录校验、CSRF 防护和 ODM Controller 权限校验。

Controller 不直接操作 Git 对象。

## 六、Service 设计

新增：

`services/odm/commit_workspace.go`

负责：

1. 创建或读取用户工作区。
2. 上传文件登记。
3. 新增、替换、删除操作登记。
4. 待提交文件清单读取。
5. 移除单项操作。
6. 放弃工作区。
7. 工作区过期清理。
8. 工作区提交前校验。
9. 调用 Gitea 原生 ChangeRepoFiles。
10. 成功后清理临时文件及工作区。

### 正式提交步骤

1. 根据产品 ID 获取真实产品及 Repository。
2. 根据产品版本 ID 获取真实产品版本。
3. 校验版本确实属于当前产品。
4. 从产品版本读取 Branch，不接受客户端任意指定 Repository 或 Branch。
5. 校验当前用户具有 Repository Code Write 权限。
6. 校验 Branch 可写及分支保护规则。
7. 获取工作区并校验创建人。
8. 检查工作区 BaseCommitID 是否仍等于当前 Branch 最新 Commit。
9. 校验全部文件路径、操作类型和 Upload UUID。
10. 将全部操作转换成 `[]*files_service.ChangeRepoFile`。
11. 统一生成 Commit Message。
12. 调用一次 `files_service.ChangeRepoFiles()`。
13. 获取新 Commit SHA。
14. 清理已提交文件对应的 Upload 临时记录及文件。
15. 删除已完成的工作区记录。
16. 返回 ODM 产品工程工作台。

如果 Git 提交失败：

- 不删除工作区。
- 不删除临时文件。
- 保留用户填写的信息。
- 提示具体错误。

### 并发处理

工作区创建时保存 `base_commit_id`。

正式提交时重新读取 Branch 最新 Commit。

如果与基线不同：

- 阻止提交。
- 保留待提交文件。
- 提示用户 Branch 已更新，需要重新确认资料变更。

本阶段不自动 Rebase，不允许 Force Push。

同一个工作区正式提交时必须防止重复提交。

## 七、前端页面

新增：

`templates/odm/commit_workspace.tmpl`

修改：

`templates/odm/product_detail.tmpl`

工程资料区域增加：

- 上传文件
- 新建文件
- 替换文件
- 删除文件
- 待提交资料入口
- 提交工程资料变更入口

待提交页面分为两个区域：

**A. 待提交资料清单**

展示本次操作涉及的所有文件，支持移除单项操作。

**B. 变更描述**

填写标题、原因、说明。

底部显示：

- 当前产品。
- 当前版本。
- 当前 Branch。
- 待提交文件数量。
- 提交按钮。

提交前提供确认界面，明确告诉用户：本次将把所有待提交文件操作一次性提交到当前产品版本。

界面使用 Gitea 现有 UI 风格，不改造 Gitea 原生 Repository 页面。

## 八、安全与数据一致性

必须落实：

1. 禁止客户端自行传入并决定 Repository ID。
2. 禁止跨产品访问工作区。
3. 禁止跨用户操作工作区。
4. 禁止通过路径穿越访问其他目录。
5. 使用 Gitea `CleanGitTreePath` 等现有路径校验能力。
6. 上传文件必须执行文件大小及类型校验。
7. Upload UUID 必须属于当前工作区的变更清单。
8. 删除操作必须由用户明确发起。
9. 工作区文件不进入正式 Git Branch。
10. 正式提交必须验证 Branch 基线。
11. 不允许绕过 Gitea 分支保护及权限控制。
12. 取消、过期、提交成功后清理临时文件。

## 九、开发文件清单

| 文件 | 操作 |
|---|---|
| `models/odm/commit_workspace.go` | 新增 |
| `services/odm/commit_workspace.go` | 新增 |
| `routers/web/odm/commit.go` | 新增 |
| `routers/web/web.go` | 修改，注册路由 |
| `templates/odm/commit_workspace.tmpl` | 新增 |
| `templates/odm/product_detail.tmpl` | 修改，增加工作区及提交入口 |
| `modelmigration/` | 新增必要数据库迁移 |
| `templates/odm/product_detail_p03.md` | 更新本任务实现及状态 |

不修改：

- `routers/web/repo/editor.go`
- `templates/repo/*`
- Gitea 原生 Commit 实现
- P01 产品属性体系
- P02 产品创建流程

## 十、验收标准

| 测试 | 预期结果 |
|---|---|
| 上传文件 | 文件进入待提交工作区 |
| 上传后刷新页面 | 待提交记录仍然存在 |
| 替换已有文件 | 正式 Branch 不发生变化 |
| 删除已有文件 | 正式 Branch 不发生变化 |
| 移除待提交操作 | 原正式文件保持不变 |
| 多文件提交 | 只产生一个 Git Commit |
| Commit Message | 正确保存标题、原因、说明 |
| 提交人 | 正确对应当前登录用户 |
| 提交后 | Branch 指向新的 Commit |
| 历史查看 | 可以看到完整提交记录 |
| 提交失败 | 工作区及临时文件保留 |
| Branch 已更新 | 阻止过期工作区提交 |
| 无权限用户 | 不能上传、修改或提交 |
| 跨产品访问 | 不能操作其他产品工作区 |
| 放弃工作区 | 清理临时文件，不修改 Git 历史 |

## 十一、本次明确不做

1. 不开发 Git 客户端。
2. 不开发 Git Diff 作为核心业务功能。
3. 不把七种 LTC 跟进类型加入 Commit Form。
4. 不开发 ODM 项目及工作事项。
5. 不开发 ODM 订单。
6. 不开发 BOM 业务维护。
7. 不开发 Tag / Release。
8. 不新增 Commit 业务记录表。
9. 不改造 Gitea 原生 Web Commit 行为。

以上均不属于本任务。

## 十二、开发执行顺序

请按以下顺序实施：

**P03-09A：工作区数据层**

完成工作区 Model、迁移、临时文件关联和 Service 基础操作。

**P03-09B：文件操作**

完成上传、新建、替换、删除、移除待提交操作及工作区页面。

**P03-09C：Commit Form**

完成变更标题、原因、说明及提交确认。

**P03-09D：Git Commit 接入**

调用 ChangeRepoFiles，一次提交所有操作，处理并发及清理。

**P03-09E：完整验收**

完成以上验收表中的功能测试。

每阶段更新开发任务文档，记录实际完成状态。

未经用户确认，不标记为已验收，不提交或合并 GitHub 代码。

**最终交付目标：用户完全通过 ODM Web 工作台管理产品工程资料，不需要直接进入 Gitea 原生仓库页面，也不需要使用 Git 客户端，即可完成完整的工程资料变更与版本沉淀。**