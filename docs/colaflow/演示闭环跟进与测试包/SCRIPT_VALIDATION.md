# 本次脚本验证记录

> 2026-12-10 说明：02 脚本已删除属性库三张表的写入并改为向 `odm_customer_contact` 写客户主联系人，`tools/selfcheck_sql.py` 的预期同步改为 5 张主数据表（分类 3、供应商 2、客户 2、客户联系人 2、物料 6）；以下记录是改动前的结果，改动后没有重新运行脚本验证，也没有执行任何 SQL，使用前请在备份库上跑 01 预检。

日期：2026-11-20。原SQLite脚本逻辑验证依据仍为 main / 0c41a5c86399205bae2bb66c970ed781e2d3f88c；W03另依据 main / e3ca4e514dcacf6aaa1d6e1746dad11e3e2dc45d 的模型/迁移代码及用户提供的 MySQL 8.0.36 实测结构导出进行静态复核。

验证在临时SQLite结构样本中执行，临时文件结束后清除。样本保留本次SQL用到的真实字段、编码唯一/NOT NULL等必要约束；它不是完整Gitea数据库，也不模拟应用服务和Git。没有连接真实业务库或远程数据库。

| 脚本逻辑检查 | 结果 |
|---|---|
| 首次初始化六类主数据及分类属性，数量和值符合预期 | 通过 |
| 相同脚本重跑不重复创建、不覆盖旧值 | 通过 |
| 后段物料冲突时，前段新增客户也回滚 | 通过 |
| 管理员缺失/禁用时禁止全部基础资料写入 | 通过 |
| 现有表缺列时停止，不写部分资料 | 通过 |
| 未实现Requirement/快照/批次字段报告BLOCKED_SCHEMA | 通过 |
| 业务对象不存在时不出现空集合“全通过” | 通过 |
| 只读断言接受匹配的临时样本，拒绝错误BOM、派生SHA和收款合计 | 通过 |
| 用例SQL导入60条，重复导入仍60条，不生成已通过记录 | 通过 |
| 无真实结果时25/39/55三种验收集合都NOT_READY | 通过 |
| 未填实际构建SHA的登记模板被拒绝；无证据不能记PASS | 通过 |
| 用例依赖无环且按依赖排列 | 通过 |
| CGD1→CGD10单次替换，不把编码错误重复扩展 | 通过 |

机器可读输出见SCRIPT_VALIDATION.json；复现命令：python3 tools/selfcheck_sql.py。

**没有执行**：ColaFlow构建、完整安装/迁移、60条应用业务用例、HTTP权限请求、真实仓库/Commit/Tag、故障注入或MySQL实例测试。脚本验证通过不能作为应用验收通过。

MySQL版本要求8.0.16+、CHECK可执行、业务表InnoDB；本次只生成并静态核对，使用前在同版独立副本验证。其他SQL方言需单独适配。

## W03 数据库结构复核（2026-11-20）

| 复核项 | 结果 |
|---|---|
| MySQL 当前库结构统计 | 39 张表、449 个字段、171 条索引列记录；无物理外键 |
| mysql/01_preflight.sql 主数据字段 | 与本次实测表结构静态匹配 |
| mysql/02_seed_master_data.sql 写入目标 | 仅演示主数据及分类属性表；不负责创建业务表 |
| mysql/04_current_db_checks.sql | 当前模型字段静态匹配；DB-BOM-01 不证明精确 Workspace 批次 |
| mysql/05_target_schema_readiness.sql | 增加 W08 批次索引、W09 CAS、W10 恢复字段就绪检查 |
| CONS-01 / CONS-02 / REC-01 / REC-02 | 测试目录中存在，尚未执行 |

本次只读取用户提供的 schema 导出并静态复核 SQL，没有在 MySQL 实例执行预检、种子脚本、应用迁移或业务断言。W03 的字段核对不能替代 W08—W10 行为测试。

## T01 需求线索字段迁移（迁移 419，2026-11-27）

| 脚本 | 新增检查 |
|---|---|
| mysql、sqlite/05_target_schema_readiness.sql | TARGET-T01-REQ-LEAD-TABLE、TARGET-T01-REQ-LEAD-UNIQUE、TARGET-T01-LEAD-BRIEF-FIELDS、TARGET-T01-REQ-BRIEF-DROPPED |
| mysql、sqlite/04_current_db_checks.sql | DB-T01-REQ-LEAD-ORPHAN、DB-T01-REQ-LEAD-CUSTOMER、DB-T01-LEAD-PROJECT、DB-T01-LEAD-BRAND-CUSTOMER、DB-T01-LEGACY-LINK-BACKFILL，以及每条需求的关联线索数 |

这些检查只做了静态编写，尚未在 MySQL 或 SQLite 上执行。MANIFEST.json 中的 sha256 和字节数未随本次修改更新。
