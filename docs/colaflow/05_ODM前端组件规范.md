# ODM 前端组件规范

2026-12-02 · 依据 [03 第 2、3 项](03_美源演示准备专项开发任务.md)、[04 开发方案](04_美源演示准备专项开发方案.md) 和 [PRD §8.3](ColaFlow_产品需求规格书_PRD.md#83-odm-列表详情与左侧菜单)

新做或改造的 ODM 列表页、详情页和表单页，必须用本文列出的组件，不再在页面里另写一套。组件都放在 `templates/odm/components/`，样式写在组件自带的内联 `<style>` 里，改模板即可生效，不用重建前端。

组件样板页：`/-/admin/odm/ui-kit`，仅站点管理员可进，入口在管理后台侧栏「高级技术工具 → ODM 组件样板」。页面用写死的示例数据，不读写数据库。改完组件后在这里切换白天、黑夜主题各看一遍。

## 1 通用规则

- **内容宽度。** 前台独立列表和详情的外层共用 `content_width_style`：最大 1440px，左右最少各留 24px，600px 及以下各留 12px。标准列表用 `odm-project-list-container`，其他独立列表在页面根节点加 `odm-standard-list`，详情仍用 `odm-standard-detail`。不要在单页另设容器宽度或横向留白；详情的 75/25 分栏在容器内部，不受影响。
- **颜色。** 只用 `web_src/css/themes/theme-gitea-light.css` 和 `theme-gitea-dark.css` 都定义了的 `--color-*` 变量，不写 `#hex`、`rgb()`、`white` 或带固定色的渐变，`var()` 不带回退值。不在页面上覆盖 `--color-text`、`--color-primary` 等主题变量，不写 `color-scheme: light`。常用对应：正文 `--color-text`，次要文字 `--color-text-light-2`，卡片底 `--color-box-body`，表头和浅底 `--color-box-header`，分隔线 `--color-secondary`，主色 `--color-primary`，主色按钮上的文字 `--color-primary-contrast`，主色浅底 `--color-primary-alpha-10`，逾期 `--color-orange`，错误 `--color-red`，成功 `--color-green`，状态浅底 `--color-{green,orange,red}-badge-bg`，阴影 `--color-shadow`，遮罩 `--color-overlay-backdrop`。
- **样式位置。** 组件样式写在组件模板的内联 `<style>`。页面只补本页特有的布局，同样遵守颜色规则。`web_src/css/features/odm.css` 只放已有的全局类，改它需要重建前端。
- **CSP。** 内联 `<script>` 必须带 `nonce="{{ctx.CspScriptNonce}}"`，不写 `onclick`、`onchange` 等内联事件。确认框用 `data-odm-confirm="提示文字"`，下拉自动提交用 `data-odm-autosubmit`（需要触发表单校验时写 `="request"`），删除父元素用 `data-odm-remove-parent`。下拉选择后需要服务端按新选项重绘表单时（例如新建产品切换分类加载分类字段），在 `<select>` 上写 `data-odm-reload-get="目标地址"`：带上表单中已填的文本字段（不含 CSRF、文件和 `ext.` 扩展字段）跳转，不另写前端加载接口。这些属性由 `templates/odm/csp_events.tmpl` 统一绑定，`base/footer` 已引入。新的交互优先写成 `data-odm-*` 钩子并在 `csp_events` 里按事件委托绑定，同时在该文件头注释里登记写法；逻辑放在模板里，这样改完不用重建前端。
- **Flash。** 处理完重定向时写 `ctx.Flash.Error(msg)` 或 `ctx.Flash.Success(msg)`，不带第二个参数；当前请求直接渲染页面时写 `ctx.Flash.Error(msg, true)`。页面用 `{{template "base/alert" .}}` 显示。
- **列表筛选、分页和返回。** 筛选用 GET 表单，不带 `page` 字段，搜索或清除后回到第 1 页。翻页由 `list_pagination` 按当前查询参数生成链接，只替换页码参数，筛选条件保留。列表处理函数调用 `rememberListQuery`，详情处理函数调用 `assignListReturnURL`，详情页的返回链接用 `.ListReturnURL`，从详情回到列表时保留原来的筛选和页码。
- **列头筛选与排序。** 独立列表的筛选和排序只放在 URL 和列表返回 cookie（上限 2KB，超出不记，参数名须在 `allowedListQueryKeys` 白名单里）：`q=关键字` 为工具栏关键字检索，`limit` 为每页条数，`f_<列>=值`（可重复，多选为「任一」），`f_<列>=__empty__` / `__nempty__` 为空 / 不为空，`fmin_<列>` / `fmax_<列>` 为范围，`sort=<列>` 升序、`sort=-<列>` 降序，`f_<列>=__all__` 表示取消该列默认筛选看全部。列能否筛选、排序由业务对象字段表 `odm_business_object_column` 的 `filterable`、`sortable` 决定，操作符按 `ListOperatorsForFieldType`（Schema 的 `OperatorsForFieldType`，文本类在列表里另加「包含」）。拼进 SQL 的列名只来自字段表登记或源码里写好的条件构造器，请求参数只用来查找已登记的列 key，未登记的 key、值和操作符一律忽略。旧的状态 / 阶段 / 类型下拉和产品库排序下拉已去掉，任务列表保留范围页签。
- **空状态。** 列表区分三种情况：当前页越界（给「返回第一页」）、有筛选无结果（给「清除搜索」）、本来没有数据（可给新建入口）。待办、日历、附件和跟进都要有空状态文字。
- **字号与界面大小。** 新写的 ODM 字号和列表行距写成 `calc(N * var(--odm-px))`，N 为原像素值。`--odm-px` 由 `density_style` 定义，大号为 `1px`，中号、小号按比例缩小。
- **批量与导出。** 勾选、全选、计数和未勾选提示由 `csp_events` 绑定（`data-odm-batch`、`data-odm-select-all`、`data-odm-batch-count`；打开选人弹窗的按钮写 `data-odm-batch-requires="odm-batch-form"`，未勾选时拦下），页面不写脚本。
- **调整负责人统一「点按钮→弹窗选人」。** 客户、线索、机会点的负责人和任务处理人，单条和批量都用 `owner_picker`；编辑表单里负责人只读显示，新建表单保持原样。选人脚本在 `csp_events`（`data-odm-owner-*`），不写内联事件。批量路由复用对应的单条按钮权限和单条服务，逐条校验数据权限；失败原因只在 Flash 里列前 5 条。
- **客户详情的「客户联系人」卡片。** 放在客户详情主栏的「联系人」页签：表格列出姓名/职务、邮箱、电话、备注，主联系人带绿色「主联系人」标签；新增和编辑用 `<dialog class="modal-dialog">`（`show-modal`，每个联系人一个编辑弹窗，不用脚本回填），删除用 `data-odm-confirm`，非主联系人带「设为主联系人」按钮。操作区按 `$.MenuNav.HasPerm "odm:customer:contact-manage"` 显示。侧栏「联系信息」只显示主联系人摘要和地址。客户联系人没有独立列表页和菜单。
- **组织用户管理与离职弹窗。** 组织用户管理页在 `/-/admin/users`，模板 `admin/odm/organization` 套 `admin/layout_head` 管理后台布局和后台侧栏，并高亮当前页；主体仍是 `admin/odm/organization_body`（脚本仍是 `odm-organization.ts`，人员行带 `data-user-id`）。非站点管理员进入时，后台侧栏只保留其有权限的入口（至少「组织用户管理」）。「办理离职」按钮放在人员列表工具栏（「新增账户」左侧），有 `odm:admin_users:resign` 即显示，不必先勾选；弹窗是页面内的 `<dialog class="modal-dialog">`，脚本内联并带 CSP nonce，列表项用 DOM 构建、不拼 HTML。钉钉通讯录开启时部门树仍只读，人员多选框保持可勾选。没有 `odm:admin_users:manage` 时写操作按钮带 `disabled`。审批流程、打印模板等 `/odm` 下的系统管理页仍使用「系统管理」业务侧栏。
- **弹层定位。** 列头筛选面板、工具栏下拉（导出）和列设置面板一律 `position:fixed`，由 `csp_events` 的 `bindListGrid` 按按钮在屏幕上的位置摆放：右边与按钮右边对齐，靠左放不下时改为与按钮左边对齐；按钮下方放不下而上方放得下时，改到按钮上方打开。不要再用 `position:absolute` 挂在卡片里，否则会被列表卡片 `odm-project-table-card` 的 `overflow:hidden` 或表格滚动容器裁掉。同一时间只开一个弹层；点弹层外面、按 Esc、页面滚动（弹层自己的滚动除外）或窗口缩放时关闭。新增同类下拉时写成 `<details>`，把选择器加进 `bindListGrid` 的 `menuMatch`、`panelSelector`、`menuSelector`，不另写定位脚本；弹层的 `z-index` 用 40。
- **按钮尺寸。** 业务页面与管理后台用 `odm/components/button_style`，由 `density_style` 在共同页头加载。标准按钮用 32 / 30 / 28 px（大 / 中 / 小，实际由密度比例计算）；small / tiny / mini 保留各自的紧凑级别，纯图标按钮为正方形。页头同组文字按钮在宽屏用等宽网格，窄屏自动换行；不在各详情页重新指定 padding、字号或返回按钮尺寸。颜色、权限、禁用和导入导出位置维持不变。
- **离开页面确认。** 站点全局对没有 `ignore-dirty` 类的表单做「未保存修改，离开前确认」检查（Gitea 的 `are-you-sure`）。筛选、搜索、每页条数、列设置、批量操作这类只做跳转的表单不是编辑，必须在 `<form>` 上写 `ignore-dirty`。`list_pagination`、`list_columns`、`list_th`、`list_toolbar` 的搜索框和 `list_batch` 已经写好。带 `data-odm-autosubmit` 的下拉和带 `data-odm-reload-get` 的下拉，`csp_events` 在提交或跳转前会自动给所属表单加上 `ignore-dirty`，页面不用再写。真正的编辑表单不加，保留未保存提醒。
- **统一组件，不逐页写。** 列表的工具栏、关键字检索、列头排序与筛选、底部分页、列设置、批量操作和导出，全站只有一套，来自上面的 `list_*` 组件，页面只提供数据（`ListGrid`、`ListToolbar`、`ListColumns`、`ListBatch`、`ListPager`）。不要在某个页面单独写筛选下拉、分页条或列设置。需要新控件或新写法时，先改组件并同步更新本文和样板页，所有列表同时生效；列头筛选面板按字段类型在 `list_th` 里分支，页面不按字段写。
- **列与字段登记。** 新增或调整列表列时，先在 `services/odm/business_object_column.go` 用 `RegisterObjectColumns` 登记业务字段（`column_key` 就是业务表的列名，字段类型、能否筛选、能否排序、选项都写在这里；启动时由 `SyncBusinessObjectColumns` 同步到表 `odm_business_object_column`），再在列表的 `RegisterListColumns` 里用 `Field` 引用。关联、计算、子查询列用 `RelatedTextFilter`、`SubqueryTextFilter`、`ColumnFilter` 等条件构造器。字段表本期没有维护页面。
- **扩展字段只走 Schema。** 产品、产品版本、物料、工作事项和任务的扩展字段，定义放在 `odm_schema_definition`，值整段存在记录自己的 `ext_json`，并记录 `schema_version`；不再新增键值对形式的属性表（早期属性库已由迁移 v452 删除）。表单用 `schema/form_fields`，详情用 `schema/value`，没有启用 Schema 的分类只显示和保存通用字段。业务页面不单独标出扩展字段。
- **个人偏好。** 列显示和顺序存 `user_setting` 的 `odm.list.<code>.columns`，每页条数存 `odm.list.<code>.page_size`（详情页的多个表格共用一个 code）。保存接口只挂 `reqSignIn`，不登记按钮、不挂 `ReqPerm`（见 [06 规范](06_菜单与按钮权限开发规范.md) 第 6 节）。新增允许保存的 code 要登记到 `listPageCodes` 或 `RegisterListColumns`。
- **页面位置。** 业务页面放在前台 `/odm/...`，用业务侧栏，按菜单和按钮授权。系统级配置（组织与钉钉、业务对象注册、业务事件、数据权限、角色、菜单资源、审批实例管理、组件样板）留在管理后台 `/-/admin`，用后台布局和后台侧栏，不迁到 `/odm`。组织用户管理在 `/-/admin/users`，按菜单 `admin_users` 授权。
- **维护。** 新增或修改组件，同一次提交里更新本规范和样板页（`templates/admin/odm/ui_kit.tmpl` 及 `routers/web/odm/ui_kit_admin.go` 的示例数据）。

## 2 组件清单

### 页头

| 组件 | 用途 | 参数 / 上下文 | 引用写法 | 当前引用页面 |
|---|---|---|---|---|
| `page_header` | 内容页顶部的细线框页头，形式对齐管理后台的 `ui top attached header` 与 `ui attached segment`。标题在细线框内，可选说明或详情摘要在下方同一组线框里，右侧可放操作和返回链接。不吸顶。 | 传页面上下文 `.`，只输出样式。页面根节点无需额外 class。标题栏写 `ui top attached header flex-left-right odm-page-head`，标题用 `h1.odm-page-head-title`，右侧操作用 `odm-page-head-actions`。有说明或详情摘要时再写 `ui attached segment odm-page-head-desc`，说明用 `odm-page-desc`；没有说明则不要输出这段。颜色只用主题变量。 | `{{template "odm/components/page_header" .}}`，放在 `base/head` 之后。标题和按钮写在页面里。 | 样板页的列表、详情和表单示例；前台列表、详情和表单内容页（不含工作台、演示页和美源车间） |

### 列表

| 组件 | 用途 | 参数 / 上下文 | 引用写法 | 当前引用页面 |
|---|---|---|---|---|
| `list_style` | 紧凑列表的筛选工具栏、表格和分页样式。页头用 `page_header`，不要再写面包屑。列表的新建按钮放在工具栏，不放在页头（产品库除外）。 | 传页面上下文 `.`。页面根节点加 `odm-project-list-page odm-compact-list-page`，工具栏用 `odm-list-toolbar`、`odm-list-toolbar-form`、`odm-list-toolbar-actions`、`odm-list-count` | `{{template "odm/components/list_style" .}}`，放在 `base/head` 之后，并同时引入 `page_header` | 客户库、物料库、品牌库、机会点、线索、工作事项、工作任务列表 |
| `list_empty` | 列表空状态 | `Icon`、`Title`、`Desc`；可选 `ActionHref`/`ActionLabel`/`ActionIcon` 主操作，`SecondaryHref`/`SecondaryLabel` 次操作 | `{{template "odm/components/list_empty" (dict "Icon" "octicon-people" "Title" "暂无客户" "Desc" "…" "SecondaryHref" .ListClearURL "SecondaryLabel" "清除搜索")}}` | 同上 7 个列表 |
| `list_pagination` | 表格底部分页条，与头部工具栏分开，**始终显示**（只有一页或没有数据也显示）。左侧「共 N 条 · 第 X / Y 页」，中间页码（总页数大于 1 才有），右侧每页条数下拉（10 / 20 / 50 / 100，默认 20）。每页条数是个人显示偏好，存 `user_setting` 的 `odm.list.<code>.page_size`，下拉带 `data-odm-autosubmit`，提交到 `POST /odm/list-page-size/{code}`（登录即可，不登记按钮），保存后回第 1 页并带 `limit`。解析顺序：合法的 URL `limit`、已保存的值、20。 | dict：`Pager`（`*ListPager`，独立列表由 `publishListPager` 发布为 `.ListPager`，详情页的多个表格各用 `newListPager` / `paginateList` 取得自己的 `*ListPager`）；可选 `Label`（分页条的 aria-label） | `{{template "odm/components/list_pagination" (dict "Pager" .ListPager "Label" "客户列表分页")}}`。详情页多个表格共用一份每页条数（code 为详情类型，如 `customer_detail`），各表用自己的页码参数（如 `contact_page`），翻一个表不影响其他表；多页签共用 `page` 参数，页签链接不带页码。 | 所有前台独立列表、详情页分页页签与整表读取的表格 |
| `list_columns` | 列设置：按钮只显示齿轮图标（`octicon-gear`），名称写在 `title` 和 `aria-label`「列设置」。勾选要显示的列，每列右侧用置顶、上移、下移、置底四个按钮立即调整顺序，可恢复默认。列偏好是个人显示偏好，存 `user_setting` 的 `odm.list.<code>.columns`，提交到 `POST /odm/list-columns/{code}`，不登记按钮 | 页面上下文里的 `.ListColumns`（`odm_service.ResolveListColumns` 的结果，处理函数调用 `publishListTools` 发布）。表头写 `{{range .ListColumns.Visible}}<th>{{.Label}}</th>{{end}}`；单元格在 `range` 里按 `.Key` 写富内容，其余列写 `{{$v := call $c.Text $item}}` | 放在 `odm-list-toolbar-actions` 第一项：`{{template "odm/components/list_columns" .}}` | 客户库、物料库、线索、工作任务、订单管理 |
| `list_batch` | 由工具栏左侧挂载的批量操作区，零勾选时不显示；勾选后出现计数、适用操作、单条编辑和取消选择。右侧导出仍提交同一批量表单。 | 上下文 `.ListBatch`；行勾选保持 `name="ids" form="odm-batch-form"`，表头保持 `data-odm-select-all="odm-batch-form"`；服务端权限和参数上限不变。 | 由 `list_toolbar` 内部调用，不要再在页面另放一条。 | 支持批量选择的 ODM 独立列表 |
| `list_toolbar` | 统一工具栏。左侧同一槽位：零勾选显示搜索与已生效筛选/排序，至少一条勾选切换到操作，不清除原筛选；取消最后一条或取消全选时恢复筛选。右侧图标区位置不变，新建、导入、导出、刷新、列设置照常可用。 | `.ListGrid`、`.ListToolbar`、`.ListBatch`、`.ListColumns`。编辑仅勾选一条且有权限时可用，走原编辑弹窗。 | 卡片第一项引入 `{{template "odm/components/list_toolbar" .}}`，不另加批量条。 | ODM 独立列表 |
| `list_th` | 列头单元格：标签、排序 / 筛选状态小图标、右侧小箭头面板。面板顶部升序、降序（可排序的列），下面按字段类型渲染筛选：文本 / 多行文本为「包含」输入框；枚举 / 多选枚举 / 人员 / 布尔为搜索框（选项超过 6 个）+ 全选 + 选项复选；数字 / 日期 / 日期时间为范围；可空列另有「空(未填写)」「不为空」；底部取消 / 确定。只能排序一列，再点另一列的排序会替换。面板提交 GET，保留其他参数并回到第 1 页。不可筛也不可排的列只输出普通表头 | `dict`：`Grid`（`$.ListGrid`）、`Key`（列 key）、`Label`、可选 `Class` | 配置列：`{{range .ListColumns.Visible}}{{template "odm/components/list_th" (dict "Grid" $.ListGrid "Key" .Key "Label" .Label)}}{{end}}`；固定表头：逐列写 `{{template "odm/components/list_th" (dict "Grid" $.ListGrid "Key" "status" "Label" "状态")}}` | 同 `list_batch` |
| `owner_picker` | 负责人/处理人变更弹窗（点按钮→弹窗选人）。搜索框按姓名、用户名或邮箱查 `/odm/people/search`，只列在职、账号启用且允许登录的个人账号；选中后才能提交。可带「原负责人保留为团队人员」选项（默认勾选） | `dict`：`ID`、`Title`、`Context`（可选）、`Label`（如「负责人」「处理人」）、`Action`、`Submit`；单条用法传 `Csrf`（弹窗自带隐藏表单），批量用法传 `Form "odm-batch-form"`；`KeepTeam true` 显示保留选项，提交字段为 `owner_id`、`keep_in_team` | 打开按钮写 `class="show-modal" data-modal="#<ID>"`，弹窗放在页面末尾：`{{template "odm/components/owner_picker" (dict …)}}` | 客户、线索、机会点详情的「调整负责人」，任务详情的「指派任务/调整处理人」，以及上述列表的批量操作 |
| `linked_grid_style` | 左侧为可选中的主表，右侧加载关联表。窄屏上下排列。关联表复用列表工具栏与分页，增改操作复用标准弹窗。 | 页面容器 `data-odm-linked-grid`，左表链接以 `data-odm-linked-key` 标识记录，右栏容器为 `data-odm-linked-panel`。相同 GET 地址支持请求头 `X-ODM-Linked-Grid: panel`，返回含 `data-odm-linked-content` 的右栏片段，其值为选中记录的键。普通 GET 渲染整页。 | 引用 `{{template "odm/components/linked_grid_style"}}`。左侧链接保留真实地址，当前记录链接标注 `aria-current="true"`。 | 数据字典，样板页展示固定记录。 |

固定列的列表可省略 `.ListColumns`。通过 `.ListToolbar.SearchSelect` 在同一搜索表单中加入一个下拉筛选，选择后提交当前关键字。通过 `.ListToolbar.ModalActions` 让工具栏按钮打开同页标准弹窗。只提供 `.ListBatch.ExportAllURL` 时，导出菜单仅展示全部筛选结果。

### 详情

- 业务详情统一为全宽头部和下方 75% / 25% 布局。头部放标题、动作、少量关键信息和已有指标；左边第一个页签固定「详细资料」，之后放关联列表；右边放团队、待办、审批和关联摘要，有数据再显示。窄屏先主栏后侧栏。
- 引用 `odm/components/detail_shell_style`，页面根加 `odm-standard-detail`，头部 `odm-detail-top`，内容 `odm-layout odm-detail-grid`，两个子区仍用 `odm-layout-main` / `odm-layout-side`。既有 `?tab=` 继续可用，默认打开详细资料。页面内已一起加载的数据可用 `odm/components/detail_local_tabs`，保留原锚点、浏览器返回和列表分页。

| 组件 | 用途 | 参数 / 上下文 | 引用写法 | 当前引用页面 |
|---|---|---|---|---|
| `detail_compact_style`（`templates/odm/`） | 紧凑详情的页签、摘要行和面板间距。页头改用 `page_header`，标题和操作在细线框标题栏，编号等摘要放在下方说明段，不要再写面包屑或圆角渐变页头。 | 页面根节点加 `odm-project-detail-page odm-compact-detail`；摘要用 `odm-detail-meta`，页签用 `odm-tab-menu` | 放在页面自己的 `<style>` 之后：`{{template "odm/detail_compact_style" .}}`，并同时引入 `page_header` | 客户详情、线索详情、工作事项详情、工作任务详情、物料详情 |
| `detail_blocks_style` | 侧栏信息行、跟进、附件、指标卡的共用样式 | 传 `.`，每页引用一次 | `{{template "odm/components/detail_blocks_style" .}}` | 客户详情、线索详情、工作事项详情、工作任务详情、物料详情 |
| `side_row` | 侧栏「标签：值」一行 | `Label`、`Value`；可选 `Empty`（默认「未填写」）。值里有链接时在页面里直接写同类名的行 | `{{template "odm/components/side_row" (dict "Label" "负责人" "Value" $owner)}}` | 客户详情、线索详情、工作事项详情、工作任务详情、物料详情 |
| `business_tasks_sidebar` | 仅展示有权限的关联任务，空列表不渲染；无写操作 | 行列表：`ID`、`Title`、`Status`、`Assignee`、可见的 `RequirementID` 与 `Requirement`；样板行可传 `ID=0` 不跳转 | `{{template "odm/components/business_tasks_sidebar" .BusinessExecutionTasks}}` | 线索、工作事项、机会点、产品和方案详情 |
| `lead_followup_fields` / `requirement_followup_fields` | 跟进字段片段，由业务页或任务表单提供外层 form、CSRF、提交按钮 | 事项版传 `Requirement` 和 `RequirementFollowupTypes`；可传 `Posted` 回显提交值 | `{{template "odm/components/lead_followup_fields" .}}` | 原单据详情、任务内办理区 |
| `followup_item` | 一条跟进或进展记录 | `Time`、`Author`、`Type`、`ContactPerson`、`StatusText`、`Content`、`NextStep`、`MailHref`、`ConversionText`，缺省的不显示 | `{{template "odm/components/followup_item" (dict "Time" (DateUtils.AbsoluteShort .CreatedAt) "Author" $author "Content" .Content)}}` | 线索详情、工作事项详情 |
| `attachment_list` | 附件区块 | `Title`；`Items` 每项要有 `ID`、`Name`、`Size`、`UploaderName`、`CreatedAt`；`HrefPrefix` 为含 `AppSubUrl` 的下载前缀，后面拼 `ID`；可选 `ManageHref`/`ManageLabel`、`Empty` | `{{template "odm/components/attachment_list" (dict "Title" "工作事项附件" "HrefPrefix" (print (AppSubUrl) "/odm/work-items/" .Requirement.ID "/attachments/") "Items" .RequirementAttachments)}}` | 工作事项详情 |
| `metric_card` | 指标卡，值为空显示「—」 | `Label`、`Value`；外层用 `<div class="odm-metric-grid">` 排列 | `{{template "odm/components/metric_card" (dict "Label" "预计金额" "Value" .Lead.ExpectedAmountText)}}` | 线索详情 |

### 表单、待办、日历

| 组件 | 用途 | 参数 / 上下文 | 引用写法 | 当前引用页面 |
|---|---|---|---|---|
| `form_style` | 表单提示、错误和错误字段边框；可选通用的表单分组、自适应栅格、下拉样式及底部操作区 | 传 `.`；提示用 `odm-form-hint`，出错字段加 `field error`；启用分组布局时表单加 `ui form odm-form odm-form-layout`，分组及标题用 `odm-form-section` / `odm-form-section-title`，一行字段放入 `odm-form-grid`，底部保存与取消用 `odm-form-actions`。窄屏单列，随大中小及主题变化。 | `{{template "odm/components/form_style" .}}` | 物料录入、维护与工程变更内添加物料；线索详情、工作事项详情、工作任务详情、物料详情及后台账户编辑页仍可仅用提示和错误样式 |
| `form_alerts` | 表单顶部的错误和提示 | `Error`、`Hint`，都可为空 | `{{template "odm/components/form_alerts" (dict "Error" .ErrorMsg "Hint" "…")}}` | 线索详情、工作事项详情、工作任务详情、物料详情 |
| `todo_list` | 待办列表，逾期项标橙色 | `Title`、可选 `TitleID`、`Desc`、`MoreHref`（不带 `AppSubUrl`）、`MoreLabel`；`Items` 为 `[]*odm_service.TodoItemView`；`EmptyTitle`、`EmptyDesc` | `{{template "odm/components/todo_list" (dict "Title" "待办任务" "Items" .DetailTodos "EmptyTitle" "暂无待办任务")}}` | 工作台、线索详情、工作事项详情 |
| `calendar` | 服务端渲染的月历和当月事件列表 | `Title`；`View` 为 `*odm_service.CalendarView`；`NavBase` 为带 `?` 或 `&` 结尾的当前地址，组件在后面拼 `cal=YYYY-MM`；可选 `Empty`。不传 `View` 显示「暂无日历数据」 | `{{template "odm/components/calendar" (dict "Title" "日程" "View" .DetailCalendar "NavBase" .CalendarNavBase)}}` | 工作台、线索详情、工作事项详情 |
| `schema/form_fields` | 分类 Schema 扩展字段表单（物料、产品、产品版本、工作事项、任务共用）。九种控件；数字字段有单位时在输入框右侧显示；`url` 渲染 `type="url"` 输入框 | `Fields` 为 `[]*odm_service.SchemaFormField`，可选 `Disabled` | `{{template "odm/schema/form_fields" (dict "Fields" .ProductExtSection.Fields)}}` | 新建/编辑产品与版本、派生、升级、物料表单、工作事项、任务 |
| `schema/value` | 扩展字段详情值：普通值直接输出（数字已带单位），`url` 字段输出 `target="_blank" rel="noopener noreferrer"` 链接。空值由调用方显示「未填写」 | `*odm_service.CatalogExtValue` 或 `*odm_service.RequirementExtValue`（`Value`、`Link`） | `{{if .Value}}{{template "odm/schema/value" .}}{{else}}未填写{{end}}` | 产品详情（主档、当前版本、正式发布快照）、物料详情、工作事项详情、任务详情 |
| `step_nav` | 多步表单的步骤导航（T34 线索创建）：已完成步骤打勾，当前步骤高亮并带 `aria-current="step"`，可跳转的步骤渲染为链接。样式写在组件内联 `<style>`，只用主题变量 | `Steps` 为步骤列表，每项含 `Index`、`Title`、`State`（`done` / `current` / `pending`）和可选 `Href`（含 `AppSubUrl`）；可选 `Label`（导航的无障碍名称） | `{{template "odm/components/step_nav" (dict "Steps" .Steps "Label" "创建线索步骤")}}` | 创建线索（三步草稿）、组件样板 |
| `requirement_category_fields` | 工作事项分类决定的内容块：「发起字段」卡片和「任务计划」卡片。服务端渲染全部启用分类，未选分类的 `fieldset` 带 `disabled hidden`，只提交所选分类；空提示按实际渲染的分类块判断。变更性质（分类固定）显示跳过原因和原工作事项已跳过的计划；草稿模式不显示手工添加行。样式写在组件内联 `<style>`，只用主题变量，根节点 `display:contents`，卡片仍是表单网格的直接子项 | 全部用 `dict` 传入：`Mode`（`draft` / `register` / `change`）、`Part`（`all` / `ext` / `process`）、`SelectedID`、`SelectedName`、`ExtSections`、`ExtLoadError`、`ProcessSections`、`ProcessLoadError`、`People`（行动项负责人候选）、`SourceHeritage`（变更时的原工作事项版本与跳过项，可为 nil）。分类下拉需带 `data-odm-category-select`；`Part` 为 `ext` 或 `all` 时会输出未选分类提示 | `{{template "odm/components/requirement_category_fields" (dict "Mode" "register" "Part" "all" "SelectedID" .Form.RequirementTypeID "SelectedName" $name "ExtSections" .RequirementExtSections "ExtLoadError" "" "ProcessSections" .RequirementProcessSections "ProcessLoadError" "" "People" .ProcessTeamPeople "SourceHeritage" nil)}}` | 登记工作事项（新增）、线索草稿首批工作事项、组件样板 |
| `requirement_category_switch` | 与上一组件配套的带 nonce 切换脚本：选择分类时只启用并显示所选分类的发起字段和任务计划，未选分类的块被禁用，不会提交；其他已填内容保持不变。每页引用一次；页面没有分类下拉（变更性质）时不做任何事。钩子均为 `data-odm-category-*`（`select`、`hint`、`name`、`ext-card`、`process-card`、`ext`、`process`、`ext-empty`、`process-empty`、`reload`） | 无参数 | `{{template "odm/components/requirement_category_switch"}}` | 登记工作事项（新增）、线索草稿首批工作事项、组件样板 |

### 审批（APR-04）

「我的审批」列表（`/-/approvals`）采用并列页签「待我审批」「我发起的」「我已办理」，下方只渲染选中页签的 ODM 列表表格、空状态和公共分页。用 GET 参数 `tab` 确定视图，默认待我审批；切换页签从第一页开始，翻页和调整每页条数保留当前页签。从列表进入详情时，详情的「我的审批」链接返回原页签和页码。后台的审批实例管理不使用这三个个人范围。

审批详情（`/-/approvals/{id}`、`/-/admin/odm/approvals/{id}`）统一为三段式：审批头 → 只读送审单据 → 底部吸附操作区，不再用详情的 75/25 分栏和侧栏表单。数据由 `routers/web/odm/approval_shell.go` 的 `approvalShellView` 整理好，模板不再判断权限：按钮只按服务端 `odm_service.ApprovalAllowedActions` 的结果渲染。单据只从提交时冻结的送审快照渲染，不读当前业务数据；渲染器按 `(document_type, schema_version)` 白名单选择（`odm_service.ApprovalSnapshotRenderer`，目前只有 `business_sections` v1 → `sections_v1`），未登记的格式只提示，不猜测。

| 组件 | 用途 | 参数 / 上下文 | 引用写法 | 当前引用页面 |
|---|---|---|---|---|
| `approval_shell_style` | 三段式审批页的全部样式（`.odm-approval-*`），768px 以下单列 | 传 `.`，每页引用一次 | `{{template "odm/components/approval_shell_style" .}}` | 审批详情、组件样板 |
| `approval_header` | 审批头：返回入口、标题与状态、关键信息、节点进度、可展开的流转记录（`<details>`，无脚本） | `approvalShellView`：`Eyebrow`、`BackURL`、`InstanceID`、`Title`、`StatusText`、`StatusTone`（pending/approved/returned/stopped）、`Meta`、`Nodes`（`State` 为 done/current/pending/stopped）、`History`、`HistoryOpen` | `{{template "odm/components/approval_header" .ApprovalShell}}` | 审批详情、组件样板 |
| `approval_document` | 只读送审单据。无快照显示「历史审批无送审快照」；快照无法读取或格式未登记时显示提示 | `approvalShellView`：`Snapshot`、`Renderer`、`SnapshotError`、`BusinessURL`。渲染器模板放在 `templates/odm/approval/doc_<renderer>.tmpl`，新增格式时同时登记白名单 | `{{template "odm/components/approval_document" .ApprovalShell}}` | 审批详情、组件样板 |
| `approval/doc_sections_v1`（`templates/odm/`） | `sections_v1` 渲染器：字段网格（`Wide` 占整行）、明细表（`Truncated` 时提示）、附件清单（名称与大小，不含文件版本，待 FILE-01） | `*odm_service.ApprovalSnapshot` | 由 `approval_document` 引用，页面不直接引用 | 审批详情 |
| `approval_actions` | 底部操作区：意见框（最多 500 字）、同意 / 退回，转办与加签各一张 `<details>` 表单（`person_picker_dialog` 单选，原因必填），发起人的重新提交与撤回。退回、转办、加签原因必填，同意选填；每张表单带 `request_id` 与 `assignment_version`，重复提交只生效一次 | `Actions`（`approvalShellActions`）、`Csrf`（传 `.CsrfTokenHtml`）。管理员视图 `Admin` 为真时只有管理员通过 / 退回，意见必填。T34 线索评审：团队确认节点只有「知悉并确认」（`ApproveLabel`），负责人节点为同意 / 退回；`ResubmitLink` 非空时以「到线索草稿修改并重新提交」链接代替重新提交表单，`WithdrawLabel` 改写撤回标题（「撤回本轮评审」）；管理员视图不显示通过 | `{{template "odm/components/approval_actions" (dict "Actions" .ApprovalShell.Actions "Csrf" .CsrfTokenHtml)}}` | 审批详情、组件样板 |

### 侧栏

`templates/base/odm_sidebar.tmpl` 是前台业务左侧菜单，由 `base/head` 在 `ctx.RootData.ODMSideGroup` 有值时自动渲染，页面不需要引用。菜单项来自菜单资源和账号授权，组件本身不判断权限。收展状态存在 cookie `odm_sidebar`。管理后台侧栏在 `templates/admin/navbar.tmpl`，沿用同类外观，整栏收展状态存在 `odm_admin_sidebar`。后台按六组描述导航，当前页所在组默认展开，无可见入口的组不渲染。新增后台入口时在该模板的对应分组配置中添加，并由处理函数设置 `PageIsAdmin…` 标记。

### 外观（主题与界面大小）

头像菜单的「外观」分区由 `routers/web/odm/theme.go` 提供：`MenuNavigation` 发布 `ODMThemeMenu`、`ODMSizeMenu` 和 `ODMUISize`，`templates/base/head_navbar.tmpl` 渲染。主题在站点启用 `gitea-auto` 时显示白天、黑夜、跟随系统三项，否则显示单个切换按钮；界面大小显示「大 / 中 / 小」三个按钮。表单都提交到 `POST /-/odm-theme`（`theme=` 或 `size=`），主题保存到个人主题，界面大小保存到 `user_setting` 的 `odm.ui.size`（大号不保存），然后回到原页面。菜单里的 `<button class="item">` 已去掉浏览器原生按钮底色，与链接项一致。

| 组件 | 用途 | 参数 / 上下文 | 引用写法 | 当前引用页面 |
|---|---|---|---|---|
| `density_style` | 界面大小：定义 `--odm-px`，中号、小号缩小基础字号。大号是现有样式，`<html>` 不带 `data-odm-size` | 无参数；`<html data-odm-size="medium|small">` 由 `base/head` 按 `ODMUISize` 输出 | `base/head` 已引入，页面不需要引用 | 全站 |

### 打印模板

| 组件 | 用途 | 参数 / 上下文 | 引用写法 | 当前引用页面 |
|---|---|---|---|---|
| 打印页 `writePrintPage`（`routers/web/odm/print_template.go`） | 业务单据打印。按打印对象的启用模板（默认优先）渲染一张 A4 独立页面，不套站点布局；响应头 CSP 为 `default-src 'none'; style-src 'unsafe-inline'; img-src 'self' data:`，不能运行脚本，用浏览器打印或另存为 PDF | 打印对象在 `services/odm/print_template.go` 用 `registerPrintObject` 注册：`Code`、`Name`、`Fields`（编辑页字段说明）、`Sample`（示例数据）。模板只读取该对象整理好的字符串结构，例如订单的 `OrderPrintDoc` | 路由写 `odm.ReqPerm("odm:<page>:<object>-print"), odm.PrintDocument("<object>")`；详情页按钮 `target="_blank"` 链到打印路由 | 订单详情「打印订单确认单」 |
| 模板编辑页 `print_template_form` | 系统管理「打印模板」的新建和编辑。保存时 bluemonday 清理脚本和事件属性，并用示例数据试渲染；预览用 `<iframe sandbox="allow-same-origin">` | `.Form`、`.PrintObjects`、`.PrintObject` | 页面模板 | 打印模板 |

## 3 后端辅助函数

| 位置 | 函数 | 用法 |
|---|---|---|
| `routers/web/odm/list_query.go` | `rememberListQuery(ctx, path, cookie)` | 列表处理函数里调用。保存当前筛选到 cookie，并设置 `ListClearURL`、`ListFirstPageURL`、`ListKeywordClearURL` 给空状态用。只保存 `allowedListQueryKeys` 里的参数和列头筛选参数（`f_*`、`fmin_*`、`fmax_*`，列名只含小写字母、数字、下划线），长度超过 2KB 不保存。 |
| 同上 | `assignListReturnURL(ctx, path, cookie)` | 详情处理函数里调用，设置 `ListReturnURL`。 |
| 同上 | `listReturnCookie*` 常量 | 每个列表一个 cookie，如 `odm_list_customers`。新列表在这里加常量。 |
| `routers/web/odm/list_tools.go` | `publishListTools(ctx, code, basePath, actions...)` | 列表处理函数里调用。发布 `ListColumns` 和 `ListBatch`；按钮按各自的 `perm` 过滤，持有 `odm:<code>:export` 时加导出按钮。 |
| 同上 | `runListBatch(ctx, listPath, verb, apply)`、`listBatchIDs`、`batchOwnerOrBack` | 批量路由：读取 `ids`（最多 200），逐条调用单条服务，汇总成功数和前 5 条失败原因，回到原列表。`batchOwnerOrBack` 读取弹窗选中的 `owner_id`，人员是否在职可用由服务逐条再校验。 |
| 同上 | `listBatchAction{Picker, PickerLabel, KeepTeam}` | 需要选人的批量按钮：`Picker` 为真时按钮打开 `owner_picker`，`KeepTeam` 加「保留为团队人员」选项。 |
| `routers/web/odm/list_export.go` | `exportList(ctx, code, listPath, title, loader)` | 「导出所选」（POST，重新取同一页同一筛选，再按勾选过滤）和「导出全部筛选结果」（GET，最多 5000 条）。只导出当前账号可见的列。 |
| 同上 | `showListImport`、`listImportTemplate`、`runListImport` | 导入页、导入模板下载和导入执行。有效行直接导入，未导入的行在页面列出行号和原因。 |
| `services/odm/list_columns.go` | `RegisterListColumns(code, objectCode, cols...)`、`AllowedListColumns`、`ResolveListColumns`、`SaveListColumnPreference` | 列定义（`Key`、`Label`、`Default`、`Fixed`、`Perm` 列权限、`Text` 导出文本，`Field` 引用业务对象字段 `column_key`，`Filter`/`FilterType`/`FilterOptions` 为关联、计算、子查询列的条件构造器，`Scale` 为金额等输入倍率）、权限过滤和个人列偏好。固定表头的列表（机会点、工作事项、品牌、供应商、分类、产品）在 `routers/web/odm/list_columns_static.go` 登记，全部是默认列，不提供列设置。 |
| `services/odm/list_filter.go` | `BuildListGrid`、`ListGrid.Spec()`、`RelatedTextFilter`、`SubqueryTextFilter`、`ColumnFilter`、`ListOperatorsForFieldType` | 解析列头筛选和排序参数，生成表头面板、chip 和 `odm_model.ListSpec`（条件 + 排序列）。SQL 列名只来自字段定义或源码登记的构造器，请求里的参数名只用于找列。 |
| `routers/web/odm/list_grid.go` | `listGrid(ctx, code, path, defaults)`、`publishListToolbar(ctx, spec, grid, batch)`、各列表的 `*Grid` 和 `*Toolbar` | 列表处理函数、导出和分页共用同一个 `*Grid(ctx)`，三者筛选一致。`defaults` 为 URL 未指定该列时的默认筛选（客户、物料状态默认只看启用；任务「待我处理」「我发起的」默认待处理与进行中）。 |
| `models/odm/list_spec.go` | `ListSpec.Where`、`Order`、`OrderBy` | 列表查询的计数和取页都套 `Where`，取页用 `Order`（默认倒序列）或 `OrderBy`（自定义默认顺序），排序列之外用 id 兜底。 |
| `routers/web/odm/list_pager.go` | `resolveListPageSize`、`listPageNum`、`newListPager`、`publishListPager`、`paginateList`、`ListPageSizeSave` | 每页条数与分页条数据。`listPageCodes` 登记允许保存的 code；`paginateList` 对整表读取的数据在内存里切页并钳制页码，有 `Page`/`PageSize` 的服务直接用数据库分页。 |
| `services/odm/list_excel.go` | `BuildListWorkbook`、`ImportTemplateWorkbook`、`ImportCustomers`、`ImportSuppliers`、`ImportMaterials` | Excel 读写（`github.com/xuri/excelize/v2`）。单元格一律写成文本，不会写成公式。导入只新增，编码已存在的行不导入。 |
| `routers/web/odm/detail_agenda.go` | `assignDetailAgenda(ctx, todos, events, navBase)` | 详情页侧栏待办和日历。读取 `cal` 参数，设置 `DetailTodos`、`DetailCalendar`、`CalendarNavBase`。 |
| `services/odm/calendar.go` | `TodoItemView`、`CalendarEvent`、`CalendarView` | 待办和日历的视图结构。 |
| 同上 | `ParseCalendarMonth`、`BuildCalendarView` | 解析 `cal=YYYY-MM`，按周一开头排出月历。 |
| 同上 | `TodoItemsFromTasks`、`CalendarEventsFromTasks`、`CalendarEventsFromLeads`、`CalendarEventsFromRequirements`、`ProjectTasksFromRequirementTasks` | 把已有任务、线索、工作事项转换成待办和日历事件。 |
| 同上 | `LoadWorkbenchCalendar` | 工作台日历，按当前账号可读范围取数，每类最多 80 条。 |

## 4 不按本规范的页面

以下页面有意保留固定颜色：素材大图预览（`material_media_preview`）和物料视频占位块保持深色；钉钉「美源车间」页（`templates/odm/workshop/`）是封闭移动入口，固定浅色；`templates/odm/demo/` 是原型页，使用写死的演示数据和配色；打印页和打印模板内容（`services/odm/print_template_builtin.go` 及管理员保存的模板）是白纸打印稿，固定黑白配色；`base/head` 里公共登录页固定浅色。改造这些页面时另行确认。
