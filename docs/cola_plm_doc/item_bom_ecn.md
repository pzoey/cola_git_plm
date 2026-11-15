# P03 后续开发：物料管理、BOM 与工程变更管理

## 一、开发仓库

- 仓库：https://github.com/pzoey/cola_git_plm
- 分支：main
- 开发基线：每次开始先读取 GitHub 最新 main。
- 先读取 AGENTS.md、P03 需求文档及实际代码。
- 不根据旧对话中的代码猜测当前实现。

## 二、总体业务定位

建立统一的工程变更管理机制（Engineering Change Management）。

工程变更统一管理：
1. 工程资料变更：文件新增、替换、删除。
2. 业务数据变更：首先实现 BOM，后续可扩展其他工程业务数据。

统一操作：
创建工程变更 → 编辑 → 检查 → 提交。

Git Commit 是一次工程变更的提交凭证。

## 三、P03-10：物料管理（优先开发）

### 1. 业务规则

1. 物料采用数据库管理。
2. 每个物料档案只关联一个供应商。
3. 不同供应商供应的同类物料，建立不同物料记录。
4. 物料编码全局唯一。
5. 物料供应商关联现有供应商主数据。
6. 暂不建立多供应商供货关系。
7. 停用物料不能用于新增 BOM，但历史 BOM 必须保留其关联及历史信息。
8. 物料 CRUD 独立于工程变更 Commit，不要求每次物料主数据维护都产生 Git Commit。

### 2. 建议数据表：odm_material

- id
- material_code
- material_name
- category_id
- specification
- unit
- supplier_id
- supplier_material_code
- brand
- status
- remark
- created_at
- updated_at

要求：
- material_code 唯一。
- supplier_id 关联现有供应商主数据。
- 不重复存储供应商名称、联系方式等信息。
- 根据现有 Gitea ODM 模块规范实现 Model、Repository、Service、Controller、Template。
- 提供列表、新增、修改、删除。
- 删除前检查 BOM 引用；已经被 BOM 使用的物料禁止物理删除，应停用。

本阶段先完成物料管理及实际 CRUD 测试。

## 四、P03-11：BOM 数据模型

### 1. 核心原则

1. BOM 唯一权威数据源是数据库。
2. BOM 本身不设置独立版本号。
3. BOM 必须关联 product_version_id，而不是 product_id。
4. 每个产品研发版本（Branch）拥有自己的 BOM。
5. 产品版本派生新 Branch 时，默认复制来源版本的当前 BOM。
6. 不再使用 product_list.csv 作为 BOM 权威数据源。

### 2. odm_bom

建议字段：

- id
- product_version_id
- material_id
- quantity
- unit
- remark
- created_at
- updated_at

产品版本与物料建立关联，物料引用必须有效。

### 3. odm_bom_update_record

记录待提交的 BOM 业务变更。

建议字段：

- id
- product_version_id
- bom_id
- operation：create / update / delete
- before_data
- after_data
- update_status：pending / committing / committed / cancelled
- commit_sha
- created_by
- created_at

允许新增操作时 bom_id 为空。

BOM 编辑不得直接修改正式 odm_bom。

## 五、P03-12：BOM CRUD

实现：
- BOM 明细列表。
- 选择物料添加。
- 修改用量、单位、备注。
- 删除物料。
- BOM 变更预览。
- 待提交变更撤销。

所有编辑先生成 odm_bom_update_record。

物料选择只允许选择启用状态的物料。

## 六、P03-13：工程变更 Commit 集成

复用现有工程变更工作区和 Gitea 原生 Git Commit。

统一展示：
- 工程文件新增、替换、删除。
- BOM 新增、修改、删除。

提交流程：

1. 锁定工作区。
2. 校验文件变更。
3. 校验 BOM Update Record。
4. 检查 before_data 与当前正式 BOM 一致，防止并发覆盖。
5. 将相关记录标记 committing。
6. 执行 Git Commit。
7. Git 成功后，在 DB 事务中应用 BOM 变更。
8. Update Record 标记 committed。
9. 写入相同 commit_sha。
10. 完成工作区。

异常处理：
- Git 失败：BOM 正式数据不变，Update Record 恢复 pending。
- Git 成功、DB 失败：保留 committing 状态及 Commit SHA，支持幂等恢复。
- 不允许重复生成 Git Commit。
- 不允许覆盖其他工作区已经产生的 BOM 变更。

Git 与 DB 不具备天然原子事务，必须设计可靠的提交状态和恢复机制。

## 七、P03-14：产品正式发布

增加 odm_product_release。

建议字段：
- id
- product_version_id
- release_version
- git_tag
- commit_sha
- bom_snapshot
- released_by
- released_at

正式发布时：
1. 创建 Git Tag。
2. 创建 DB 发布记录。
3. 固定 Git Tag 和 Commit SHA。
4. 保存发布时的 BOM 快照。
5. 后续 BOM 变更不得影响历史发布快照。

## 八、开发执行顺序

第一轮只完成 P03-10 物料管理。

之后按 P03-11、P03-12、P03-13、P03-14 依次推进。

每一轮：
- 先读取实际代码。
- 明确具体修改文件。
- 给出完整可复制代码及 SQL。
- 用户负责粘贴、本地构建和测试。
- 根据实际构建错误修正。
- 更新 GitHub 中的开发任务文档。

不扩展元数据配置器、SOP 或其他暂不相关模块。