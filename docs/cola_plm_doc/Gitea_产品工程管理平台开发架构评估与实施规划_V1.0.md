# Gitea 产品工程管理平台开发架构评估与实施规划 V1.0

> 评估日期：2026-11-12（北京时间）  
> 状态：架构评审稿，等待委托方审核；不是开工授权。  
> 需求基线：资料夹「Gitea产品化改造」中的《AI原生产品工程协作与资产管理平台_PRD_V1.3.md》（原V1.3为384行、38,381字节；本次已同步CSV及Commit日志决策修订）和《Gitea架构评估_Codex任务指令_V1.0.md》（70行、8,230字节），已读取全文。采用文件夹内版本，未混用根目录同名副本。  
> 源码基线：[pzoey/gitea main](https://github.com/pzoey/gitea)，锁定 Commit [9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b](https://github.com/pzoey/gitea/commit/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b)。下文源码链接全部固定到此 Commit。  
> 方法：通过GitHub只读读取源码、目录与仓库元数据，静态追踪关键调用。未构建、未运行实例、未连接数据库、未访问部署服务器；未修改源码、创建表、提交Commit/PR、合并或部署。报告中的接口、目录、表结构为设计建议，不是已实现能力。

## 1. 评估摘要

**结论：技术上可行，推荐“Gitea同进程Go业务扩展层＋原生协作资产能力＋少量明确接线补丁”。有条件建议沿本Fork推进，但先批准范围、冻结开发基线和解决本报告第10节决策，再分批开工。**

这不是仅替换名称和皮肤即可交付的项目。原生Git、PR、Issue、Project、Release承担底层权威；企业物料、单层组成编辑、SOP向导、项目业务关系、看板、员工通知和Commit证据属于新增业务。不要重做PLM/ERP，也不要为了扩展做一套通用插件框架。

主要判断：

1. **产品=Repository成立，项目≠Repository。** 当前源码确有组织级Project和跨本组织仓库的Issue关联。建议每个业务项目关联一个组织Project，项目事项保存在指定的已有产品库或少量组织协作库；不能给每个项目强建产品仓库。
2. **无需改变原生核心表语义。** 业务记录以稳定原生ID关联，Git组成文件是版本权威。新增业务迁移序列独立，避免与上游迁移编号争用。
3. **扩展不是运行时插件。** 已验证路由、启动、模板和Notifier接入点；这些需要重新编译和少量原生文件接线。本次未发现足以证明“所有需求均可动态安装”的依据。
4. **原生钉钉Webhook不能代替员工工作通知。** 原生已有DingTalk转换器，可借鉴消息链接，但MSG要求企业应用凭证、员工绑定、持久化投递和失败治理，需独立适配器。
5. **Commit附件必须新增。** 原附件模型没有Commit关联，未关联文件原下载仅上传者可读。推荐业务文件元数据和存储命名空间，不借用未关联Attachment冒充Commit证据。
6. **V3只预留服务边界。** 不实现AI会话、模型调用、检索库或MCP；未来AI仍调用同一权限、Schema、草案和PR服务。

### 1.1 五项最关键风险

| 风险 | 影响 | 推荐控制 |
|---|---|---|
| 当前main属于持续演进代码，工具链与旧版差异大 | 上游同步、依赖和构建成本不确定 | 锁定本SHA；开发前核验可构建基线；不追随main每日变动 |
| 私有项目、产品、附件和看板权限不一致 | 客户/配方/统计信息泄露 | 仓库单元权限过滤；项目元数据也有访问策略；客户保密用独立库 |
| Git、数据库、附件、通知不能一次原子提交 | 重复事项、半建项目、漏通知、悬空文件 | 分步操作账本、幂等键、恢复任务、持久化outbox与补偿 |
| CSV或原生入口绕过业务校验/发布政策 | 正式组成错误、假审批闭环 | 所有业务写入受控；required status按准确SHA校验；正式发布策略覆盖原生入口 |
| 过程证据和正式工程资产混用 | Git膨胀、历史失真、证据误删 | 存储分层、Commit SHA关联、保留策略、备份三方一致性 |

### 1.2 范围与规模

共规划 **44项开发任务**：P0 30项、P1 7项、P2 7项。V1 28项（其中26项P0、2项P1），V2 10项，V3 6项。全量粗估129–224人日；V1含P1为75–132人日，V1 P0单独为72–126人日。估算包含模块实现和局部验证，综合安全/端到端/恢复任务另列，不将AI生成代码速度当验收通过速度。

**优先级按当前实施路线统一排序**：V3目前全部P2，矩阵仍保留PRD中“V3版本内P0/P1/P2”。这不改变PRD，也不表示可以把V3混进V1。

PRD V1.3把看板、SOP和钉钉可靠性追加为必交付，完整V1已超过“几天换皮演示”的体量。可以分里程碑演示，但缺少P0不得标记V1完整验收。

## 2. 源码现状、基线及证据

### 2.1 实际源码现状

仓库元数据确认fork=true，parent/source均为go-gitea/gitea，默认分支main。**尚未执行与上游的全量差异比较**，故不声称此Fork零自定义改动或与上游完全一致。

本SHA提交说明为“test: add e2e tests for comments, file tree, actions and branch protection (#40313)”。版本号不是从旧版文档套用：Makefile通过VERSION、构建环境或git describe注入main.Version；本次未读取完整tag历史/构建产物，**无法给出精确发布版号，不把它称作某个稳定发行版**。modelmigration已包含v28/v29目录，是代码布局事实，不等于运行版本已确认。

后端Go单体，模块gitea.dev；HTTP路由使用现有web/Chi体系，持久化XORM，服务分层在models/modules/services/routers。前端是Go模板加局部Vue/TypeScript组件，Vite打包，含Tailwind及既有界面资产；不是独立Vue Router后台。构建管理沿Makefile与pnpm-lock.yaml。源码LICENSE为MIT文本，交付须保留许可和第三方声明；不将改品牌等同于取得商标权，本评估不作法律审查。

### 2.2 证据索引

“事实”指下列源码结构/符号已读取；“建议”指在其上设计的功能，尚未运行验证。矩阵引用E编号即可定位固定SHA文件。

| 编号 | 能力 | 源码依据 | 已验证符号或结构 | 复用判断与边界 |
|---|---|---|---|---|
| E01 | 基线与工具链 | [go.mod](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/go.mod) | module gitea.dev；go 1.27；toolchain go1.27.4；XORM、Chi、YAML依赖 | 版本依赖事实；不据此推断已安装编译器 |
| E02 | 前端与验证 | [package.json](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/package.json) | Node >=22.18.0，pnpm >=12.17.0；packageManager 12.17.0；Vue3/TS/Vite/Tailwind/Vitest/Playwright | 沿用现有前端，不引入React/新SPA |
| E03 | Web路由与渲染 | [routers/web/web.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/routers/web/web.go) | Routes/registerWebRoutes；组织/仓库Project路由；RequireUnitReader/Writer；attachments路由 | 新增业务路由需编译接线，不能仅靠模板实现后端 |
| E04 | 迁移 | [modelmigration/migrations.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/modelmigration/migrations.go) | Version、prepareMigrationTasks、Migrate；迁移编号属上游连续序列 | 业务迁移另立版本表，接入启动；不是原生插件机制 |
| E05 | 建库 | [services/repository/create.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/services/repository/create.go) | CreateRepositoryDirectly、CreateRepoOptions、initRepository | 建库可复用；产品元信息/CSV/业务表/失败恢复仍需扩展 |
| E06 | Git文件变更 | [services/repository/files/update.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/services/repository/files/update.go) | ChangeRepoFiles、ChangeRepoFilesOptions.LastCommitID、handleCheckErrors、VerifyBranchProtection | 复用批量文件提交；LastCommitID不是严格整分支CAS承诺 |
| E07 | 分支 | [services/repository/branch.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/services/repository/branch.go) | CreateNewBranchFromCommit、UpdateBranch(expectedOldCommitID)、CanDeleteBranch | 基线SHA建分支可复用；负责人/状态另存 |
| E08 | 事项 | [models/issues/issue.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/models/issues/issue.go) | Issue.ID、RepoID、Index、IsPull、DeadlineUnix；GetIssueByID/GetIssueByIndex | 内部ID与仓库编号不同；统计区分PR/Issue |
| E09 | 权限 | [models/perm/access/repo_permission.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/models/perm/access/repo_permission.go) | Permission.CanRead/CanWrite/CanReadIssuesOrPulls；GetDoerRepoPermission | 必须按单元鉴权；不能仅检查access表或组织成员 |
| E10 | 分支保护 | [models/git/protected_branch.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/models/git/protected_branch.go) | ProtectedBranchConfig：RequiredApprovals、CanPush、CanForcePush、EnableStatusCheck、BlockAdminMergeOverride等 | 写/合并保护可复用；没有分支客户读取隔离保证 |
| E11 | PR合并 | [services/pull/merge.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/services/pull/merge.go) | Merge(expectedHeadCommitID)、IsUserAllowedToMerge、CheckPullBranchProtections、MarkAsMerged | 许可判断与审批满足检查是两步；不可只调用一个可合并布尔值 |
| E12 | 正式版本 | [models/repo/release.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/models/repo/release.go) | Release、GetLatestRelease、GetLatestReleaseByRepoID、CanBeLatest、FindTagsByCommitIDs | 复用发布记录；业务需定义草稿/预发布/客户版本与冻结SHA |
| E13 | 原生附件实体 | [models/repo/attachment.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/models/repo/attachment.go) | Attachment只有RepoID/IssueID/CommentID/ReleaseID；IsLinked检查三种业务对象 | 不是独立Commit附件；不能只加关联表就默认原下载接口可读 |
| E14 | 附件服务与鉴权 | [routers/web/repo/attachment.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/routers/web/repo/attachment.go) | ServeAttachment：未关联仅上传者；关联按单元权限；草稿发布检查；鉴权后可签名跳转 | 自建文件需要自建鉴权入口；UUID不是访问许可 |
| E15 | Projects | [models/project/project.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/models/project/project.go) | TypeOrganization/TypeRepository；Project.OwnerID/RepoID；NewProject；CanBeAccessedByOwnerRepo | 组织Project允许本组织仓库事项；不是任意跨企业Project |
| E16 | 原生导航插入点 | [templates/repo/header.tmpl](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/templates/repo/header.tmpl) | Code/Issues/PR/Projects/Release按Permission渲染 | 加业务页签宜局部模板接线；整模板覆盖升级风险高 |
| E17 | Issue与Project关联 | [models/issues/issue_project.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/models/issues/issue_project.go) | IssueAssignOrRemoveProject、ProjectIDs；校验CanBeAccessedByOwnerRepo | 原生一事项可入多个Project；业务主要项目规则需另定 |
| E18 | 事项服务和事件触发 | [services/issue/issue.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/services/issue/issue.go) | NewIssue接受Permission/projectIDs/assignees；调用notify；DeleteIssue删除原附件记录与路径 | 必须复用服务而非直接插Issue表；物理删除可能删除原证据 |
| E19 | 通知接口 | [services/notify/notifier.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/services/notify/notifier.go) | IssueChangeAssignee、IssueChangeStatus、PullRequestReviewRequest、PullRequestReview、MergePullRequest等 | 有真实事件扩展接口；不等同持久化事务事件总线 |
| E20 | 原生钉钉Webhook | [services/webhook/dingtalk.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/services/webhook/dingtalk.go) | dingtalkConvertor、newDingtalkRequest、RegisterWebhookRequester；actionCard | 这是Webhook消息转换，不是corp/agent员工定向通知实现 |

补充已读依据（同一SHA）：

- [services/notify/notify.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/services/notify/notify.go)：RegisterNotifier和分发函数；[null.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/services/notify/null.go)：可嵌入NullNotifier，只覆盖关注事件。
- [routers/init.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/routers/init.go)：InitWebInstalled顺序，storage.Init、DB初始化、models.Init和各service.Init；业务迁移/worker必须在数据库就绪后启动。
- [services/projects/issue.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/services/projects/issue.go)：AddIssueToColumn、LoadIssuesFromProject、LoadIssueNumbersForProject；组织项目统计通过IssuesOptions.Doer/Owner过滤，不能照抄无权限Count。
- [models/project/issue.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/models/project/issue.go)：ProjectIssue含ProjectID/IssueID/列/排序，原生已支持一Issue多个项目。
- [routers/web/org/projects.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/routers/web/org/projects.go)：canWriteProjects、NewProjectPost、ViewProject；组织Project写权限与Projects单元有关，不等同于任何成员皆可写。
- [services/attachment/attachment.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/services/attachment/attachment.go)：UploadAttachmentForIssue/Release、NewAttachment、上传大小和类型校验；NewAttachment显式“不验证”，不可裸调当安全上传入口。
- [modules/storage/storage.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/modules/storage/storage.go)：ObjectStorage、NewStorage、Save/Open/Copy和Attachments/LFS等实例；可复用存储抽象，不等于自动覆盖新增业务文件的备份。
- [services/pull/review.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/services/pull/review.go)：SubmitReview、CreateCodeComment接收附件并触发PullRequestReview；PR证据可复用评论/审核附件。
- [services/issue/assignee.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/services/issue/assignee.go)：ToggleAssigneeWithNotify/UpdateAssignees通知触发。
- [routers/web/repo/release.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/routers/web/repo/release.go)：NewReleasePost、EditReleasePost、DeleteTag；原生发布/删Tag入口必须纳入业务政策测试。
- [modules/templates/base.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/modules/templates/base.go)：CustomPath/templates覆盖层；[modules/translation/translation.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/modules/translation/translation.go)：JSON语言加载，不能使用旧版INI语言文件方案。
- [AGENTS.md](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/AGENTS.md)、[docs/guidelines-backend.md](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/docs/guidelines-backend.md)、[docs/guidelines-frontend.md](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/docs/guidelines-frontend.md)、[docs/development.md](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/docs/development.md)、[docs/testing.md](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/docs/testing.md)：开发约束、模板与Vue取舍、迁移和测试。开发前还须按实际触及领域阅读其余适用文档。

### 2.3 已核实API复用范围

[routers/api/v1/api.go](https://github.com/pzoey/gitea/blob/9f93e8d808e5a1aa9935f4a7dce6d11101f3e15b/routers/api/v1/api.go)实际注册有仓库branches、branch_protections、releases、pulls及reviews、contents、contents-ext、file-contents、issues、projects，以及组织级projects。可据此复用相应能力。**不能据路由存在就认定参数/权限满足全部业务规则**：本报告主要以内部分层服务为实施路线，编码前应对目标handler的请求结构、权限中间件和副作用再做任务级核验；不臆造外部API批量项目事务。

原生Issue模板与业务SOP不同。当前具备原生Issue机制，但本次未逐一验证所有模板格式、项目workflow自动化行为、文档预览格式和索引器搜索能力；这些在对应任务作为专项核验，不能按“天然开箱即用”估算为零开发。

## 3. 推荐总体架构

### 3.1 模块与部署边界

推荐保留一个Gitea进程，数据库支持范围跟随本工程采用的Gitea版本，不锁定某一种数据库；新增Go业务包、业务模板和局部Vue组件。V1不引入Java、微服务、额外Redis、Kafka、向量数据库或独立前端工程。

| 层 | 保留/新增 | 职责 |
|---|---|---|
| 原生资产与协作 | 保留 | Repository、Git、Issue、Project、PR、Review、Release、组织/团队与单元权限 |
| 业务应用层 | 新增services/biz等隔离目录，最终路径需符合仓库约定 | 产品、物料、组成、研发方案、固定SOP启动、项目关联、看板、待办 |
| 适配层 | 新增小型接口封装 | RepoGateway、IssueGateway、ProjectGateway、PRGateway、ReleaseGateway、FileStore、NotifierAdapter；只封装实际调用，不造通用框架 |
| 持久层 | 新增models/biz概念包与biz_表 | 主数据、关系、不可重建操作记录；不复制原生权威字段 |
| 界面 | 新增templates/biz、web_src业务组件 | 业务路由、产品视图、向导和看板；PR/Commit少量入口复用原生详情 |
| 异步任务 | 进程内worker+持久化任务表 | 通知投递、索引、操作恢复；重启不丢已落库任务 |
| V3预留 | 仅接口边界 | 授权上下文、结构化建议、草案服务、审计来源；本轮不写AI实现 |

```mermaid
flowchart TD
  U["业务页面 / 原生详情入口"] --> B["业务服务与统一权限"]
  B --> G["Gitea服务：Git / Issue / Project / PR"]
  B --> D["业务表与操作账本"]
  B --> F["业务文件存储"]
  G --> N["Notifier适配与补偿"]
  N --> O["持久化投递任务"]
  O --> K["钉钉企业应用"]
```

这里只表示建议边界，图中“补偿”是新增设计，原生Notifier不是可靠事务总线。独立sidecar可减少同进程改动，但需重复解决登录会话、API授权、跨系统一致性和UI整合；当前规模优先同进程，外部消息服务不作为前置。

### 3.2 权威数据与身份

- 企业是Organization的业务空间；产品必须显式注册为biz_product，不把所有仓库、协作库、模板库都计成产品。
- Repository.ID是产品关联键，组织ID是企业键；名称可改，不以owner/repo字符串作主键。
- Issue.ID是全局内部键，Index只是仓库内编号。PR同时有自身内部ID与关联IssueID，关系字段明确类型，不能混用编号。
- 物料库以企业内不可复用的稳定编码为业务引用，建议代码不可直接改名；需要纠错走别名/迁移。停用保留历史。
- bom.csv为Commit对应组成和历史快照权威；product.yaml只保存产品元信息与bomSchemaVersion，不保存组成项。数据库只缓存当前产品展示字段和可重建usage索引，不建可独立编辑的数据库BOM。
- 产品编码/名称若同时出现在业务表与product.yaml：业务表负责当前目录标识，product.yaml字段是版本快照；页面明确“当前产品名”与“该版名称”，不能相互静默覆盖。
- Branch是移动指针；正式版本保存Tag/Release和解析后的Commit SHA。历史读取使用SHA；Tag意外移动应报警，不重写过去发布记录。
- 过程附件是外部可变业务记录，绑定Commit不使文件参与Git版本管理；保留文件校验和、上传时间和删除审计，避免声称为不可篡改证据链。

### 3.3 项目权限与事项承载

组织Project适合跨产品协作，但其可见性不必然等同于项目客户保密。推荐V1同一项目采用统一团队访问域，明确project.anchor_repo_id作为项目详情与非产品事项的权限锚点；**继承原生该仓库Projects/Issues单元权限，不新建RBAC**。项目标题、客户名、总事项数也不得向不具备该项目访问权的人展示。各产品/工单链接仍逐条校验对应仓库单元权限。

无产品的新产品项目可先在组织协作库承载事项，后续创建产品并关联。协作库不是产品；敏感客户不得共用向其他客户开放的协作库。原生Project页面自身也可能展示标题/描述，故业务详情保密不能只依赖业务路由；V1避免在可广泛访问的原生Project元数据写入敏感客户信息。若必须对Project本身做更细ACL，先独立评估，不承诺原生组织Project自动满足。

一事项可在原生多个看板展示，biz_issue_ext.project_id表示唯一主要业务项目。V1主要项目内统计以distinct Issue.ID计数；若未来允许一个事项属于多个业务项目，应改为显式关系，而不是让一个外键代表多项目。

### 3.4 Git组成写入与门禁

1. 先按当前用户检查企业、仓库Code权限，再校验目标是允许写入的工作分支，拒绝Tag和受保护正式分支。
2. 读取准确head SHA与bom.csv blob，校验固定CSV列、稳定line_id、物料编码、单位、精确十进制数量及大小/行数限制；拒绝重复表头、重复line_id、字段CR/LF和本期重复物料编码。CSV标准转义，不以手工split逗号解析。
3. 保留历史物料名称/规格/单位快照，不把停用历史物料自动替换为新物料。新行不得选择停用项；旧行是否可原样保留按第10节政策处理。
4. 提交必须传expected head及文件blob条件。**E06的LastCommitID可容忍“分支变了但目标文件未变”**，并非整分支严格CAS；业务层需要严格基线检查、串行化或可靠ref比较，并验证最终push竞态，不只做一次读前检查。禁止ForcePush覆盖。
5. 表格与CSV原文视图经过同一解析/校验/序列化服务。对未知字段应保留或明确阻止编辑，不默默删除。Schema版本迁移产生正常工作分支提交，不重写历史。
6. 复用PR审核/合并及expectedHeadCommitID；required status以准确PR head SHA记录。普通编辑器、API、Git推送同样可能改CSV，业务页面校验不能替代合并门禁。
7. 原生status检查可复用，但异步校验必须先进入pending状态，PR head变化使旧结果失效；校验该SHA的组成及最新适用基线。若必须保证所有原生合并入口同步校验，可能需要有限修改CheckPullBranchProtections或其调用链，见第7节，不宣称“注册Notifier即可严格阻止”。
8. Release业务服务在发布前按最终SHA再次校验。发布不自动发生于每次合并，正式Tag禁止普通用户移动/删除。原生Release编辑/删Tag入口若仍开放，必须通过权限策略或有限门禁接线覆盖。

### 3.4.1 CSV规范与Commit文字日志（已确认设计）

- 文件分工：`product.yaml`保存产品元信息与BOM Schema版本；`bom.csv`保存单层组成。一项一行、稳定line_id、固定列序、UTF-8无BOM、LF和末尾换行、精确数量规范化；字段禁止CR/LF，逗号和引号使用标准CSV转义。
- 行标识在替换物料和修改数量时保留；新行生成不复用ID，按稳定line_id输出；页面排序不重写存储顺序。结构化Diff以line_id匹配，不能仅凭物料编码识别行身份。
- 保存流程：授权读取基线→解析/校验→生成最终CSV→与基线计算语义差异→自动生成摘要→附用户变更原因→预览→以同一基线受控提交。
- 新增/删除/替换、数量/单位/规格/备注变化均被摘要覆盖。用户填写“为什么改”，系统只生成“改了什么”；默认确定性算法，不引入AI。
- 日志写入`ChangeRepoFilesOptions.Message`（E06已验证存在此字段），数据和说明由同一个Commit保存。E06证明原生可接受Message，**不代表原生已有CSV摘要生成器**；解析、Diff和摘要均为新业务代码。
- 初始化可使用固定说明；无实际差异不创建空Commit；并发基线过期返回冲突，重新生成预览/日志；不重写既有Commit。多文件同次保存时摘要基于实际最终变更集。
- 不创建自动log.txt或重复历史表；业务变更记录直接读取Commit message，PR展示相关Commit及汇总Diff。
- 普通原生编辑/API/Git提交的message仍由提交方填写，本期自动摘要覆盖新增业务保存服务；不能承诺无需接线即可捕获并改写所有外部提交的message。所有入口数据合法性仍按已有合并/发布门禁设计执行。
- 自动日志归入DEV-008/009及024验收，不新增任务号，总数44不变；估算仍为原静态粗估，实际任务细化时再核验，不宣称新增日志零工作量。

### 3.5 固定SOP、向导及失败恢复

两套固定清单：NEW_PRODUCT、CUSTOMIZE_EXISTING；阶段、事项稳定编码、默认描述和验收提示存在版本化资源。轻量事项类别表仅改显示名、启停和原生Issue模板映射。启动时将实际选择后的清单、默认值、模板版本、基线SHA保存为项目快照。

向导预览不产生Issue/分支；确认时服务器重新校验所有权限和引用。操作request_id在企业内唯一，每个模板/手工事项使用稳定item_key。操作状态可为PREPARING/APPLYING/PARTIAL/READY/FAILED，READY前不计为正常在研项目；失败项目提供“继续创建/查看失败项”，不是静默删除已成功事项。

原生NewIssue包含数据库事务和通知等副作用，不能假设“外层套一个事务就让整个项目、Git、通知全回滚”。每步记录原生结果ID、错误和重试次数，恢复优先查询已创建对象再补余项；若存在“原生成功而账本未写”的故障窗口，须以操作关联标记或经过专项验证的事务内持久化方案补齐。清理必须人工可审查，不自动删用户已编辑的Issue。

### 3.6 附件与文件存储

| 类别 | 推荐权威存储 | 版本/权限 |
|---|---|---|
| product.yaml、bom.csv、正式图纸/工程图片 | Git；大文件后续评估原生LFS | Commit/Tag/SHA读取；Code权限 |
| PR/Issue过程讨论附件 | 原生附件，继承对象权限与生命周期 | 不自动进Git；物理删除行为须告知 |
| 需独立保留的PR/Commit证据 | biz_file元数据+ObjectStorage独立前缀+biz_change_attachment | Repo和对象双检查；Commit全长对象ID；删除审计 |
| 企业物料相册 | biz_file+material关系 | 企业成员读取、管理员写；V1不做企业内物料行级保密 |
| 缩略图 | 可重建缓存 | 继承原件鉴权，缓存键含资源/权限边界 |

不建议在原生Attachment上只加COMMIT关联后复用/attachments/{uuid}：E13/E14证明它仍被视为未关联，且原生删除清理不知道业务引用。业务文件使用自己的下载/预览路由，复用ObjectStorage抽象和上传校验理念。是否同一个磁盘/桶可配置，但前缀、元数据、清理任务分离。

Commit附件键为(repo_id, object_format, full_commit_id)，不要硬编码40位SHA1：仓库迁移源码包含SHA256支持。force-push后不自动迁移附件到新SHA；标记关联提交不可达，保留外部证据和原SHA。Git GC后对象可能不再存在，UI可展示证据及“提交不可用”，不得承诺永久可读Git diff。若要求永久保留提交对象，需要专门保留引用政策及容量评估，默认不偷偷创建隐蔽ref。

PR关闭/合并不清理业务证据；物理删除Issue/PR可能删除原生附件，独立保留证据不能仅指向其附件UUID。仓库删除前提供证据处理提示，删除事件对账、墓碑标记和延期清理覆盖崩溃窗口。未关联上传设置临时保留期；文件写入成功但DB失败的孤儿需回收。下载服务校验后短期签名或流式代理，缩略图也不可公开永久直链。V1只保证安全图片和常规下载；Office/CAD在线预览属于B04专项，不新增商业转换器依赖。

“纳入正式产品资料”是复制选定证据到工作分支，生成Commit并保留来源映射；原外部证据不删除，之后通过PR审核。此完整体验按PRD第14节纳入V2，可提前排期但不能悄悄视作V1已交付。

### 3.7 通知、待办及钉钉

Notifier可嵌入NullNotifier并覆盖四类事件：新增指派、关键状态变化、PR请求审核、审核结果。保留原生UI通知；“我的待办”另从当前Issue指派/未关闭状态和当前有效审核请求计算，不能从未读通知推导。

事件→持久化outbox→worker发送。业务层请求用操作ID；原生Issue/Review事件优先使用稳定comment/review ID构成event_key，不用接收时间造幂等ID。唯一键(event_key, receiver_user_id, channel)。有些事件缺少可靠持久化事件ID时必须定义复合来源并做重放验证，不能假装Notifier提供标准event_id。

**可靠性边界**：原生通知触发并不保证与业务提交同事务；进程在业务提交后、outbox之前崩溃会漏事件。建议基于已持久化指派/状态评论/Review及操作账本做有游标、重叠窗口、唯一键的补偿扫描；删除/重指派等只发仍有意义且接收人仍有权的数据。若任务要求严格不漏每次历史变化，则需事务内outbox接线到原生写服务，作为单列有限补丁，不以无限重试掩盖事件丢失。

worker租约领取，有限退避，凭证刷新，失败可查询/手工重试。发送前再次校验用户绑定与对象权限，不仅发送时查账号。外部成功但本地未确认可能导致重复；若钉钉接口无可验证幂等保障，承诺“至少一次＋本地去重＋尽量消除重复”，不承诺分布式exactly-once。

用户绑定唯一键(org_id, gitea_user_id)和(org_id, dingtalk_user_id)，必要时包含corp_id。不是全平台单一员工ID；拒绝跨企业串用。凭证通过服务端配置/受保护密钥来源管理，数据库只存配置引用或加密值，主密钥不与密文同库明文保存。

消息正文只带最小业务标题和动作；链接由服务端基于AppURL/AppSubURL生成，不接受任意回跳URL，登录后返回业务详情并重新鉴权。钉钉内浏览器和外部浏览器实机验证；不默认依赖钉钉单点登录，也不创建钉钉内审批/原生钉钉待办对象。

**待核实外部依赖**：企业应用类型、corp/agent权限、发送API实际协议、配额、回执和链接行为。本轮未访问企业钉钉配置，也未作当前API联调；E20只能证明Gitea已有Webhook，不证明员工工作通知接口可直接复用。

## 4. PRD逐项技术追踪矩阵

分类：A=原生配置/使用可满足；B=调用现有服务/API/事件；C=新增业务表/服务/UI；D=有限改动既有接线或原生模块；E=当前条件不足。复合分类表示一项有多部分；D必须同时见第7节。V3全部是设计可行性，尚未实现，不代表当前Gitea自带AI。

矩阵的验收列是后续应执行的标准，不是本次已通过结果。任务号DEV前缀在表中省略为数字。

### 4.1 V1基础需求

| PRD | 版本/原优先级 | 分类 | 实现、依据和边界 | 任务 | 验收标准及主要风险 |
|---|---|---|---|---|---|
| D01 | V1/P0 | C+D | 业务术语及局部模板；E03/E16；保留API术语 | 004 | 主要流程中文业务词；JSON locale规则/升级冲突 |
| D02 | V1/P0 | B+C+D | Repo目录+biz_product卡片与列表；E05/E09 | 004/005/019 | 搜索切换可用，只列可见产品；防普通库误计 |
| D03 | V1/P0 | B+C | 初始化product.yaml元信息及bom.csv，建库+一次多文件Commit；E05/E06 | 006 | CSV/README/docs合法，重试不重复；跨存储失败 |
| D04 | V1/P0 | C | 企业物料CRUD与唯一编码；E04/E09复用持久/权限基础 | 007 | 停用和选择器有效、跨企业拒绝；主数据边界 |
| D05 | V1/P0 | B+C | 同一bom.csv表格/CSV视图；自动Commit摘要及用户原因；E06的Message字段 | 008/009 | 不手改CSV可完成；错误Schema拒绝、无双真相 |
| D06 | V1/P0 | B+C | 指定SHA分支+方案元数据；E07 | 009 | 分支独立，历史基线明确；读取不隔离客户 |
| D07 | V1/P0 | A+B+C，强制门禁可能D | 原生PR和保护，业务CSV检查；E10/E11 | 010/024 | 审核→合并，无绕过/旧head批准；竞态 |
| D08 | V1/P0 | B+C，强制全入口可能D | 原生Release+业务完整性校验；E12 | 011/024 | 按SHA回看历史，非每次合并发布；Tag可变 |
| D09 | V1/P0 | A+B+C | Issue/Project原生，业务关联另扩展；E15/E17/E18 | 013–016 | 创建指派评论关闭、组织看板；权限/承载库 |
| D10 | V1/P0 | B+C | Git工程图、外部物料相册；E06/E13/E14 | 012 | 主图附图可读、历史图不漂移；缩略图泄露 |
| D11 | V1/P0 | C（集成验收） | 固定ODM演示，实际证据记录 | 024/025 | 无Git命令完整闭环；不能以脚本成功代替业务验收 |
| D12 | V1/P0 | A+B+C | 私有库/保护/鉴权/上传审计；E09/E10/E14 | 002/003/010/024/028 | 多账号、原API、Git入口拒绝越权；仅隐藏菜单不足 |
| D13 | V1/P1 | C+D | PR结构化Diff入口，同SHA文件；E06/E11 | 026/030 | 增删数量单位准确；延期明确原CSV Diff缺口 |
| D14 | V1/P1 | C+D | 局部模板收敛；E16 | 027 | 管理功能保留可达；不当权限控制 |

### 4.2 V2全部需求

| PRD | 版本/原优先级 | 分类 | 实现与源码依据 | 任务 | 验收/风险 |
|---|---|---|---|---|---|
| B01 | V2/P0 | C | 业务关系；E15/E17/E09 | 016/029 | 项目/产品/客户/事项双向追溯；越权关联 |
| B02 | V2/P0 | B+C | 固定事项/Issue模板映射；E18 | 013/029 | 打样验证客户反馈模板持续可用；不做引擎 |
| B03 | V2/P0 | C+D | 完整Diff+审核证据；E11/E13 | 030 | 审核依据齐全且按正确SHA比较 |
| B04 | V2/P0 | B+C | Git资料、分类/预览/索引；E06/E09/E14 | 031 | 查询能定位版本；格式支持专项核验 |
| B05 | V2/P0 | C | usage索引由Git重建；E06/E12 | 032 | 反查正式版，删除索引可重建 |
| B06 | V2/P1 | C | 主数据/报表导入导出，复用DB服务；E04 | 033 | 错误行提示、预检、幂等与安全输出 |
| B07 | V2/P1 | B+C | 分支生命周期与独立库隔离；E07/E09 | 034 | 归档与客户方案可查；不能分支ACL冒充隔离 |
| B08 | V2/P1 | A+B+C，必要时D | 原生团队/保护+业务策略；E09–E12 | 035 | 审核职责和发布入口均验证 |
| B09 | V2/P1 | C | Commit/Release比较与关系报表；E11/E12 | 036 | 任两版组成/资料/审批差异一致 |
| B10 | V2/P1 | B+C | 备份恢复/升级/日志/性能；E04/E14 | 028/031/035/037 | Git/DB/文件恢复及上游升级演练；新增存储不可漏 |
| B11 | V2/P2 | C；外部条件待核实 | 单向ERP映射；E04仅提供存储基础 | 038 | E10字段和脱敏样本确认后核对，不默认双向同步 |

### 4.3 V1.2新增章节（为未编号需求赋本报告追踪号）

| 追踪号/PRD章节 | 版本 | 分类/依据 | 实施任务 | 验收与边界 |
|---|---|---|---|---|
| SOP-01 / 12.1 | V1 P0 | C，E15/E18 | 013 | 全新/定制两套固定清单；无条件流程编排 |
| SOP-02 / 12.2 | V1 P0 | B+C，E08/E18 | 013/016 | 稳定type_code、改名启停、模板映射；一主要类型 |
| SOP-03 / 12.3预览 | V1 P0 | C，E15/E17 | 014 | 预览改/增/取消非必要项；定制必选基线 |
| SOP-04 / 12.3确认 | V1 P0 | B+C，E05/E07/E18 | 015 | 批量项目/事项/可选分支；故障可继续且幂等 |
| SOP-05 / 12.3创建后补充 | V1 P0 | B+C，E09/E18 | 016 | 有原生创建权限者可补充；MANUAL来源 |
| SOP-06 / 12.3模板快照 | V1 P0 | C，E04/E15 | 013/015 | 新模板不影响已建项目，保留最终清单 |
| REL-01 / 12.4 | V1基础，V2完善 | C，E08/E17 | 016/029 | Issue内部ID关联、单据多关联；不复制标题状态 |
| ATT-01 / 13.1–13.2 PR附件 | V1 P0 | B+C，E13/E14/E18 | 017 | PR多证据，关闭/合并不误丢；不入Git |
| ATT-02 / 13.2 Commit附件 | V2明确需求 | C+D（入口），E13/E14 | 037 | 完整SHA一对多、PR提交列表可见、force-push不改绑 |
| ATT-03 / 13.2权限/保留/备份 | V1 PR最小，V2完整 | C，E13/E14/E18 | 017/028/037 | 原始删除与业务保留分清；备份覆盖关系与二进制 |
| ATT-04 / 13.3选择转正式 | V2完整，可提前 | B+C，E06/E14 | 037 | 复制到工作分支保留来源、经PR；不直接入正式分支 |

第14/18节的阶段补充已应用上述排序。Commit级附件是明确待做项，不能用PR附件替代；V1先PR附件符合第14节，但不得宣称Commit附件完成。第15节是修订记录，第9/10节执行约束与成功标准落实于第8/9/11节，不额外发明功能需求。

### 4.4 V1.3三级看板与消息全部需求

| PRD | 版本/优先级 | 分类 | 方案/源码依据 | 任务 | 验收与风险 |
|---|---|---|---|---|---|
| DASH-01 | V1/P0 | B+C | 可见biz_product、在研biz_project、PR/Issue聚合；E08/E09/E15 | 018/019 | 企业过滤、异常/近期可下钻；隐藏项目元数据不得泄露 |
| DASH-02 | V1/P0 | B+C | 项目事项按阶段/截止/负责人聚合；E15/E17 | 018/019 | 完成/总数、阻塞、关联产品方案；按可见事项计数 |
| DASH-03 | V1/P0 | B+C | Release、分支、PR、Commit、关系；E07/E11/E12 | 018/019 | 直接到准确分支/正式版/PR；多客户版本不得混称最新 |
| DASH-04 | V1/P0 | C | 统一QuerySpec和权限过滤；E09，projects统计实现 | 002/018/024 | 数字和下钻一致、空态/错误/刷新时效清楚 |
| MSG-01 | V1/P0 | C | 企业内用户/员工唯一映射；E09/E20提供基础边界 | 020 | 未绑定状态可查、跨企业不误发 |
| MSG-02 | V1/P0 | B+C | 当前指派/审核请求聚合；E08/E11/E19 | 023 | 完成/撤销/审核结束从待办消失 |
| MSG-03 | V1/P0 | B+C+D接线 | Notifier四类事件；E19及issue/assignee/review服务 | 021 | 原生页面/API都触发；避免评论全量噪声 |
| MSG-04 | V1/P0 | C | 企业应用工作通知适配；E20不可直接替代 | 020/022 | 实际员工收到最小正文和业务链接；外部API待联调 |
| MSG-05 | V1/P0 | C | outbox/worker/补偿/重试；E19非事务接口 | 021/022 | 重启/限流/超时恢复，唯一键去重；不阻塞原业务 |
| MSG-06 | V1/P0 | C | 安全配置、测试/发送记录；E09/E20 | 020/022 | 凭证不进前端日志；绑定配置和发送故障可查 |

### 4.5 V3全部需求——仅架构预留

| PRD | V3内优先级 | 分类/依托依据 | 后续任务 | 未来验收条件 |
|---|---|---|---|---|
| A01 | P0 | C；E02/E03 | 039 | 内嵌会话/SSE与恢复，不离开业务页 |
| A02 | P0 | B+C；E06/E09 | 039 | 上下文展示产品/分支/Commit，范围可切换且鉴权 |
| A03 | P0 | C；复用008校验器 | 040 | 结构化建议区分依据/假设，不执行自由文本 |
| A04 | P0 | B+C；E06/E07 | 040 | 差异预览确认后只写工作分支 |
| A05 | P0 | B+C；E11 | 041 | 草案创建PR附来源、人确认及AI标记 |
| A06 | P0 | C；E09/E10/E11 | 041 | 不越权读取、合并/审批/发布；服务端密钥审计 |
| A07 | P1 | C；E06/E09 | 042 | 可访问工程检索、引用含版本，权限变化使缓存失效 |
| A08 | P1 | C；E11/E13为关联基础 | 043 | 会话→建议→采纳→Commit→PR可追溯和可清理 |
| A09 | P1 | C；E02/E03为应用接入基础 | 039 | 模型/额度/超时/重试配置，异常不影响基础业务 |
| A10 | P1 | B+C；E06/E07 | 040 | Schema/物料/单位/数量/head冲突失败可见 |
| A11 | P2 | C；复用上述业务服务 | 044 | 工作台稳定后可选MCP，独立授权限流审计 |

本节不能当作Gitea自带会话、RAG或MCP的事实声明。V3工作量是远期粗估；模型合规、数据外发、供应商、额度和会话留存政策届时再确认，不阻塞V1。

## 5. 概念数据模型建议（无SQL、未建表）

主外键下列均为逻辑关系，不建议对原生表普遍新增数据库外键；避免改变原生删除、迁移和跨数据库兼容。写入做服务层检查，删除采用事件对账/墓碑。业务内部约束通过XORM及现有适配能力实现；存在方言差异时显式适配，不以选定单一数据库作为通用模型设计的前置条件。

| 表/实体 | 建议核心字段和唯一约束 | 关系、权威与时机 |
|---|---|---|
| biz_product | id、org_id、repo_id唯一、product_code企业内唯一、负责人、类别、展示图引用、状态 | Repo为实体；当前展示字段不覆盖历史产品元信息；V1 |
| biz_material | id、org_id、code、名称/规格/类别/unit/status、外部编码、更新时间；unique(org_id,code) | 主数据权威，禁止编码复用；V1 |
| biz_file | id/uuid、org_id、repo_id可选、storage_key、文件名/MIME/size/hash、uploader、state、created_at、deleted_at | 不借用原生未关联附件；V1物料相册，V2证据完善 |
| biz_material_image | material_id、file_id、顺序、is_primary | 一物料多图片，租户一致；V1 |
| biz_scheme | id、repo_id、branch_ref、baseline_sha、负责人、目的、状态、归档时间 | 不复制Git提交；删除/重命名分支同步标记；V1最小，V2完善 |
| biz_project_ext | id、org_id、gitea_project_id唯一、anchor_repo_id、主产品、客户引用、负责人、sop_code/version、template_snapshot、baseline_sha、start_operation_id | 项目元数据/启动快照；不重复标题/原生关闭状态；V1 |
| biz_project_product | project_id、repo_id、role主/关联、scheme_id、release_id、frozen_sha | unique(project_id,repo_id及必要语义)；至少主产品和可选关联；V1 |
| biz_issue_type | org_id、type_code、显示名、enabled、issue_template_ref、默认描述 | stable code；禁删历史类别；V1 |
| biz_issue_ext | issue_id唯一、org_id、repo_id、project_id、type_code、stage_code、sop_item_code、source、template_version、product_repo_id、scheme_id | 不重复Issue标题正文负责人状态；V1 |
| biz_issue_relation | id、issue_id或ext_id、target_type、target_id、target_repo_id、target_sha、说明；业务目标组合唯一 | 允许多单据；对PR/Release明确ID类型；V1基础/V2完善 |
| biz_change_attachment | id、org_id、repo_id、target_type、issue_id/pr_id/full_commit_id、object_format、biz_file_id或native_attachment_id、说明、retain_policy | target键按类型互斥校验；原生附件引用不自动获独立保留保证 |
| biz_operation / biz_operation_item | org_id、request_id唯一、请求hash、状态；item_key、native_id、错误、尝试次数、结果SHA | 幂等同key不同payload拒绝；V1 |
| biz_dingtalk_config / biz_user_binding | org_id/corp_id/agent_id、密钥引用、开关；gitea_user_id、dingtalk_user_id、verified_at | 双唯一绑定；V1 |
| biz_message_outbox | event_key、receiver、channel唯一组合、object_ref、status、attempts、next_at、lease、provider_message_id、last_error | 只存最小数据，成功状态/未知结果分开；V1 |
| biz_event_cursor | source、org_id、last_seen ID/时间、overlap窗口 | 原生事件补偿，不宣称完整审计日志；V1 |
| biz_audit_log | actor、action、object、operation_id、before/after摘要、source、时间、结果 | 不存原始密钥/敏感附件全文；V1 |
| biz_schema_version | version、校验和、applied_at | 独立业务迁移序列，禁止追加自定义编号到上游序列 |
| biz_material_usage | repo_id、commit_sha、material_code、quantity、source_path、index_version；组合唯一 | 完全可重建；branch→SHA另作查询映射；V2 |
| biz_release_snapshot（必要时） | repo_id、release_id/tag、frozen_sha、校验结果、发布人/时间 | 保存正式发布冻结依据；不能复制整个原生Release；V1最小策略 |
| AI会话/建议/采纳记录 | 仅概念预留context_ref、base_sha、operation_id、model/source | V3再设计/建表，当前不建空表 |

客户在V1使用轻量名称/外部引用，不重建联系人、销售漏斗、报价订单收款。跨企业关联一律拒绝。业务表含org_id是查询防线，不能代替原生对象鉴权。bom.csv保存物料历史快照和稳定line_id，product.yaml保存产品元信息及bomSchemaVersion；固定列集经第10节冻结；数量用十进制字符串/精确数值策略，避免浮点数序列化引入微小差异。

## 6. 业务接口职责建议

以下为拟议业务接口，不是已存在原生API；建议统一/biz前缀或现有路由约定下的独立API组，最终路径在DEV-001冻结。浏览器沿用Gitea认证和防跨站请求机制，不另发超级管理员token。

| 接口职责 | 输入/输出重点 | 幂等、权限和失败规则 |
|---|---|---|
| 产品创建/列表/详情 | org、product_code、owner、初始化operation；返回repo_id | 创建权限+组织权限；request_id；失败可恢复 |
| 物料CRUD/选择器/图片 | 企业内code、unit、状态、分页 | 组织成员读/组织管理者写；停用不物理删除历史引用 |
| 组成读取 | repo_id、ref_kind、ref_value；返回resolved_sha、blob_sha、parsed_schema | Code读；返回精确版本；解析错误不伪装空清单 |
| 工作分支组成/文件写入 | base_head_sha、expected_blob_sha、branch、change_set、message | Code写+分支策略；冲突409；校验失败明确字段；不静默覆盖 |
| 方案创建/归档 | repo_id、baseline_sha、branch、负责人 | 基线可访问；创建幂等；归档不删除Git历史 |
| PR创建/查看Diff | head/base、原因、事项/证据链接、expected_head_sha | 原生PR权限；变更数据读取双方授权；复用审核/合并 |
| 正式发布 | repo/tag/frozen_sha、检查结果 | Release写+业务发布策略；标签冲突拒绝，不覆盖 |
| SOP预览/项目确认 | template_version、拟建事项、承载repo、基线 | 预览不写；确认重新鉴权；request_id及每项key |
| 事项扩展/关联 | Issue内部ID、type_code、project及relations | 原生Issue创建/编辑权限；目标逐项鉴权；原生字段由原生服务写 |
| 三级统计及下钻 | org/project/product、状态、owner、deadline等统一QuerySpec | 共用过滤器与Count；不可先全局聚合后删明细 |
| 文件上传/下载/删除/转正式 | 对象类型/稳定ID、file_id、working_branch | 校验对象+文件归属+单元权限；下载短签名；复制需SHA条件 |
| 待办/最近通知 | 当前用户、org、分页 | 待办实时状态；原通知只展示已授权内容 |
| 钉钉配置/绑定/测试/重试 | 企业应用、用户映射、event_key | 企业管理权限；密钥遮盖；受控重试不改事件业务含义 |

统一错误区分401/403或隐藏存在性的404、409并发/幂等冲突、422业务校验、可重试外部故障。记录operation_id便于定位，不把内部堆栈或凭证返回前端。所有关系访问最终回原生对象确认企业、仓库与权限，不以传入org_id直接授权。

## 7. 原生改动清单与替代路线

**已能确定的是“存在集成改动需求”，不是“必须重写核心”。** 推荐路线没有已证明必须修改原生Issue/Repository/PR表的事项。以下“必须”均指选定同进程、嵌入页面或强制全入口政策后的接线需要；不宣称唯一技术路线。

| 项 | 原生触点/原因 | 推荐最小改动 | 不改原生替代与代价 | 风险 |
|---|---|---|---|---|
| N01 业务路由 | routers/web/web.go，必要时routers/api/v1/api.go | 导入并调用业务路由注册函数；业务逻辑全部在新包 | 外部服务+反向代理/biz，需独立会话/API授权/UI整合 | 低至中；路由顺序/权限链冲突 |
| N02 初始化 | routers/init.go | DB就绪后调用biz.Init：业务迁移、worker和Notifier注册；明确关闭顺序 | 外部worker/迁移命令，运维分裂且多进程一致性成本 | 中；初始化顺序与失败策略 |
| N03 页面导航/术语 | templates/repo/header.tmpl、必要全局导航/局部模板、locale加载边界 | 小片段入口和业务页术语，避免整页重构 | CustomPath/templates覆盖已证实可用，但复制整模板升级风险更高；仅业务独立页面需跳转 | 中；模板上下文/翻译同步 |
| N04 前端资源接入 | 实际web_src入口与Vite配置接入，最终文件DEV-001核验 | 按现有入口注册业务组件/资源，不改打包器 | 业务模板独立加载静态资源，需处理子路径、CSRF和版本缓存 | 低至中；未锁定具体入口故不伪造文件名 |
| N05 PR/Commit证据与Diff入口 | templates/repo/commit_page.tmpl、PR详情实际模板/handler（PR文件名待任务核验） | 增小组件/链接；通过业务API加载数据 | 全在业务详情页显示，不动原生详情；需要多一次跳转，PR提交列表体验较弱 | 中；模板结构常变化 |
| N06 强制组成校验 | services/pull/merge.go及真实合并调用链 | 首选required status；若要求严格同步/全入口，调用单个biz校验门禁 | 不改服务用状态检查，必须验证pending/head过期/合并基线竞态；只在业务合并按钮校验不可接受 | 高；审核关键路径，上游变更须专项回归 |
| N07 正式发布全入口策略 | routers/web/repo/release.go、API/发布service实际路径待核验 | 首选收敛发布角色/入口；强政策需统一发布服务校验接线 | 仅业务发布入口，原生发布权限授给可信负责人；承认管理员仍可原生发布/删Tag的边界 | 中至高；不能把隐藏菜单当强约束 |
| N08 严格事务事件可靠性（条件项） | services/issue/issue.go、assignee/review/status写入路径 | 默认Notifier+补偿；严格每事件不漏才增加事务内outbox接线 | 接受有界补偿与发送语义；外部Webhook仍非本地原子事务 | 高；事务与副作用耦合 |

不得为了N03全局重命名Go类型、repository字段、Git协议或API。AGENTS规定options/locale仅编辑locale_en-US.json、其他语言自动同步；产品中文词汇若需独立业务词典/覆盖加载，应在DEV-004验证机制并将必要接线单列，不能默认旧版custom locale INI覆盖可用。

原生补丁台账每项保存：理由、固定文件/函数、改动行数、替代方案、上游相关版本、回归案例。行数是监控信号，不作为为了达标把逻辑塞一行的指标。自定义迁移不能插入上游连续版本链；核心表字段不改、Git对象格式不改、Issue状态不另造副本。

## 8. 开发任务清单

估算前提：熟悉Go/Git的工程师、明确单组织访问域、复用当前组件、普通图片/文本资料、不做Office/CAD转换引擎、不含外部审批/ERP双向集成。按每人日约有效开发工作计，不是AI工具运行时长；评审反馈、真实业务调整和外部钉钉权限等待可能拉长日历时间。下表每项交付包括实现/配置（适用时）、必要验证、使用说明及追踪记录；表内“边界/交付”和“验收”限定任务范围。

所有目录含biz或“预留”均为建议新增位置，不声称仓库已有。任务共44项，编码从DEV-001连续至DEV-044。依赖使用三位数字；“—”表示无前置开发任务，仍需本报告获批。V3任务只规划，不建立空实现。


### V1任务

| 编号 | 优先级 | 目标 | 依赖 | 预计目录/模块 | 边界与交付物 | 验收标准 | 依据/风险 | 人日 |
|---|---|---|---|---|---|---|---|---|
| DEV-001 | P0 | 基线与扩展接入清单 | — | 路由/启动/构建 | 锁定 SHA、依赖与原生补丁台账；仅接入不重构 | 干净构建可复现；原生功能冒烟通过 | E01–E04；开发分支漂移 | 2–3 |
| DEV-002 | P0 | 权限上下文与统一查询边界 | 001 | services/biz/access（新增） | 复用仓库单元权限，企业主数据采用组织成员边界 | 跨企业、仅 Issue/仅 Code 权限均无泄露 | E08/E09；统计越权 | 3–5 |
| DEV-003 | P0 | 业务迁移与操作审计基础 | 001 | models/biz、services/biz/migrate（新增） | XORM模型及适配迁移；独立 biz_schema_version 与审计；不占上游迁移序列；不执行用户库建表 | 隔离测试库验证空库/升级库幂等与恢复；记录各数据库实际验证范围；附执行说明 | E04；升级顺序 | 2–4 |
| DEV-004 | P0 | 业务导航与术语 | 001 | templates/biz、web_src、locale 接入 | 主要术语及新入口；保留原 API/管理员入口 | 产品/工作事项/变更申请中文主流程完整，原 URL 有效 | E03/E16；翻译覆盖冲突 | 2–4 |
| DEV-005 | P0 | 产品列表和业务扩展 | 002/003/004 | models/biz/product、routers/web/biz | 卡片/表格/搜索；Repo 为产品权威 | 普通仓库不误计产品；结果仅可见产品 | E05/E09；双份产品字段 | 3–5 |
| DEV-006 | P0 | 产品初始化与恢复 | 005 | services/biz/product | 复用建库+批量文件提交；初始化后安装保护 | 合法 product.yaml、bom.csv、README、docs 占位；中断重试不重复建库 | E05/E06；Git/DB 非原子 | 2–4 |
| DEV-007 | P0 | 基础物料 CRUD 与选择器 | 002/003 | models/biz/material、业务页面 | 企业内编码唯一、停用、单位、图片引用；无采购库存 | 唯一约束生效；停用不可新增引用；跨企业拒绝 | E04/E09；编码变更 | 3–5 |
| DEV-008 | P0 | 组成 Schema 与双视图 | 006/007 | services/biz/composition、Vue 组件 | 唯一 bom.csv；表格+CSV原文；稳定line_id和历史快照；自动Commit摘要 | 表格/CSV往返一致；稳定列序/line_id；非法CSV拒绝；空草稿可存；差异摘要准确 | E06；静默丢字段 | 4–7 |
| DEV-009 | P0 | 工作分支与安全提交 | 002/008 | services/biz/draft | 指定 SHA 建分支、提交人归属、严格基线比较；Message附自动摘要及用户原因 | 两用户并发其一冲突；Tag只读；数据与摘要同次提交；无差异不提交 | E06/E07；LastCommitID 语义不足 | 3–5 |
| DEV-010 | P0 | PR 审核与组成校验门禁 | 009 | biz 校验服务、原生保护配置 | 复用 PR、required status；校验失败禁止合并 | 拒绝/过期批准/头 SHA 改动不能越过门禁；原页面/API同样受控 | E10/E11；异步校验竞态 | 4–7 |
| DEV-011 | P0 | 正式版本与发布校验 | 010 | services/biz/release | 校验目标 SHA 后发布；历史读 Commit；正式 Tag 保护 | 未合并不发布；历史物料和图片不随主数据变化 | E12/E06；标签可移动 | 3–5 |
| DEV-012 | P0 | 工程图与物料相册 | 007/009 | 业务相册/文件页面 | 工程图在 Git；物料图独立；缩略图有鉴权 | 主图附图可用；历史工程图一致；私有缩略图不可匿名读 | E06/E13/E14；大二进制膨胀 | 3–5 |
| DEV-013 | P0 | 事项类型与两套 SOP 清单 | 003 | models/biz/issue_type、固定模板资源 | 稳定 code、可改名启停；仅两套 SOP，冻结快照 | 改模板不影响旧项目；自动/手工来源正确 | E15/E17；误做流程引擎 | 2–4 |
| DEV-014 | P0 | 项目模型与向导预览 | 005/013 | models/biz/project、向导组件 | 组织 Project 载体、主产品/关联产品、事项承载仓库 | 两种 SOP 均预览、增补；定制必须基线版本 | E15/E17；项目保密边界 | 3–5 |
| DEV-015 | P0 | 项目批量生成与失败恢复 | 006/009/014 | services/biz/project_start | 操作项幂等账本；复用 NewIssue/Project；逐步恢复 | 双击不重复；第 N 项故障恢复后项目/事项/分支各一份 | E15/E17/E18；部分成功+通知外溢 | 4–7 |
| DEV-016 | P0 | 事项扩展与创建后补充 | 015 | biz_issue_ext/relation、业务表单 | 内部 Issue.ID 关联；单主要类别；保留原生字段权威 | 授权新增来源 MANUAL；一事项多单据；原评论/关闭仍有效 | E17/E18/E09；原生入口漏扩展 | 3–5 |
| DEV-017 | P0 | PR 过程附件 | 002/010 | 原 PR 附件界面+业务证据索引 | 复用 PR/评论附件；不写 Git；区分保留级别 | 多附件预览下载；合并关闭不丢证据；无权限下载失败 | E13/E14/E18；物理删除清理 | 2–4 |
| DEV-018 | P0 | 统一统计服务 | 002/011/016 | services/biz/dashboard | 共用过滤器、指标定义、下钻结果；先实时 | Count 与下钻一致；无截止不逾期；项目内去重 Issue | E08/E09/E15；全局 Count 泄露 | 3–5 |
| DEV-019 | P0 | 三级看板页面 | 005/014/018 | templates/biz、共享 Vue 组件 | 企业/项目/产品；加载空态错误态；移动可读 | 企业→异常项目→工单→产品→PR/Release 跳转完整 | E03/E15/E12；完成率误导 | 3–5 |
| DEV-020 | P0 | 钉钉企业配置与身份绑定 | 002/003 | models/biz/dingtalk、管理页面 | corp/app 配置、唯一绑定、密钥服务端管理 | 跨企业绑定不可串用；解绑禁发；配置测试不泄密 | E19/E20；员工身份误绑定 | 2–4 |
| DEV-021 | P0 | 通知事件适配与补偿 | 016/020 | services/biz/notify、启动接入 | NullNotifier 扩展四类事件；持久化 outbox+补扫 | 原生 UI/API事件均触发；入箱故障可查可补；不阻塞原操作 | E19/E18；非事务事件缺口 | 3–5 |
| DEV-022 | P0 | 员工工作通知异步投递 | 021 | services/biz/dingtalk/worker | 应用工作通知，退避、重试、去重、发送记录、鉴权链接 | 限流/过期凭据失败可重试；无绑定不误发；原业务可继续 | E19/E20；外部发送结果未知 | 3–5 |
| DEV-023 | P0 | 我的待办与最近通知 | 002/010/016/021 | 业务工作台查询/页面 | 未关闭指派事项+当前需我审核；原生通知仅最近通知 | 审核完成/撤销请求/关闭后待办消失；链接登录回跳鉴权 | E08/E11/E19；把通知当待办 | 2–4 |
| DEV-024 | P0 | 安全与完整闭环回归 | 011/012/015/017/019/022/023 | tests/integration、tests/e2e | 并发、越权、绕过保护、文件校验和失败恢复 | D11 由非 Git 用户完成；拒绝 PR 不改正式资产；所有P0通过 | E02/E10/E13；仅测业务页面 | 4–7 |
| DEV-025 | P0 | 演示数据与验收记录 | 024 | 脱敏演示夹具、脚本 | 两套 SOP、三级看板、通知、发布历史演示 | 空环境可复建演示；实际结果、缺口及 PR 链接登记 | E15/E18；虚构运行结果 | 2–3 |
| DEV-026 | P1 | 结构化组成 Diff 首版 | 008/010 | biz Diff 服务与 PR 区块 | 同 SHA 读取、line_id对齐、物料替换/数量/单位/快照变化 | 与原 CSV Diff 一致；解析失败可提示并回退原 Diff | E06/E11；错误匹配物料 | 2–4 |
| DEV-027 | P1 | 技术入口收敛 | 004 | templates/repo/header 与业务入口 | 角色化隐藏 Clone/SSH/Actions；不是权限措施 | 普通用户主流程简洁；管理员原功能可达 | E16/E09；隐藏误作安全 | 1–2 |
| DEV-028 | P0 | 最小备份恢复与升级基线 | 003/017/024 | 运维说明/备份清单/恢复验证 | Git+DB+业务文件+配置；不承诺原 dump 自动覆盖新增存储 | 恢复后历史版本与证据链接正确；上游补丁台账完整 | E04/E13/E14；备份漏对象 | 2–4 |

### V2任务

| 编号 | 优先级 | 目标 | 依赖 | 预计目录/模块 | 边界与交付物 | 验收标准 | 依据/风险 | 人日 |
|---|---|---|---|---|---|---|---|---|
| DEV-029 | P0 | 业务关联与模板完善 | 016/025 | biz relations/SOP 页面 | 客户引用、项目产品多关联、模板反馈；无CRM交易链 | 多产品项目跨事项可追溯，按可见范围展示 | E15/E17；关联悬空 | 3–5 |
| DEV-030 | P0 | 完整 Diff 与审核证据 | 026/017 | biz Diff/PR 页面 | 完整组成变化、验证结论与审核证据 | B03 全量差异和依据可追查；非法Schema不能伪装无变更 | E11/E13；语义Diff误判 | 3–5 |
| DEV-031 | P0 | 工程资料分类预览检索 | 011/012 | 业务资料索引/预览页面 | Git路径分类、按Commit定位；文本搜索，Office优先下载 | 搜索结果附版本与权限；不执行不可信内嵌内容 | E06/E09/E14；格式转换成本 | 4–7 |
| DEV-032 | P0 | 物料引用反查索引 | 008/011 | biz_material_usage/重建服务 | 按 repo+commit+material；分支只是指针 | 清空索引重建一致；历史引用不被主数据替换 | E06/E12；漏索引/过期索引 | 3–5 |
| DEV-033 | P1 | 物料产品导入导出 | 007/029 | 业务导入预检/结果页面 | 主数据和报表；非Git数据库BOM；限制体积 | 错误定位行；预检不写库；重复导入策略清楚 | E04/E09；Excel公式注入 | 3–5 |
| DEV-034 | P1 | 客户方案生命周期 | 009/029 | biz_scheme、分支页面 | 负责人状态归档；敏感客户独立库；不伪造分支ACL | 归档不删历史；客户间读隔离测试通过 | E07/E09；同库客户泄密 | 2–4 |
| DEV-035 | P1 | 审批与发布策略完善 | 010/011 | 业务规则/原生分支和Tag保护 | 职责分离、版本检查；强制全入口门禁需单列补丁 | 管理员例外、绕过规则清晰；原生API不绕过正式发布政策 | E10/E11/E12；假审批保障 | 3–5 |
| DEV-036 | P1 | 版本比较与追溯报表 | 030/032 | biz version compare/report | 任意两正式版本和原因/审批/客户追溯 | 变更、谁批准、对应需求可定位原记录 | E11/E12/E17；Tag被重指 | 3–5 |
| DEV-037 | P1 | Commit 过程证据与转正式资料 | 017/009 | biz_file/change_attachment、Commit页面 | SHA多附件、保留/删除/force-push状态、复制入工作分支 | 不改SHA、不随发布入Git；孤立附件可查；转正式资料经PR | E13/E14/E06；不可达Git对象GC | 4–7 |
| DEV-038 | P2 | E10 单向映射 | 033 | biz external mapping | 只预检/导入映射，不做双向同步 | 外部编码可核对，失败可回放且不污染正式组成 | E04；外部字段待提供 | 2–4 |

### V3任务

| 编号 | 优先级 | 目标 | 依赖 | 预计目录/模块 | 边界与交付物 | 验收标准 | 依据/风险 | 人日 |
|---|---|---|---|---|---|---|---|---|
| DEV-039 | P2 | 内嵌AI上下文与会话 | 002/031/037 | 预留 services/biz/ai、页面侧栏 | 本轮只定接口；未来会话/SSE/模型配置和降级 | 未来A01/A02/A09：越权上下文拒绝、模型故障不阻塞业务 | E03/E09；模型及留存政策 | 6–10 |
| DEV-040 | P2 | AI建议与草案预览 | 039/008/030 | 预留建议Schema/差异预览 | 建议→校验→用户确认；不执行自由文本 | 未来A03/A04/A10：基线过期拒绝、用户可见结构差异 | E06/E11；提示注入 | 5–8 |
| DEV-041 | P2 | AI草案到PR与审计 | 040/010 | 预留 draft/PR/audit 关联 | 调用同一受控服务；AI无合并/发布权限 | 未来A05/A06：来源与人确认可追溯，正式分支禁写 | E06/E10/E11；代理越权 | 3–5 |
| DEV-042 | P2 | 授权知识检索与引用 | 039/032 | 预留检索适配接口 | 按用户/企业/Commit检索，不先建向量平台 | 未来A07：来源版本可点击，权限变更后不可读取旧缓存 | E09/E06；检索泄密 | 4–7 |
| DEV-043 | P2 | AI变更追踪与清理 | 041/042 | 预留会话/建议/采纳记录 | 采纳拒绝、引用、Commit、PR关联与清理 | 未来A08：敏感对话可清理而保留最小工程审计 | E11/E13；证据与清理冲突 | 3–5 |
| DEV-044 | P2 | 可选外部 API/MCP | 041/043 | 预留独立授权适配器 | 内部工作台稳定后复用业务服务；非V3前置 | 未来A11：限流审计独立授权，无额外超级权限 | E09/E06；对外攻击面 | 3–5 |

### 8.1 工作量与里程碑统计

| 范围 | 任务数 | 原始人日 | 说明 |
|---|---:|---:|---|
| V1 P0 | 26 | 72–126 | 包含三级看板、SOP、PR附件、钉钉、备份与验收 |
| V1 P1 | 2 | 3–6 | 首版结构化Diff、技术入口收敛 |
| V1合计 | 28 | 75–132 | 不能因沿用Gitea就忽略新增业务工作 |
| V2 | 10 | 30–52 | 含Commit附件、检索/反查/导入、策略与报表 |
| V3 | 6 | 24–40 | 远期规划；未确定模型/数据政策，不是报价承诺 |
| 总计 | 44 | 129–224 | 不代表本轮启动全部任务 |

建议对V1预算另留约20%联调/业务反馈缓冲，形成约90–159人日容量计划。单人有效每周4人日约23–40周；两名互补工程师名义每周8人日，考虑依赖和共享模块后约14–24周。该日历只是容量换算，不是排期承诺；可先用数个里程碑形成可演示结果。若只要求窄场景概念演示，可单独重定范围，但不得改写PRD P0验收结论。

## 9. 开发顺序、关键路径与验证门槛

### 9.1 推荐顺序

| 里程碑 | 主要任务 | 可审查结果/退出条件 |
|---|---|---|
| M0 架构决策和可构建基线 | 第10节、001–003 | 批准访问域/Schema/发布/通知方案；固定SHA的构建/原生冒烟结果，迁移和接入路径可审查 |
| M1 产品与版本资产 | 004–012 | 产品→物料→工作分支组成/图片→PR→正式版历史；并发和保护已测 |
| M2 项目协作 | 013–017 | 两套向导、事项增补、跨产品关联、PR过程附件；失败恢复演练通过 |
| M3 企业可用入口 | 018–023，可与M2部分并行 | 三级看板、我的待办、员工工作通知及故障恢复；数字下钻一致 |
| M4 V1验收 | 024/025/028，选做026/027 | 非技术用户演示闭环、真实钉钉到达、越权/备份恢复验证；用户审核通过 |
| M5 V2真实团队试用 | 029–038 | 多项目/多方案持续使用，Commit证据不遗漏，能追溯业务原因和批准人 |
| M6 V3单独立项 | 039–044 | 另行确认模型和数据政策后评审，不自动启动 |

关键路径：001→002/003→005/006/007→008→009→010→011→024→025；另一条关键路径013→014→015→016→018/019，以及020→021→022→024。团队可在002/003完成后并行“产品资产、SOP项目、消息适配”，但统一权限、关系模型和QuerySpec由同一设计口径维护。本次未启动并行开发或委派开发工作。

### 9.2 必须覆盖的测试与实际证据

- 原生回归：建库、Issue评论/指派、组织Project、PR审核/合并、Release、原生附件；新增业务不可破坏原行为。
- 权限矩阵：企业管理员、研发写、审核、只读、仅Issue读/无Code读、另一企业、匿名、权限撤销后旧消息链接与缓存。
- 组成：表格/CSV同源、重复表头/错误列/非法换行/数量与行数限制、数量精度、物料停用、历史快照、Tag读取、并发和跨分支。
- 绕过：原生文件编辑、原API、HTTP/SSH Git推送、force-push、原生PR合并及管理员例外、原Release/删Tag；普通业务路径拒绝受保护写入不是唯一测试。
- 向导：双击、幂等key复用不同payload、步骤N失败、断电重启、部分成功恢复、事项已被用户修改后不被错误回滚。
- 文件：伪造类型、超大文件、路径穿越、不可信SVG/HTML、预览与缩略图越权、PR关闭/删除、Commit不可达、孤儿清理、恢复。
- 消息：未绑定、错企业绑定、重指派/撤销、重复事件、token失效、限流、网络超时、外部成功本地未知、重启补偿；确保不阻塞原Issue/PR操作。
- 看板：无截止不逾期、关闭事项排除、PR不混入普通事项、同Issue多看板去重、项目部分可见、Count与分页下钻相同条件。
- 升级：新空库/旧库迁移重复运行、当前批准上游安全补丁合并、恢复后关联完整；每个改动原生文件有专项回归。

实现阶段按仓库Makefile/AGENTS执行适用fmt、lint、单元、集成、e2e、迁移测试与接口文档生成；不要在评估阶段声称这些已执行。每个任务记录实际命令、环境、结果和失败/未执行原因，不能写“理论通过”。

### 9.3 延期时允许的降级

可降级：P1结构化Diff先用原CSV Diff并明确缺口；高级图表改准确数字和列表；Office/CAD先下载；高级筛选、趋势、ERP、AI全部后置。按PRD第14节Commit附件完整体验留V2，但始终列入未交付清单。

不可降级却标记验收：唯一组成权威、历史可追溯、权限隔离、分支保护、两套SOP/事项增补、三级看板正确下钻、员工消息可到达和最小可靠性、PR证据、V1闭环。钉钉测试桩可用于开发，不能代替MSG-04真实到达验收。

## 10. 需要委托方确认的决策

以下只列会改变设计或实施边界的问题。推荐默认值供审核，不在本轮擅自选定并开始开发。

| 决策 | 推荐默认 | 不同选择的后果/阻塞任务 |
|---|---|---|
| Q1 基线与升级策略 | 本报告SHA为评估锁定；开工前先核验构建和与上游差异，开发期固定基线；按批准批次吸收上游补丁 | 改稳定发行tag需重新核查相关路径，不能直接套本报告；阻塞001 |
| Q2 项目/客户访问域和事项承载 | 一企业一组织；项目继承指定anchor仓库权限；跨产品项目使用同一访问团队；无产品事项用非产品协作库；客户保密独立仓库 | 若要求同一组织Project细粒度保密或同库分支隔离，必须另评估权限扩展；阻塞002/014 |
| Q3 组成Schema和历史物料政策 | 已确定CSV+稳定line_id+自动Commit摘要；仍需冻结具体列及物料政策：单层、重复code拒绝、精确数量、必要物料快照；编码不可复用；旧停用项可原样保留并警告，新增/替换禁用；正式发布按确认清单校验 | 若停用即阻止所有发布、允重复行或需物料保密，将改变校验/索引；阻塞008/010/011 |
| Q4 审核与正式发布强度 | 正式分支禁直接push/force-push；至少1个指定审核人；不允许绕过；发布由负责人执行，Tag固定到批准SHA；要求所有可用入口遵守门禁 | 若接受可信管理员例外可减少原生发布接线，但必须明确责任；严格无例外可能触发N06/N07；阻塞010/011 |
| Q5 过程证据的保留与Commit范围 | V1交PR证据；Commit级关联和转正式资料完整体验V2；业务证据默认保留至管理员明确清理，非活动上传定期回收；不保证GC后孤立提交diff永久存在 | 要求V1必须含Commit证据需提前037；若必须永久保留Git对象需保留ref政策；阻塞017/028/037细化 |
| Q6 钉钉企业应用和消息政策 | 企业内部应用工作通知；人工核验员工绑定；系统“我的待办”为自身聚合；四类消息、Notifier+outbox+补偿，不建钉钉内审批/待办对象 | 需提供合法应用权限和测试员工，凭证通过安全配置录入而非写报告；严格每历史事件不漏需N08；阻塞020–022 |
| Q7 演示与生产数据/存储边界 | 延续Go单体；数据库支持跟随Gitea，不单独选定PG/MySQL；迁移使用XORM及小范围方言适配；生产部署时明确数据库类型/版本、文件容量和恢复指标 | 不预设当前线上部署就是本SHA；大CAD/视频或多租户托管需重估；阻塞001/012/028环境验证 |

Q1–Q4决定核心设计；Q5–Q7可在相应批次开工前确认，不必为了普通UI细节阻塞所有工作。本报告不要求现在讨论AI模型/MCP/ERP字段，这些不影响V1。

## 11. 开发规范与架构红线

1. 每批只执行委托方指定DEV/PRD编号；独立可审查PR；未经明确批准不合并、不标“已验收”。维护原PRD规定的状态、实现说明、涉及文件、PR链接、实际验证结果和遗留项。
2. 沿原生Go/XORM/Go模板/Vue/TS分层。handler只解析与鉴权，业务服务承载规则，适配器封装原生服务；禁止直接插Issue/PR/Project原生表绕过服务副作用。
3. 修改原生文件前先提交最小接线清单与替代方案供任务审核；不得借“扩展”重构原生大模块。核心原生表语义、Git对象和协议不可改。
4. 新增业务迁移版本独立，严格幂等和升级前检查。禁止向上游迁移数组随意加私有编号；禁止运行旧版原生二进制直接操作升级后的业务库作为所谓回滚方案。
5. bom.csv为BOM唯一版本权威，product.yaml仅作产品元信息；物料独立主数据；索引可重建。历史按SHA，不读当前主数据替换快照，不用分支名代表固定版本。
6. 严格权限从服务端执行，按Code/Issue/PR/Release/Projects分别检查。列表、统计、导出、图片、文件、AI和消息链接都用同一边界；组织成员不天然拥有所有私有产品访问权。
7. 不把隐藏菜单当权限，不把分支保护当客户读取隔离，不把PR审核描述为法规质量认证。
8. 并发写有expected基线和冲突提示；禁止业务ForcePush/静默覆盖；发布和审核校验必须绑定正确SHA。
9. 文件按资产/过程证据分层，上传做内容/大小/名称/路径校验；危险预览隔离；下载与缩略图鉴权；不开放永久公开对象地址。
10. 消息和项目创建必须幂等、可恢复、可诊断。副作用不在原业务事务中同步等待钉钉；不承诺无法证明的exactly-once。
11. 使用真实有价值测试覆盖业务结果和风险，优先扩展既有测试；不以mock通过代替真实员工通知/备份恢复/原生入口验收。
12. 对照AGENTS及各领域docs执行规范。JSON locale政策和当前工具链以本Fork为准；不能复用旧教程路径作为“事实”。CI是否可运行须实际核验，本轮未执行。
13. 业务目录集中、原生接线薄，逐批与上游diff审阅；升级前在恢复副本进行迁移/权限/PR/Release/附件回归。安全补丁不能因换皮长期停更。
14. 不做完整PLM/ERP/MRP/多层BOM/工艺路线/通用SOP引擎/元数据平台；不引入新技术栈只为“未来可能”。V3本轮只保留服务契约，不建AI空模块/空表/MCP Server。

## 12. 本轮验证结果与下一步

| 验证对象 | 本轮结果 |
|---|---|
| 两份指定需求原文 | 已读取文件夹内全文，需求范围按V1.3及最新补充处理 |
| Fork与main提交 | 已通过仓库元数据和Commit读取锁定，关键原生文件按固定SHA复核 |
| 项目跨产品、内部ID、附件、Notifier、保护和Git写服务 | 已静态阅读并给出文件/符号证据；设计建议与原生事实分列 |
| 完整功能运行、构建、CI、数据库迁移、性能、钉钉企业API联调 | 本轮未执行，不能声称通过；已转为对应开发任务验收要求 |
| GitHub写入、源码更改、业务建表、PR、部署 | 均未执行 |
| 架构评估产出 | 本Markdown，含44项任务、完整需求矩阵、概念模型、原生改动边界、待决策与里程碑 |

建议审核时先确认：同进程扩展方向、Q1–Q4，以及是否按完整V1.3范围分批投入。审核后再单独指定首批任务；本报告不自动触发开发。商业演示应优先证明“标准工程资产能复用、变更有人审、项目可跟进”，避免从可交付的产品工程知识与资料管理主线扩成完整PLM。


## 13. 2026-11-12 需求决策同步记录

本报告保留V1.0文件身份并记录本次修订，与PRD V1.3正文同步。源码评估基线仍为原锁定SHA，本次未重新开展源码开发或运行测试。

| 决策 | 已确定方案 | 受影响任务/验收 |
|---|---|---|
| BOM权威文件 | Git中的bom.csv，一行一条组成数据；product.yaml仅产品元信息 | 006/008/009/010/011/026/030/032/033/036/040 |
| CSV稳定差异 | 固定列序、稳定line_id/排序、精确数量、标准转义、字段无换行 | 008/026/030；同一行替换物料不能误报为无关联删增 |
| 自动文字日志 | 服务端从实际差异确定性生成“改了什么”；用户填“为什么改”；一起写入Commit message | 008/009/024/025，E06的Message字段为接入依据 |
| 数据与日志一致性 | 同SHA基线、同次提交；过期基线拒绝，无差异不空提交；不生成重复log.txt | 009/024；不改写原生Git历史 |
| 已有草稿迁移 | 若实际存在YAML组成草稿，只通过工作分支转换为CSV并移除旧组成项；不得形成双权威或重写历史 | 006/008专项检查；当前是否有数据待实施核实 |
| 工作边界 | 只更新PRD和评估；44项任务保持，自动日志并入相关P0；其他版本/权限/附件边界不扩散 | 不等于开发授权 |

补充验收：覆盖新增、删除、替换和所有受支持字段修改；检查日志和实际CSV一致；原因不由系统编造；原生CSV文本Diff与结构化Diff可相互核对。Git只是版本载体，业务自动摘要仍需新增服务实现。



## 14. 数据库兼容与交付范围确认（2026-11-13）

1. 数据库类型及支持范围跟随本工程采用的Gitea版本，不采用此前讨论的“PostgreSQL为唯一标准库”，也不额外开发数据库打包安装器。
2. 扩展表采用Gitea现有XORM模型和Go迁移编码惯例，复用数据库适配层。业务迁移保留独立版本记录，不把私有迁移编号追加进上游连续迁移序列。
3. “数据库无关”是模型和迁移定义兼容，并非一份原始SQL跨所有数据库；自增、类型、索引等方言差异在明确的小范围适配中处理。人工执行SQL作为特定数据库的备选，标注适用类型及版本，不另维护无依据的通用SQL。
4. 开发交付为模型、建表/升级迁移代码、初始化定义与说明；不连接用户/生产数据库执行建表，不安装或打包数据库服务。部署时先执行原生迁移，再执行未应用业务迁移和幂等业务初始化。
5. 在隔离测试库执行必要迁移验证不属于操作用户数据库；验证范围据实登记，未验证的数据库不得标为通过。不配置或等待GitHub CI/CD。
6. 本约定并入DEV-001/003/028及相关数据访问实现，任务总数不变；本次仅文档更新，未创建表或执行SQL。
