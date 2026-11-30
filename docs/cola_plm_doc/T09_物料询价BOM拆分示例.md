# T09 示例：按 BOM 明细拆分询价任务（仅供参考，不会自动写入数据库）

> 本示例用于核对历史 V1 的 BOM 询价。新增询价的商品明细来源和逐行负责人规则见 [详设 §27](系统详细设计说明书.md#27-线索商品清单与询报价技术设计) 和开发任务清单 T09 的 V2.16 条目。

系统启动时不会预置任务分类或 Schema，本文件只给验收用的参考配置，不会被系统读取。（「需求分类」页的「安装/补齐美源 V1 需求配置」由管理员手动执行，使用的是 `services/odm/config_init/meiyuan_v1/` 中的配置，不是本文件。）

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

这一项为每条勾选的 BOM 明细生成一个任务（`source_object=bom`，`source_id` 为 BOM 明细 ID，按明细 ID 排序），标题为「物料询价-物料名（版本标签）」，读不到版本时为「物料询价-物料名」；任务详情显示这条明细的物料、版本、用量、单位和关联询价单。物料、版本、用量等字段都取这条明细（已保存的取需求快照）。例如三个版本各勾选 5 条明细、三个版本共用同样 5 个物料，生成 15 个任务。一个模板只能有一个按 `requirement.bom` 拆分的行动项，出现两个时生成会报错。其他任务分类的行动项照常只生成一个任务。

## 3. 登记

在线索详情「产品方案」点「发起物料询价」，进入登记页 `/odm/requirements/new?lead_id=X&inquiry=1`。「待询价 BOM 明细」卡片列出线索绑定的产品仓库中你有权查看的配置版本的正式 BOM，物料询价状态为「未询价」的明细默认勾选。物料已有进行中的询价单时，明细照常可以勾选，旁边提示「将关联已有询价单 X」。选择「物料询价」分类后保存即可。

## 4. 任务与询价单（t114u）

- 询价单是产品工程侧的独立对象，可以直接从物料详情「发起询价」或产品「发起询价」新建。同一物料同时只能有一张进行中（`processing`）的询价单，服务端在事务里加物料行锁校验，不再提供「确认再建一张」。
- 供应商、报价修订、比价和有效单价只在询价单里维护（`odm_material_inquiry` 和 `odm_material_inquiry_supplier`）。询价单详情可以添加供应商、为每个供应商录入报价（再次录入就是新的修订），「报价比较与有效单价」按各供应商最新报价排序，「设为有效单价」选定一条。有效单价必须是 CNY 报价、金额大于 0、未过有效期，并且是该供应商的最新修订；该供应商再次报价后，原来的选定会被清除。询价单要先选定有效单价才能改为「已完成」；重新开启时，如果同一物料已有其他进行中的询价单，会被拒绝。
- 物料的「询价状态」跟随询价单：新建或重新开启时为「询价中」，完成时为「已完成」。
- 生成询价任务时，任务记录 `material_inquiry_id`：物料已有进行中的询价单就关联它，没有就新建一张询价单（主题为任务标题，暂无供应商）再关联。同一物料的多条明细（同一需求内或不同需求里）的任务都指向同一张进行中的询价单，上例只会有 5 张进行中的询价单，每张被 3 个任务引用。任务本身不录报价。
- 任务详情「关联询价单」显示询价单编号（可跳转）、状态和有效单价。只有关联的询价单已完成并选定有效单价，任务才能完成（两条完成路径都校验）。询价单完成时不会自动完成关联任务，由各任务处理人自行完成。取消或驳回任务不影响询价单。
