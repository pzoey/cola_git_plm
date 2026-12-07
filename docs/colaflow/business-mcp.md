# ColaFlow 业务自动化与原生 MCP

站内不在全局或业务页面提供 AI 聊天窗口。自动化由业务事件触发；MCP 面向外部编排或客户端，调用同一套受权限约束的 Go 业务服务。它与 Google MCP Toolbox for Databases 无关，不接受 SQL、任意 URL 或任意数据表写入。

## 站内：机会点生效后自动评审

在「站点管理 → AI 服务设置 → 业务自动化与 MCP」开启「新机会点生效后自动运行 AI 评审」，默认关闭。需要已启用的 AI 服务、现有「机会点 AI 评审」动作和创建者在开放账号名单中。只有新建后立即生效或审批通过后的机会点会入队，不补跑旧数据；执行前再次检查审批及创建者的数据权限。

复用现有 `project.effective` 业务事件和后台重试机制。评审使用现有的机会点快照，发送给站点配置的模型，可能产生费用。结果看「业务事件」和 AI 日志的 `project_initial_review_auto`，不写回机会点状态、阶段，也不代替审批。如果部署配置明确列出了 `[odm] EVENT_EXECUTORS`，需包含 `ai.project_review`。模型错误在后台处理，不等待模型完成才让销售或审批流程返回。

## 外部：MCP

- URL：`<ColaFlow 根地址>/api/v1/colaflow/mcp`，生产使用可信 HTTPS。
- 传输：Streamable HTTP，JSON 响应，不提供独立 SSE。支持 `2025-11-25`、`2025-06-18`、`2025-03-26`，提供 `initialize`、`ping`、`tools/list`、`tools/call`。暂不提供自动 OAuth discovery。
- 认证：允许账号的 `read:user` Bearer Token（不可限制为仅公开资源）；令牌只放 `Authorization` 请求头。MCP 不依赖模型密钥。站点管理员需勾选「开放原生 MCP 接口」和需要的工具组。
- **机会点工具**：`search_opportunities` 按名称或编号查找；`prepare_opportunity` 只准备草稿，按后台配置和账号权限工作。草稿必须用同一账号打开网页复核并点击确认，才走原来的创建及审批流程；MCP 无法代替人工确认。
- **业务查询组**：`search_customers`、`get_opportunity`、`get_opportunity_review`、`search_leads`、`get_lead`、`search_work_items`、`get_work_item`、`search_work_tasks`、`search_orders`。查询调用原有数据范围判定，搜索结果分页，不返回联系方式、收货地址、订单付款或原始日志。

## 下一阶段覆盖顺序

1. 客户 → 机会点 → 线索 → 工作事项 → 工作任务：补齐查询、表单 Schema/字典、准备新增与更新、动作结果与记录链接。
2. 产品仓库 → 方案与发布版本 → BOM → 物料和库存 → 询价报价 → 订单 → 装箱：逐项复用原服务、字段、权限和业务校验。
3. 审批、任务正式下达、发版、订单确认等独立登记为业务动作。不能由通用 `update(status)` 代替；外部副作用、权限变更、批量和不可逆操作应有独立的授权/复核与防重复执行。

表单预填、导入、反馈等之前的聊天功能不再呈现，原会话数据保留。本次没有数据库结构迁移，不更改已有 REST API 行为。
