# 可乐可得 AI 客户门户与 ColaGitPLM 协同详细设计

> 版本：V1.0｜日期：2026-11-18｜状态：设计基线（待代码核对）
>
> 本文依据业务讨论形成；**尚未核对两个仓库 main 分支的实际代码、数据库迁移和现有 API**。文中的新表、接口和字段均为建议方案，实施前应做兼容性核查。

## 1. 定位与边界

- **Website**：品牌官网 + 长期客户门户；承载访客 AI 咨询、邮箱无密码登录、客户需求、通用消息、附件、历史记录。
- **ColaGitPLM**：内部业务执行系统；承载销售项目 `odm_project`、需求/任务/工程管理、消息类别配置、内部消息及对外发布。
- **交换层**：仅交换通用消息（类别、主题、正文、附件、发送/接收邮箱、需求编号、确认信息等）。**不以 PLM 的业务表结构作为接口协议**。
- AI 是 Website 的交互入口，不是数据权威来源；AI 的抽取结果经客户确认后才成为正式提交内容。
- 本期不实现客户组织协作、完整 CRM、报价计算引擎、流程编排引擎、登录后的 AI 业务操作。

## 2. 部署与持久化

- Website：沿用现有 Astro/Node.js 架构，增加服务端 API 和 MySQL 数据访问层。
- ColaGitPLM：沿用现有 Go/Gitea 架构及既有数据库迁移机制。
- 两个应用使用**同一 MySQL 服务、两个独立数据库、两个最小权限数据库账号**；严禁跨库 SQL 读写。
- 附件初期可用本地私有目录存储；通过受鉴权的服务端下载接口读取，禁止直接暴露文件路径。备份同时覆盖数据库和附件。
- Website ORM 可考虑 Prisma，但须先检查项目语言、现有依赖与迁移习惯；不是强制技术选型。
- 验证码、会话、AI 历史、消息同步日志均持久化至 Website MySQL；初期无需 Redis。

## 3. 业务对象与标识

| 对象 | 权威侧 | 标识与关系 |
|---|---|---|
| 访客 | Website | `visitor_id`（随机、不可作为认证凭据） |
| AI 会话 | Website | `conversation_id`，可关联访客与账号 |
| 客户账号 | Website | `customer_id` 为内部主键，**规范化邮箱全局唯一** |
| 客户需求（即事项） | Website | `requirement_id`（不可变 UUID）+ 展示用 `requirement_no`；一客户多需求 |
| 通用消息 | 双方各存副本 | 全局 `message_id`（UUID），关联 `requirement_id`、`requirement_no` |
| 消息类别 | ColaGitPLM | 稳定 `category_code`，Website 缓存类别快照 |
| 销售项目 | ColaGitPLM | `odm_project` 内部主键/项目编号；映射 Website 需求 |

**编号原则**：需求编号由 Website 在客户正式提交时生成并保持不变；PLM 保存外部需求 UUID/编号映射，内部 `odm_project` 继续使用现有项目编号规则。不得把两个编号强制设为相同。一个需求默认关联零或一个内部销售项目；将来若需多项目关联，再显式扩展映射关系。

## 4. Website 建议数据模型

> 下列为逻辑表名，实际命名与字段类型须按代码规范核对。所有表具备 `created_at` / `updated_at`，时间统一 UTC 存储。

| 表 | 关键字段 | 约束 |
|---|---|---|
| `customer_account` | id, email, email_verified_at, status | email 规范化后唯一；不存密码 |
| `customer_email_code` | id, email, code_hash, purpose, expires_at, attempts, consumed_at | 验证码仅存哈希、单次有效 |
| `customer_session` | id, customer_id, token_hash, expires_at, revoked_at | 安全 Cookie 会话；可撤销 |
| `customer_visitor` | visitor_id, created_at, last_seen_at | 仅识别浏览器，不代表身份 |
| `customer_ai_conversation` | id, visitor_id, customer_id?, summary, extracted_json, status | 可匿名创建；验证后仅认领当前可证明拥有的会话 |
| `customer_ai_message` | id, conversation_id, role, content, created_at | 历史可追溯；不直接当正式需求 |
| `customer_requirement` | id, requirement_no, customer_id, title, status, confirmed_at, draft_json | 正式提交时生成编号；客户级隔离 |
| `customer_message` | id, requirement_id, category_code, category_name_snapshot, subject, body, sender_email, recipient_email, direction, status, sent_at | message_id 全局唯一；外发只允许已授权邮箱 |
| `customer_message_attachment` | id, message_id, storage_key, filename, mime_type, byte_size, sha256 | 私有存储；授权下载 |
| `customer_message_ack` | id, message_id, customer_id, action, comment, created_at | 可选确认/提出修改；不可覆盖历史 |
| `integration_outbox` | id, event_id, message_id, payload, state, attempts, next_retry_at, last_error | 可重试，发送成功才标记完成 |
| `integration_inbox` | id, event_id, payload_hash, received_at, processed_at, state | event_id 唯一，防重复处理 |
| `integration_mapping` | requirement_id, requirement_no, plm_project_id?, plm_project_no? | 只做关联，不复制内部业务模型 |

**结构化 AI 数据**：`extracted_json` / `draft_json` 可用 MySQL JSON 类型；固定字段（邮箱、需求编号、状态、关联键）必须关系化并加索引。原始 AI 历史与正式业务消息分表保存。

## 5. ColaGitPLM 建议数据模型

- `odm_project_message_category`：id、code（唯一不可随意修改）、name、description、sort_order、enabled、requires_ack、created_at、updated_at。类别配置在 PLM 维护，Website 通过接口读取；已停用类别仍可展示历史消息。
- `odm_project_message`：id、external_message_id（唯一）、external_requirement_id、external_requirement_no、project_id（可空，待映射）、category_code、category_name_snapshot、subject、body、sender_email、recipient_email、direction、status、sent_at、created_by、created_at。
- `odm_project_message_attachment`：id、message_id、storage_key、filename、mime_type、byte_size、sha256；由 PLM 自有私有存储管理。
- `odm_project_message_ack`：id、message_id、actor_email、action、comment、created_at；记录客户确认结果。
- `odm_project_message_exchange`：event_id、message_id、direction、state、attempts、last_error、timestamps；收件去重、发件重试。
- 外部需求与内部项目映射：优先检查是否已有合适的扩展字段或关联表；没有则新建 `odm_project_external_requirement`，字段为 `requirement_id`（唯一）、`requirement_no`、`project_id`（唯一约束依业务决定）、`source=website`、timestamps。

**不得复用 `odm_category` 作为消息类别**：产品/物料分类与业务消息类别生命周期不同；新建独立配置表更清晰。所有新增表严格使用 Gitea/项目现有 ORM 与迁移机制。

## 6. 类别配置（初始值）

| code | 名称 | 默认需确认 |
|---|---|---|
| GENERAL | 普通沟通 | 否 |
| REQUIREMENT_SUBMIT | 需求提交 | 否 |
| REQUIREMENT_CONFIRM | 需求确认 | 是 |
| ASSESSMENT | 评估报告 | 否 |
| QUOTATION | 报价单 | 可配置，默认否 |
| REQUIREMENT_CHANGE | 需求变更 | 否 |
| DELIVERY_NOTICE | 交付通知 | 否 |

类别仅决定显示标签及轻量确认动作，**不自动触发报价计算、审批或工程业务状态机**。类别新增、停用不要求改交换协议。

## 7. 身份、登录与权限

1. 访客可以匿名咨询 AI；正式提交需求前必须提供邮箱并通过验证码验证。
2. 邮箱经 trim、域名小写及业务约定的规范化处理；不得擅自删除 Gmail 点号或加号别名。规范化邮箱唯一；`customer_id` 为实际权限主键。
3. 登录采用邮箱一次性验证码，**不设置密码**。建议六位数字、五分钟过期、仅存验证码哈希、最多五次错误、同邮箱/IP 发送限流、一次使用即失效；错误响应避免泄露账号是否存在。
4. 验证成功创建短期可撤销服务端会话，Cookie 使用 HttpOnly、Secure、SameSite，变更操作加 CSRF 防护；重新登录仍须验证邮箱。验证码邮件不得包含敏感需求内容。
5. 访客历史仅在能够证明属于当前访客会话且完成邮箱验证后认领；输入别人的邮箱不能读取其数据。
6. 客户只能访问自己 `customer_id` 关联的需求、消息、附件。即使知道 UUID、编号或附件地址也不能越权。第一版不做同企业邮箱自动共享。
7. 发件/收件邮箱均必填；内部消息必须同时记录系统发件邮箱与实际操作人，系统发件邮箱须属于受控白名单。对外发送需显式操作/授权，不自动公开内部资料。

## 8. 主要业务流程

### 8.1 首次咨询到正式需求

匿名访客 → 创建 visitor_id/conversation_id → AI 根据意图与参数清单逐步采集 → 保存原始消息及结构化草稿 → 引导输入邮箱 → 验证码验证/登录 → 客户核对需求摘要 → 确认提交 → Website 生成 requirement_id/no → 写入正式 `REQUIREMENT_SUBMIT` 消息及 outbox → 异步/重试推送 PLM → PLM 幂等接收 → 创建或关联 `odm_project`（待跟进）→ 返回映射结果。

AI 提取结果仅作为草稿；未确认不进入 PLM。AI 不得擅自提交、代替客户确认或发送正式消息。

### 8.2 双向往来

- PLM 操作员选择项目/需求、类别、主题、正文、附件及收件邮箱 → 检查收件人授权关系 → 显式对外发送 → 写本地消息和 outbox → Website 幂等接收 → 客户登录查看。
- 客户登录后对已有需求回复、上传附件或提出修改 → Website 创建消息并写 outbox → PLM 幂等接收，关联内部项目；未映射时进入待关联队列，不丢弃。
- 对 `requires_ack` 消息，客户可确认或提出修改；以不可变操作记录/回执事件同步，禁止直接覆盖原消息。
- 已发送消息不直接编辑；更正应新增消息，保留历史。

## 9. 通用交换协议

**统一信封**（示意）：

```json
{
  "schema_version": "1.0",
  "event_id": "uuid",
  "event_type": "message.created",
  "occurred_at": "2026-11-18T00:00:00Z",
  "message": {
    "message_id": "uuid",
    "requirement_id": "uuid",
    "requirement_no": "REQ-2026-000001",
    "category_code": "ASSESSMENT",
    "category_name": "评估报告",
    "subject": "需求评估结果",
    "body_format": "markdown",
    "body": "评估说明……",
    "sender_email": "service@example.com",
    "recipient_email": "customer@example.com",
    "sent_at": "2026-11-18T00:00:00Z",
    "attachments": [
      {"attachment_id": "uuid", "filename": "report.pdf", "mime_type": "application/pdf", "size": 12345, "sha256": "hex-digest"}
    ]
  }
}
```

示例邮箱、编号、文件名均为占位，不代表实际配置。附件二进制不直接放 JSON：通过独立鉴权下载/上传接口或短时一次性传输凭据获取，接收方保存自己的文件副本。不得在消息中包含可长期公开访问的附件 URL。

**建议 API（双方各自实现对应入站/出站能力）**：

| 接口 | 用途 |
|---|---|
| `GET /api/integration/message-categories` | Website 读取 PLM 类别及版本 |
| `POST /api/integration/messages` | 接收消息创建事件，幂等 |
| `POST /api/integration/message-acks` | 接收确认/修改回执 |
| `GET /api/integration/attachments/{id}` | 经授权的系统间附件传输 |
| `GET /api/integration/health` | 联通/版本检查，不暴露敏感信息 |

内部接口采用服务端到服务端鉴权（建议独立密钥签名：时间戳、nonce、请求体摘要、HMAC；或现有成熟机器身份机制），HTTPS、密钥轮换、重放窗口、请求大小限制、审计日志。浏览器绝不能持有集成密钥。

**可靠性**：本地事务内先保存业务消息与 outbox；发送失败指数退避重试；入站按 `event_id` 去重并校验同 ID 负载一致；`message_id` 防重复插入；返回明确的 2xx/4xx/5xx；死信可人工重试；两端各自维护处理状态。无需分布式事务，接受短暂最终一致性。类别缓存故障时仍可查看历史；发送新类别消息须校验有效配置。

**项目创建边界**：首次 `REQUIREMENT_SUBMIT` 到达后，由 PLM 内部适配器创建/关联销售项目，状态“待跟进”，来源“官网 AI/Website”（按实际字段配置）；该转换属于 PLM 内部逻辑，**不是通用消息协议的业务规则**。必须防止重试造成重复项目。PLM 的项目 ID/编号只作为可选关联回执返回，不要求 Website 理解内部项目结构。

## 10. AI 上下文与目标

每次调用模型时，Website 组装：角色与销售目标、ADP 已确认的意图清单、采集参数定义、当前需求草稿、已收集字段、最近对话及必要摘要、当前用户消息。要求模型返回结构化结果（用户回复、意图、字段增量、下一步建议），服务端校验并持久化；不信任模型直接生成的权限、确认状态或 API 指令。

ADP 的真实意图与参数清单须从实际配置核对后迁入，不凭记忆重建。AI 回复简洁，聚焦需求采集与客户服务，不接受无关的代码代写等角色漂移。登录后 AI 访问客户业务数据的能力、操作授权、费用与配额为**后续阶段**，本期只预留身份和上下文关联能力。

## 11. 非功能要求与验收

- 安全：所有客户读写接口按 `customer_id` 授权；邮箱验证码限流；附件鉴权；Markdown 安全渲染防 XSS；上传类型/大小白名单及恶意文件扫描策略；日志脱敏。
- 一致性：重复投递同一 `event_id` 不重复消息或项目；网络中断恢复后可补发；消息与附件状态可追踪。
- 隐私：提供客户数据保留、删除/匿名化及备份保留策略；账号与业务记录的删除应遵循业务留存要求，避免误删审计历史。
- 运维：MySQL 迁移版本化、独立账号最小权限、定时备份及恢复演练、附件与数据库一致性检查、集成密钥轮换。
- 测试：邮箱验证、越权读取、附件越权、重复投递、乱序回执、失败重试、未映射需求、停用类别、AI 草稿确认、双端断连恢复。

## 12. 开发顺序与待核对项

**建议顺序**：①核对两端真实代码/表/迁移 → ②PLM 类别与消息收件接口 → ③Website MySQL/账号/需求/消息 → ④双向同步与附件 → ⑤AI 目标采集与确认提交 → ⑥端到端验收。

**待核对**：Website 当前 Astro SSR/Node API 组织方式、TokenHub 接口、邮件发送能力、现有会话存储；PLM `odm_project` 的真实字段、编号/状态规则、`odm_project_requirement` 与项目关系、现有分类表、Gitea 迁移机制、附件存储组件及团队权限。若现有正式 PRD 对“项目需求”另有定义，须避免把 Website 的外部需求误当成内部 `odm_project_requirement`，采用显式映射。
