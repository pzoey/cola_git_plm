# P03：产品详情与工程工作台

**目标：** 新建 ODM 产品工程工作台，作为产品详情及工程协作的统一入口。Gitea 仅作为底层 Git 引擎，保留并复用其 Repository、Branch、Commit、Tag、Release 等能力，不改造 Gitea 原生仓库页面。

## 一、产品工作台页面

1. 使用 `templates/odm/product_detail.tmpl` 实现产品工作台（现有模板基础上完善）。
2. 展示产品基本信息、动态属性、产品版本及关联工程仓库。
3. 提供产品编辑、产品复制等业务操作入口。
4. 提供产品版本列表，展示版本编号、名称、状态及对应 Branch。
5. 页面采用独立 ODM 路由和 Controller，不依赖 Gitea 原生仓库详情页模板。

## 二、工程资料与版本管理

1. 在产品工作台内提供工程资料浏览区域，支持目录、文件预览及文件类型图标。
2. 提供明显的文字型版本切换按钮，支持选择产品研发 Branch。
3. 展示当前分支的 Commit 记录，支持查看 Commit 详情。
4. 支持产品 Tag/Release 的正式版本查看及发布入口。
5. 不提供 PR、合并请求及多人代码协作工作流。
6. 隐藏 Gitea 原生仓库页面的普通用户入口，但保留底层 Git 能力及必要管理入口。

## 三、产品工程文件管理

1. 每个产品仓库固定维护 `info.md`，记录 ODM 产品及产品版本业务信息。
2. 每个产品研发 Branch 独立维护 `product_list.csv`，作为该分支的产品组成清单。
3. 产品创建、版本创建及相关业务信息变更时，维护对应的 `info.md`。
4. Tag/Release 对应的 Commit 必须固化当时的 `info.md` 和 `product_list.csv`。
5. 增加 `odm_product_version_bom` 对象，记录产品版本与 BOM 文件及其 Commit 快照的关联。
6. BOM 以 Git 中的 `product_list.csv` 为权威数据源，不建立相互独立的 BOM 数据副本。

## 四、产品工程业务功能

1. **物料清单（BOM）：** 读取当前 Branch 的 `product_list.csv`，提供查看及必要的维护操作。
2. **里程碑：** 复用 Gitea 原生 Milestone，作为产品工程进度管理入口，不使用仓库级 Projects。
3. **团队成员：** 支持成员添加、移除及权限管理，复用 Gitea 原生权限机制。
4. **产品复制：** 支持指定产品及研发 Branch 派生新产品，创建独立 Repository，默认私有，并建立新的 ODM 产品及版本关联。

## 五、验收要求

- 产品工作台独立运行，不依赖 Gitea 原生仓库详情页。
- 产品基本信息、动态属性及产品版本展示正确。
- 产品版本与 Gitea Branch 正确对应。
- 工程资料浏览、Commit 查看、Tag/Release 操作正常。
- `product_list.csv` 按 Branch 独立维护，正式发布后可以追溯历史快照。
- `info.md` 能够固化对应产品及版本业务信息。
- BOM 能够读取指定 Branch 或 Tag 对应 Commit 的组成清单。
- 产品复制后形成独立私有仓库及 ODM 产品记录。
- 团队成员管理与 Gitea 原生权限保持一致。
- 不破坏 Gitea 原生 Git 底层能力及数据结构。

**开发约束：** 优先复用 Gitea 原生 Model、Service、Git 操作及权限机制；ODM 页面独立实现业务交互；不重复实现 Git 功能，不改造 `templates/repo/*`，不擅自扩展 PLM、ERP 或通用元数据平台。