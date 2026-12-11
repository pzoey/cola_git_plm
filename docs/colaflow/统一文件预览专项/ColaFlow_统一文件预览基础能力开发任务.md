# ColaFlow 统一文件预览基础能力开发任务

- 专项编号：FILE-01
- 文档状态：开发任务指导，待排期
- 编写日期：2026-12-11
- 源码基线：`main` / `08396d26595ffc5edee7e73e0fd0462f8038b328`
- 建议归档：`docs/colaflow/统一文件预览专项/`

> 本文是供后续开发任务安排使用的设计与实施指导，不代表本专项已经进入开发或完成验收。实现前应再次核对 main 最新代码及实际部署的 Gitea 构建版本。

## 1. 目标与定位

建立 ColaFlow 统一文件预览基础能力，让业务附件、邮件附件、产品工程 Git 文件通过一致的预览入口和交互工作台查看。

本专项解决的是“文件如何被安全识别、读取、渲染和预览”，不是重新建设文件存储系统，也不是建立一个新的文件管理业务模块。

核心原则：

1. **统一预览，不统一存储。** 各业务对象、邮件和 Git 继续使用各自权威存储及关联模型。
2. **优先复用 Gitea。** 复用仓库文件浏览、Markup Renderer、代码高亮、现有 PDF 嵌入及安全渲染能力，不重复造轮子。
3. **文件来源与渲染格式解耦。** 业务附件、邮件附件、Git Blob 只负责提供经过授权的文件内容；预览调度层根据内容类型选择渲染器。
4. **每次访问重新校验权限。** 预览 URL、缩略图 URL、PDF 分页/Range 请求、下载 URL 均不能绕过业务权限或 Git 权限。
5. **历史文件必须可还原。** 审批快照和正式产品发布引用固定文件版本，不得在历史查看时悄悄切换为最新文件。
6. **不追求所有文件都在线预览。** 不支持或高风险格式明确提示并允许按权限下载。

## 2. 当前实现盘点

以下依据本次源码基线静态检查，实施前仍需对照最新 main 复核。

### 2.1 Gitea 已有能力：优先复用

当前 ColaFlow 仓库本身就是 Gitea 代码库，已经具备以下可复用基础：

| 现有能力 | 代码位置 | 本专项的使用方式 |
|---|---|---|
| 仓库目录、文件查看页面 | `routers/web/repo/view.go`、`templates/repo/view_file.tmpl` | Git 文件浏览及原生预览体验参考；可作为复杂文件的原生查看入口 |
| Markup Renderer 注册及类型识别 | `modules/markup/renderer.go` | 复用扩展渲染器注册、文件类型识别机制 |
| Markup 渲染上下文及渲染入口 | `modules/markup/render.go` | 在统一预览工作台内复用 Markdown 等安全渲染能力；须正确建立 Repo、路径、相对链接和 RenderHelper 上下文 |
| CSV/TSV 渲染器 | `modules/markup/csv/csv.go` | 复用 CSV/TSV 表格展示和既有大小/行数限制 |
| Jupyter 渲染器 | `modules/markup/jupyter/jupyter.go` | 后续按需接入 Notebook 预览 |
| 外部渲染器与 iframe 沙箱 | `modules/markup/external/`、`modules/markup/render.go` | 仅在符合安全配置时复用，不允许绕过 sanitizer/sandbox |
| PDF 内嵌预览插件 | `web_src/js/render/plugins/inplace-pdf-viewer.ts`；依赖 `pdfobject` | 先评估现有浏览器 PDF 嵌入能力能否满足工作台；若缺少稳定工具栏、分页控制或跨浏览器体验，再评估 PDF.js，不重复引入两套 PDF 引擎 |
| Gitea 原生附件访问 | `routers/web/repo/attachment.go` | 作为 Gitea 自有附件权限与文件访问实现的参考 |

说明：Gitea 的文件浏览页面和 Markup Renderer 是两类能力。优先复用渲染器和底层识别能力，不要求把整个 Gitea 仓库页面 iframe 嵌入 ColaFlow。对于需要 Blame、Commit 历史、原生编辑等 Git 专属功能，可以提供“在工程资料中打开”的原生 Gitea 页面入口。

### 2.2 ColaFlow 业务侧已有能力

| 模块 | 当前实现 | 当前缺口 |
|---|---|---|
| 物料相册 | `routers/web/odm/material_album.go`：缩略图及图片/MP4 Inline 预览；`templates/odm/material_media_preview.tmpl` 有独立预览层 | 仅物料媒体使用，交互和服务未抽为通用能力 |
| 工作事项附件 | `routers/web/odm/requirement_attachment.go` 支持经权限检查后以 `preview=1` Inline 返回 | 通用附件列表仍以下载为主，没有统一预览工作台 |
| 项目附件 | `routers/web/odm/project_attachment.go` 支持 Inline/Attachment | 没有统一预览 UI |
| 线索附件 | `routers/web/odm/lead_attachment.go` 当前以下载为主 | 缺少统一 Inline 预览入口 |
| 邮件附件 | `routers/web/user/setting/mail.go`：附件下载；受限的内嵌图片可 Inline；邮件 HTML 已有 CSP 等保护 | 普通邮件附件缺少统一预览体验 |
| 产品工程文件 | `routers/web/odm/product.go`：当前方案文件列表支持有限文本预览，存在约 512KB 限制；原始文件下载使用 Attachment | 图片、PDF、Office 等未接入统一预览；目前文件下载端点强制下载 |
| 产品发布 | `models/odm/product_release.go` 已保存不可变 `CommitSHA` | 预览必须使用该固定提交，而不是重新读取当前分支头 |

### 2.3 当前实现的重要限制

- 产品工程文件的 `loadProductFiles` 当前按分支读取 HEAD；文本预览有大小限制，非文本或超限文件显示不支持预览。
- `ProductFileDownload` 检查产品 Repo 的 Code 读取权限，但以 `ContentDispositionAttachment` 返回文件。
- `ProductVersion.SourceCommitSHA` 表示方案分支来源基线，不应误认为该方案当前最新提交或正式发布提交。
- `ProductRelease.CommitSHA` 是正式发布记录保存的固定提交 SHA，应作为该发布版本工程文件预览的权威版本定位。
- 工作事项、项目、线索、邮件附件已有不同权限入口。不能因增加统一预览而改成公开对象存储 URL。

## 3. 目标架构

采用“统一预览工作台 + 预览调度层 + 文件来源适配器 + 原有存储”的结构。

```text
业务页面 / 邮件 / 产品工程资料 / 审批
                  |
                  v
        ColaFlow 统一文件预览工作台
                  |
                  v
           文件预览调度层
      类型识别 / 渲染器选择 / 元信息
                  |
          +-------+-------+
          |               |
          v               v
   文件来源适配器      渲染器适配器
   - 业务附件          - Gitea Markup
   - 邮件附件          - 图片/音视频
   - Git Blob          - PDF
                       - Office -> PDF
                       - 纯文本/下载回退
          |               |
          +-------+-------+
                  |
                  v
       原有文件存储与 Gitea Git 仓库
```

### 3.1 文件来源适配器

建议定义统一的内部接口或服务契约，具体 Go 类型由开发时结合现有代码风格确定。至少需要：

- 根据受信任的来源引用解析文件元信息。
- 针对当前用户检查来源对象的读取权限。
- 打开原始内容流；支持大文件和必要的 HTTP Range 读取。
- 提供稳定的内容版本标识（如附件版本/内容 SHA、邮件附件 ID、Git Commit SHA + Path + Blob SHA）。
- 提供下载能力及安全的文件名、MIME 元信息。

首批适配器：

1. `business_attachment`：线索、工作事项、项目等业务附件。
2. `material_media`：物料图片、视频及缩略图。
3. `mail_attachment`：邮件附件，沿用邮箱账户、邮件和附件权限。
4. `git_blob`：产品 Repo 的工程文件，按 Commit/Blob 读取。

不要为此直接新建一个“全局文件表”，也不要迁移现有附件数据。若后续确实需要跨业务文件检索，再单独评估文件索引/文件中心；本专项不包含该工作。

### 3.2 文件预览引用

预览引用是来源定位信息，不是可绕过权限的永久访问 URL。示意结构：

```json
{
  "source": "git",
  "repository_id": 123,
  "product_id": 456,
  "product_version_id": 789,
  "commit_sha": "固定提交 SHA",
  "path": "formula/formula.json",
  "blob_sha": "Git Blob SHA",
  "lfs_oid": null
}
```

业务附件引用应包含业务对象类型/ID、附件记录 ID、不可变文件版本或内容校验值。邮件引用应包含邮件记录 ID、附件记录 ID。实际字段需遵循现有模型，不应照搬示例 JSON 建新表。

客户端不得自行提交任意服务器路径、磁盘路径、对象存储路径或未经授权的 Repo ID 来读取文件。服务端应从受信任业务记录解析来源。

### 3.3 渲染器调度

按文件内容和安全策略选择预览方式：

| 预览类型 | 首选实现 | 首期建议 |
|---|---|---|
| PNG/JPEG/GIF/WebP | 浏览器图片组件 | P0 |
| MP4 | HTML5 Video | P0 |
| PDF | 先复用现有 PDFObject 插件并验证；不满足体验时再评估 PDF.js | P0 |
| TXT、常见代码 | Gitea 现有文本/代码高亮能力 | P0 |
| Markdown | Gitea `modules/markup` | P0 |
| CSV/TSV | Gitea CSV Renderer | P1 |
| Jupyter Notebook | Gitea Jupyter Renderer | P2 |
| DOCX/XLSX/PPTX | 服务端隔离转换为 PDF，再交给 PDF 预览器 | P1 |
| 未支持/高风险格式 | 文件信息 + 下载，不执行、不内嵌 | P0 回退能力 |

具体格式清单以当前 Gitea 构建实际注册的 Renderer、部署配置及浏览器能力为准。不要仅凭扩展名认定文件安全或可预览。

## 4. Git 仓库文件接入要求

Git 文件必须作为统一预览的正式来源，不是简单增加一个下载链接。

### 4.1 版本定位规则

| 使用场景 | 版本定位 |
|---|---|
| 查看方案当前工程资料 | 打开时解析当前分支 HEAD，并在本次预览会话固定为 Commit SHA |
| 查看历史 Commit 文件 | 使用指定 Commit SHA + 文件路径 |
| 查看正式发布版本 | 使用 `odm_product_release.CommitSHA` + 文件路径 |
| 审批中引用工程文件 | 审批快照记录固定 Commit SHA + Path + Blob SHA |
| 预览过程中分支继续提交 | 已打开的预览仍显示原 Commit 内容；用户刷新或重新打开才获取新 HEAD |

不得将 Branch Name 当作不可变版本。分支是可移动引用；固定版本必须落到 Commit SHA。正式发布记录中的 `CommitSHA` 是权威依据。

### 4.2 Git 文件引用字段

逻辑上至少包括：

- Repo ID / 产品 ID。
- 方案 ID（如适用）。
- Commit SHA。
- 仓库内相对路径。
- Blob SHA。
- 文件名、大小、MIME。
- 若为 Git LFS 文件，记录/解析 LFS OID，并读取实际 LFS 对象，而不是将 pointer 文本误当成文件内容。

服务端必须验证文件确实属于指定 Commit 的 Tree，路径必须规范化并防止路径穿越。不能用客户端传入的 Branch/Commit/Path 直接拼接本机磁盘路径。

### 4.3 复用 Gitea 原生能力

- Git 文件类型识别、Markup Renderer、CSV/Jupyter 等优先复用 Gitea 内置能力。
- 需要在 ColaFlow 统一工作台中渲染时，优先调用现有渲染器 API，并构建正确的 RenderContext、相对路径、Repo 元信息及链接解析器。
- 不应复制一套 Markdown/CSV/代码渲染实现。
- 对 Blame、Commit 历史、Diff 等 Git 专属能力，提供跳转到 Gitea 原生页面的入口；不要把它们塞入通用文件预览工作台。
- 对 Gitea 原生渲染器未支持的二进制文件，进入通用媒体/PDF/Office 渲染路径或下载回退。

## 5. 统一预览工作台 UI

### 5.1 基本布局

**顶部工具栏**
- 文件名称、类型、大小。
- 当前来源及版本提示（例如“方案 A · Commit …”或“发布版本 V1.0”）。
- 上一个/下一个（仅在调用方提供同一合法文件集合时显示）。
- 下载、在工程资料中打开（Git 来源适用）、关闭。

**主体预览区**
- 根据类型显示图片、视频、PDF、代码、Markdown、表格或安全提示。
- 图片支持适应窗口、放大/缩小、旋转、上一张/下一张。
- PDF 支持页码、缩放、适应宽度、下载；大文件应避免一次性重复下载整个文件。
- 视频支持播放、暂停、进度、音量、全屏。
- 代码/文本支持行号、复制、换行/横向滚动；Markdown 支持目录和安全链接。
- 不支持预览时说明文件类型及原因，保留下载入口。

**可选信息侧栏**
- 文件来源业务对象。
- 上传人、上传时间、说明。
- 文件版本/Commit/发布版本。
- 当前用户可执行的下载等动作。

信息侧栏可按场景关闭，避免小屏占用预览空间。

### 5.2 入口统一

- 附件列表：点击文件名或缩略图直接打开预览；下载使用独立动作。
- 物料相册：复用现有图片/视频预览逻辑，逐步迁入通用工作台。
- 产品工程资料：目录列表点击文件进入统一预览；保留 Git 原生页面入口。
- 邮件阅读区：附件点击进入统一预览，内嵌图片继续支持邮件正文显示。
- 审批单据：附件使用审批快照中固定的文件引用。

不要让“点击文件名”和“下载”都指向同一个强制下载 URL。

## 6. 权限与安全要求

本专项必须把权限作为基础验收项，而不是 UI 完成后的补充工作。

1. 每次获取文件元信息、预览内容、缩略图、转换结果、Range 分片和下载时，重新调用对应来源适配器的权限检查。
2. 业务附件沿用对应业务对象的 DataScope/服务端读取权限；邮件附件沿用邮箱账户及邮件权限；Git 文件同时检查产品业务数据权限和 Repo Code 读取权限。
3. 权限不足时统一返回不可区分的 Not Found/无权提示，不泄漏文件是否存在、真实存储路径或其他业务对象信息。
4. 不生成长期公开的对象存储 URL，不允许通过猜测 attachment ID、Repo ID、Commit SHA 或路径越权读取。
5. 根据文件内容嗅探 MIME，扩展名仅作为辅助。默认只允许安全类型 Inline。
6. HTML、脚本、可执行文件等不得作为同源主动内容直接执行。SVG 必须按图片资源/受限沙箱处理，不得作为任意 HTML 注入。
7. Markdown/外部渲染必须沿用 Gitea sanitizer、CSP 和 iframe sandbox；不得将渲染结果未经清洗插入页面。
8. PDF/视频等大文件支持必要的 HTTP Range；每个 Range 请求仍须校验权限。
9. Office 转换必须在受限进程/容器执行：禁用宏、外部网络访问和外部资源抓取；限制文件大小、页数、转换时长、CPU、内存及临时目录；转换失败应安全回退下载。
10. 转换缓存不能成为权限凭证。命中缓存后仍先检查当前用户权限。
11. 文件名、Content-Disposition、MIME、缓存头和下载响应需防止响应头注入、MIME 嗅探及跨用户缓存泄漏。
12. 对损坏文件、超大文件、压缩炸弹、超时和不支持格式提供明确失败提示，不阻塞业务页面。

## 7. 缓存与派生文件

- 原始文件不因预览而修改。
- 缩略图、Office 转换 PDF 等派生内容可缓存。
- 缓存键至少包含内容版本/校验值、转换器版本、转换参数；不能只用文件名或附件 ID。
- Git 文件缓存必须以 Commit SHA + Blob SHA（以及 LFS OID，如适用）定位，不能只以 Branch Name 定位。
- 转换结果在权限检查后提供；权限变化不能通过旧缓存 URL 绕过。
- 对私有业务文件使用私有缓存策略；按敏感程度选择 no-store 或受控私有缓存。
- 提供缓存清理策略、磁盘占用上限和转换失败清理机制。
- 首期不要求建设分布式缓存；先结合当前部署方式实现可靠的本机/私有缓存抽象。

## 8. 审批快照与历史文件保护

审批快照只保存文件引用和必要元数据，不把二进制内容塞进业务 JSON。

### 8.1 各来源的固定引用

- Git 工程文件：Repo ID + Commit SHA + Path + Blob SHA（LFS 文件另含 OID）。
- 业务附件：附件记录 ID + 不可变对象版本/内容校验值 + 文件名、大小、MIME。开发时必须确认现有附件存储是否允许覆盖原对象；若可能覆盖，必须增加不可变版本/复制快照对象机制。
- 邮件附件：邮件记录 ID + 附件记录 ID + 内容校验值，按原邮件权限访问。
- 正式产品发布：直接使用 `odm_product_release.CommitSHA` 定位发布时的工程文件。

### 8.2 历史查看规则

审批人查看审批快照时必须看到送审当时的文件内容，而不是当前附件列表中后来上传的同名文件，也不是当前分支 HEAD。原文件不可用、权限撤销或历史对象已清理时，应明确显示不可访问原因；不得静默替换为新文件。

本专项只定义文件引用能力及与审批快照的接入契约。审批快照表结构和审批业务逻辑由通用审批专项统一调整，避免两个专项各自建立一套快照机制。

## 9. 开发任务拆分

| 编号 | 任务 | 主要交付 | 依赖/优先级 |
|---|---|---|---|
| FILE-01.1 | 现状盘点与能力矩阵 | 实际部署 Gitea 构建版本、已注册 Renderer、现有附件入口/权限/存储、PDF/Office 依赖清单 | P0 |
| FILE-01.2 | 统一文件来源适配器 | 业务附件、物料媒体、邮件附件、Git Blob 的解析、授权、读取契约 | P0 |
| FILE-01.3 | 安全预览/下载服务 | Inline/Attachment、MIME 嗅探、Range、权限重检、缓存头、安全响应 | P0 |
| FILE-01.4 | 统一预览工作台 | 顶部工具栏、预览主体、可选元信息、键盘/焦点/关闭行为 | P0 |
| FILE-01.5 | Gitea 原生渲染接入 | Markup、代码、CSV 等复用；RenderContext、链接、sanitizer/sandbox 正确 | P0/P1 |
| FILE-01.6 | 图片、视频、PDF 预览 | 接入现有物料媒体能力和 PDFObject 插件；确认跨浏览器、Range 与工具栏体验 | P0 |
| FILE-01.7 | Git 工程文件接入 | 当前方案、指定 Commit、正式发布 Commit 的统一预览；LFS 处理 | P0 |
| FILE-01.8 | 业务入口接入 | 线索、工作事项、项目、物料、邮件附件统一入口 | P1 |
| FILE-01.9 | Office 转换预览 | DOCX/XLSX/PPTX 转 PDF、隔离执行、缓存与回退 | P1 |
| FILE-01.10 | 审批历史文件引用 | 快照记录不可变文件引用；审批历史查看固定内容 | 与通用审批专项协同，P1 |
| FILE-01.11 | 缩略图与派生缓存治理 | 图片缩略图、Office 派生 PDF 缓存及清理 | P1 |

建议实施顺序：先完成 FILE-01.1～01.4，形成统一服务和可见的预览工作台；再完成 Git、媒体及 PDF 接入；最后扩展 Office、所有业务入口和审批历史快照。

## 10. 验收标准

### 10.1 基础预览

- 图片、MP4、PDF、纯文本/代码和 Markdown 可在统一工作台预览。
- CSV/TSV 在接入 Gitea Renderer 后按既有限制展示；超限有明确提示。
- 不支持的格式不会白屏或执行未知内容，显示格式信息并提供有权限的下载。
- 物料相册的现有预览能力迁移后，原有缩略图、切换和页面筛选状态不回归。

### 10.2 Git 工程资料

- 从产品方案文件列表点击文件，进入统一预览工作台。
- 当前分支预览在打开时解析并固定 Commit SHA；分支后续提交不会改变当前已打开预览。
- 正式发布版本预览严格使用 `odm_product_release.CommitSHA`。
- Markdown 相对链接、图片等资源正确解析且不会跳出授权边界。
- Git LFS 文件读取真实对象；无法读取时明确提示，不展示指针内容冒充原文件。
- 无 Repo Code 读取权限的用户不能通过预览接口获取文件。

### 10.3 权限与审批

- 业务权限、邮箱权限或 Repo 权限撤销后，旧预览 URL 再次请求也不能继续读取。
- PDF Range、视频分段、缩略图、转换文件均重新执行权限检查。
- 审批快照固定引用送审时文件；后续上传同名附件或分支变化不改变历史审批所见内容。
- 任何文件预览不产生公开可访问的永久 URL。

### 10.4 Office 与稳定性

- Office 文件转换在受限环境中运行，宏和外部网络资源不执行。
- 损坏、超大、超时文件有可理解的失败提示。
- 同一内容版本重复预览命中派生缓存，但仍进行用户权限校验。
- 预览失败不影响文件下载和业务页面其他功能。

## 11. 明确不在本专项首期范围

- 将所有业务附件迁移到统一文件表或统一存储桶。
- 建设完整的文件中心、全局文件搜索、文件夹管理或网盘。
- Office 在线编辑、多人协作编辑及版本协同。
- CAD、PSD、AI、复杂 3D 等专业格式的完整预览。
- 对所有二进制文件强制实现在线预览。
- 公开分享链接及跨组织匿名访问。

如未来需要文件中心，应在本专项完成后基于统一文件引用和权限适配器另行规划。

## 12. 开发前需确认的事项

1. 实际生产部署的 Gitea 构建版本及启用的 Markup/外部 Renderer 配置。
2. 现有业务附件存储对象是否不可变；删除、替换和清理策略如何影响历史快照。
3. PDFObject 现有插件在目标浏览器中的表现是否足以满足统一工作台；若不满足，再选用 PDF.js。
4. LibreOffice 是否允许部署在当前服务器环境；是否需要独立转换容器/服务。
5. 首期允许预览的文件大小、Office 页数、转换超时及缓存磁盘上限。
6. Git LFS 是否已在生产启用、对象存储配置及访问方式。
7. 审批快照如何与通用审批专项的业务快照及附件引用字段统一。

## 13. 相关源码索引

- 产品工程文件列表及文本预览：`routers/web/odm/product.go`（`loadProductFiles`）。
- 产品工程文件下载及 Repo Code 权限：`routers/web/odm/product.go`（`ProductFileDownload`）。
- 正式发布固定 Commit：`models/odm/product_release.go`（`CommitSHA`）。
- 方案来源 Commit：`models/odm/product_version.go`（`SourceCommitSHA`，不可替代发布 Commit）。
- 工作事项附件：`routers/web/odm/requirement_attachment.go`、`services/odm/requirement_attachment.go`。
- 项目附件：`routers/web/odm/project_attachment.go`、`services/odm/project_attachment.go`。
- 线索附件：`routers/web/odm/lead_attachment.go`。
- 物料媒体：`routers/web/odm/material_album.go`、`templates/odm/material_media_preview.tmpl`。
- 邮件附件：`routers/web/user/setting/mail.go`。
- Gitea 仓库文件查看：`routers/web/repo/view.go`、`templates/repo/view_file.tmpl`。
- Gitea 渲染器接口和注册：`modules/markup/renderer.go`、`modules/markup/render.go`。
- Gitea CSV：`modules/markup/csv/csv.go`。
- Gitea Jupyter：`modules/markup/jupyter/jupyter.go`。
- PDF 内嵌插件：`web_src/js/render/plugins/inplace-pdf-viewer.ts`。
- PDFObject 依赖：`package.json`。

---

**本专项定位：统一文件预览基础设施。** 统一的是文件访问契约、权限校验、预览调度与交互体验；不统一原有存储，不重复开发 Gitea 已有渲染能力。文档提交后由项目负责人安排开发优先级和实施批次。
