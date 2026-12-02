# 分类 Schema 标准初始化文件

本目录的 `*.json` 在服务启动时，以及在后台「分类 Schema」页点击「补齐标准初始化版本」时加载。数据库是运行时权威，这些文件只是标准基线。

加载规则：

- 按 `object_type` 和 `category_code` 找分类。分类不存在时跳过，不自动创建分类。
- 该分类已存在相同版本号时跳过。即使内容不同，也不覆盖数据库中的客户配置。
- 缺失的版本以「已发布、启用、来源 init」写入。分类尚无当前版本时，设为当前版本。

当前文件：

- 任务分类 `approval`、`work` 的 v1 空基线，不含扩展字段。
- 需求分类试点 `requirement_material_inquiry_v1.json`：「物料询价」V1，一个必填单选 `inquiry_type`（询价类型：首次询价 `first`、重新询价 `repeat`）。本文件不创建分类：只有在后台「需求类型」中新建编码为 `material_inquiry` 的分类后，启动时或在「分类 Schema」页点击「补齐标准初始化版本」才会写入 V1；该分类已有 V1（例如已在后台手工发布）时跳过。也可以把文件中 `schema` 部分复制到后台草稿中手工发布。

- 物料、产品、产品版本的标准基线（`category_code` 为 `*`）：`material_standard_v1.json`、`product_standard_v1.json`、`product_version_standard_v1.json`。启动时不加载；只在后台「分类 Schema」页点击「补齐标准初始化版本」时，写入对应类型（物料分类 / 产品分类）中**尚无任何该对象 Schema 版本**的启用分类，写入后设为当前版本。已有任何版本（含草稿）的分类视为客户配置，不改动。字段均为选填：
  - 产品：剂型 `dosage_form`（单选）、功效宣称 `efficacy_claims`（多选）、备案类别 `filing_category`（单选）、参考链接 `reference_url`（链接）。
  - 产品版本：配方编号 `formula_code`、净含量 `net_content`（数字，单位 g/mL）、保质期 `shelf_life_months`（整数，单位 月）、包材规格 `packaging_spec`、备案/注册编号 `filing_no`。
  - 物料：物料形态 `material_form`（单选）、INCI 名称 `inci_name`、CAS 号 `cas_no`、推荐添加量 `recommended_dosage`（数字，单位 %）、COA/MSDS 链接 `coa_url`（链接）。

其余需求分类按美源实际业务逐项确认后再加。

## 文件格式

```json
{
  "object_type": "requirement 或 task",
  "category_code": "分类稳定编码",
  "version": 1,
  "note": "版本说明",
  "schema": { "受控 JSON Schema，见下文": "" }
}
```

## Schema 写法（示例，非正式配置）

下面的字段只演示 9 种控件的写法，不是业务字段，不要直接作为正式配置发布。

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "additionalProperties": false,
  "required": ["sample_text"],
  "properties": {
    "sample_text": {"title": "示例单行文本", "x-control": "text", "type": "string", "maxLength": 100},
    "sample_note": {"title": "示例多行文本", "x-control": "textarea", "type": "string", "maxLength": 2000},
    "sample_qty": {"title": "示例数量", "x-control": "number", "type": "integer", "minimum": 0, "x-unit": "件"},
    "sample_date": {"title": "示例日期", "x-control": "date", "type": "string", "format": "date"},
    "sample_time": {"title": "示例日期时间", "x-control": "datetime", "type": "string", "format": "date-time"},
    "sample_flag": {"title": "示例是否", "x-control": "boolean", "type": "boolean"},
    "sample_level": {"title": "示例单选", "x-control": "select", "type": "string", "enum": ["a", "b"], "x-enum-labels": ["选项A", "选项B"]},
    "sample_tags": {"title": "示例多选", "x-control": "multi_select", "type": "array", "uniqueItems": true, "items": {"type": "string", "enum": ["x", "y"]}, "x-enum-labels": ["标签X", "标签Y"]},
    "sample_link": {"title": "示例链接", "x-control": "url", "type": "string", "maxLength": 500}
  }
}
```

规则：

- 顶层只允许 `$schema`、`type`、`title`、`description`、`additionalProperties`、`required`、`properties`；`type` 必须为 `object`，`additionalProperties` 必须为 `false`。
- 字段 key 以小写字母开头，只含小写字母、数字、下划线，最长 64 个字符，且不得与对象公共字段重名。
- 每个字段必须有 `title` 和 `x-control`，控件只有 text、textarea、number、date、datetime、boolean、select、multi_select、url 9 种，每种控件只接受上例中出现的关键字。
- 数字控件可选 `x-unit`（单位文本，最多 20 字），表单在输入框旁显示，详情显示为“数值 单位”；单位只用于显示，不参与换算和校验。
- `url` 控件的值必须以 `http://` 或 `https://` 开头且带主机名，默认最长 2000 字（`maxLength` 可调小）；详情页显示为新窗口打开的链接（`rel="noopener noreferrer"`）；启动条件只能对它使用 `is_empty` / `is_not_empty`。
- 文本中不允许 HTML、脚本或控制字符。不支持 `$ref`、`pattern`、`default`、条件组合等其他 JSON Schema 关键字。
- 同一分类中，已发布版本里出现过的 key 不能改为其他控件类型；需要不同类型时使用新 key。
