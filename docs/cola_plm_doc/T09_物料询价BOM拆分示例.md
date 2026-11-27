# T09 示例：按 BOM 明细拆分物料询价任务（仅供参考，不会自动写入数据库）

系统不会预置任务分类或 Schema，本文件只给验收用的参考配置。

## 1. 任务分类与 Schema

后台「任务分类」新建 `material_quote`（名称「物料询价」）。在 `/-/admin/odm/schemas` 为该分类新建草稿，粘贴下面的 Schema，校验 → 发布 → 设为当前版本：

```json
{
  "type": "object",
  "additionalProperties": false,
  "required": ["material_id"],
  "properties": {
    "material_id": {"title": "物料 ID", "x-control": "number", "type": "integer",
      "x-auto-fill": true, "x-fill-source": {"type": "relation", "path": "requirement.bom.material.id"}},
    "material_code": {"title": "物料编码", "x-control": "text", "type": "string",
      "x-auto-fill": true, "x-fill-source": {"type": "relation", "path": "requirement.bom.material.material_code"}},
    "version_id": {"title": "配置版本 ID", "x-control": "number", "type": "integer",
      "x-auto-fill": true, "x-fill-source": {"type": "relation", "path": "requirement.bom.product_version.id"}},
    "bom_quantity": {"title": "BOM 用量", "x-control": "text", "type": "string",
      "x-auto-fill": true, "x-fill-source": {"type": "relation", "path": "requirement.bom.quantity"}}
  }
}
```

可用路径：`requirement.bom.id`、`.quantity`、`.unit`；`requirement.bom.material.{id,material_code,material_name,specification,model,unit}`；`requirement.bom.product_version.{id,version_code,version_name,branch_name}` 及 `.product.*`。同一个 Schema 不能同时使用 `requirement.lead.*` 和 `requirement.bom.*`，两者是互不关联的多条来源集合，保存或生成时会提示调整。

`requirement.lead.product_version` 的含义不变，仍指线索旧版的单一产品版本，不会改成多值。

## 2. 行动项模板

在「物料询价」需求分类的行动项模板中加入一项，`task_type` 填 `material_quote`，例如：

```json
{"key": "bom_quote", "title": "物料询价", "task_type": "material_quote", "suggested_role": "采购", "due_offset_days": 5}
```

这一项会按勾选的 BOM 明细拆分，每条明细生成一个任务，标题为「物料询价-物料名」。同一模板中使用其他任务分类的行动项照常只生成一个任务。

## 3. 登记

在线索详情「产品方案」点「发起物料询价」，进入登记页 `/odm/requirements/new?lead_id=X&inquiry=1`。「待询价 BOM 明细」卡片列出线索绑定的产品仓库中你有权查看的配置版本的正式 BOM，物料询价状态为「未询价」的明细默认勾选。选择「物料询价」分类后保存即可。
