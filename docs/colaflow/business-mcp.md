# ColaFlow 原生业务 MCP

这个接口直接调用 ColaFlow 的 Go 业务服务，和 Google MCP Toolbox for Databases 无关。没有 SQL、任意 URL、数据库连接串或任意 CRUD 权限。站内业务助手与外部客户端共用同一工具注册、权限校验和执行器；其他原有的表单预填、批量导入与跟进仍用原来链路，不在这批 MCP 工具中。

## 开通

在「站点管理 → AI 服务设置 → 业务 AI 助手」配置允许账号，勾选「开放机会点后端工具」。外部客户端另勾选「开放原生 MCP 接口」，默认关闭。站内模型调用仍取现有 AI 服务设置；外部 MCP 工具不调用站内模型，也不需要 TokenHub 密钥。

- MCP URL：`<ColaFlow 根地址>/api/v1/colaflow/mcp`
- 传输：Streamable HTTP，JSON 响应，不提供独立 SSE 连接。握手支持 `2025-11-25`、`2025-06-18` 和 `2025-03-26`；实现 `initialize`、`ping`、`tools/list`、`tools/call`。没有自动 OAuth discovery。
- 认证：给允许账号创建可读取私有资源的 `read:user` 个人访问令牌，在客户端设置 `Authorization: Bearer <TOKEN>`，不要把令牌写到 URL 或客户端共享文件。只在可信 HTTPS 入口使用。
- `search_opportunities` 按名称或编号查找，沿用现有数据权限。
- `prepare_opportunity` 准备新建草稿，返回缺项/候选值，或返回仅本人可复核的链接。需要原有新建机会点权限。开启网页、用相同账号登录，在复核页点击确认，才调用原有的创建/审批流程。复核有效期 15 分钟；同一草稿重复确认不会重复创建。MCP 不提供跳过人工复核的确认工具。

## 本机验收

1. 完整构建，开启机会点后端工具；从任意页面说「帮我新建一个机会点，名称叫 AA」，不跳页，先看到名称和缺项。指定实际客户、品牌、类型之后才有确认按钮，确认后检查机会点审批状态。
2. 另开话题查询同名已有机会点；用不同账号验证只返回可见记录。
3. 外部 MCP 用允许账号的 Bearer Token 做 initialize、tools/list，再调用上述两个工具。关掉 MCP 开关后，外部被拒绝，网页助手仍能用。
4. 检查外部新建草稿链接须由同一账号确认，令牌本身不能直接写入。MCP 不支持配置式 SQL，未改变原有 ColaFlow REST API。
