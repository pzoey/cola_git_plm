# 系统内 AI 助手 MVP

## 开启试用

在「站点管理 → 配置 → AI 服务设置」配置并启用现有 TokenHub，默认模型须支持 OpenAI 兼容的 `chat/completions` 工具调用。同页的「AI 助手试用设置」单独保存用户数字 ID（逗号或空格分隔），并为「线索」勾选「新增跟进记录」。空名单默认不开放；列入名单也不会增加线索或团队权限。

默认仅把用户本次输入的要点和对象类型发送给模型；可显式选择带上线索名称和状态。不自动传客户资料、历史跟进、附件或页面 HTML。AI 日志保存本次发送的请求正文、模型响应正文（最多 1 MiB）、草稿、发起账号、耗时和失败原因。不会保存 HTTP 鉴权头、配置中的密钥或确认草稿的签名令牌。站点管理员可查看业务内容，测试时请避免将敏感资料提交给模型；生产使用前应明确访问和保留期限。已有的机会点评审设置不受影响。

## 人工验收

- 试用账号登录后右下角显示入口；未开通账号看不到。非线索页面显示暂不支持，不向模型发请求。
- 线索负责人、所属机会点负责人或团队成员打开线索详情，输入「客户确认先做两个色号，请记录」。可从「跟进记录 → AI 拟写跟进」或右下角进入；生成时核对线索和正文；此时跟进列表不应增加，丢弃也不增加。
- 只输入「帮我写个跟进」时，应收到追问而不是报错；不显示确认按钮，可在原输入框补充后再生成。日志显示「已回复，未生成草稿」。
- 点击「确认保存」后点「查看跟进记录」，应只新增一笔同样的正文，线索状态不变。确认重复请求不能再次创建。
- 只有查看权限的试用账号不能生成；取消开通、关闭动作、更改助手配置或预览超时后，已有预览不能保存到原线索或其他线索。
- 只调用 `propose_create`，其范围是一个对象 `lead_followup` 的 `content` 字段。Go 校验模型输出并将字段交给现有 `AppendLeadFollowup`。模型不能选择线索 ID、调用 API 或直接写库。

## 审计和消耗

在「站点管理 → 监控 → AI 日志」按场景 `assistant_lead_followup`、发起人 ID 检索。失败请求也会保留模型响应（只要网关有返回）；确认保存只更新同一条审计记录，不重复记一次模型请求。旧的摘要日志无法补回请求正文或响应。网关没有返回用量时视作未知，而非 0。

MySQL 按账号汇总示例（包含失败但网关返回了用量的调用；既不估算 token，也不计算费用）：

```sql
SELECT initiator_id, COUNT(*) AS audit_rows,
       COUNT(total_tokens) AS rows_with_usage, SUM(total_tokens) AS total_tokens
FROM (
  SELECT initiator_id,
         CAST(NULLIF(JSON_UNQUOTE(JSON_EXTRACT(
              IF(JSON_VALID(response_payload), response_payload, '{}'), '$.usage.total_tokens'
         )), 'null') AS UNSIGNED) AS total_tokens
  FROM odm_ai_interaction
  WHERE scenario = 'assistant_lead_followup'
) AS usage_rows
GROUP BY initiator_id;
```

本次不增加新表或单独的页面 AI 配置，不含工作事项预填、附件、通用聊天或其他写入。后续动作可沿用同一入口和预览确认流程。
