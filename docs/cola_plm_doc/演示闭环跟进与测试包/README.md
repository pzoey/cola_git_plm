# ColaGitPLM 演示闭环跟进与测试包

先读上级目录的[跟进事项清单](../01_演示闭环跟进事项清单.md)，再读[快速测试与实施说明](../02_快速测试与实施说明.md)。本目录只保存实施附件，不另立需求或设计基线。

目标：用真实系统完成需求→任务→工程审批/变更→发布→交付收款，并覆盖独立工程变更、同任务多次变更、升级、派生及历史追溯。

## 包含什么

| 文件/目录 | 用途 |
|---|---|
| ../01_演示闭环跟进事项清单.md | 7阶段、30个明确事项；映射评估F01—F29和测试ID |
| ../02_快速测试与实施说明.md | 执行顺序、角色/数据、全部60条用例和客户实施复用方法 |
| sql/sqlite/ | SQLite结构预检、基础数据、现状只读检查、目标结构阻塞检查 |
| sql/mysql/ | MySQL 8.0.16+对应脚本；未在MySQL实例运行验证 |
| sql/03_test_case_catalog.sql | 60条可查询的测试用例SQL；放在独立QA库，不能当应用迁移 |
| sql/06_qa_run_registration.sql.example | 每次构建的验收记录模板；未替换SHA时主动失败 |
| sql/07_qa_result_summary.sql | 快测、完整演示、客户交付三种结果汇总；缺用例不会假通过 |
| profiles/demo.json | 编码前缀、角色用户名、客户演示名称和逻辑对象编码 |
| profiles/test_cases.json | SQL用例定义的可维护数据源；由define_cases.py维护 |
| sample_files/v1、v2 | 可直接上传的四份工程资料样本；文件稿次不等于产品版本 |
| tools/build_sql.py | 离线生成SQL；不连接数据库；修改profile后运行 |
| tools/define_cases.py、render_case_guide.py | 维护用例JSON，并从JSON刷新说明书用例附录；变更后再运行build_sql.py |
| tools/selfcheck_sql.py | 临时SQLite结构样本中的SQL逻辑验证，不是应用验收 |
| contracts/message-event.schema.json | 门户消息信封的机器可读契约；操作说明见上级实施说明附录A |
| SCRIPT_VALIDATION.md | 本次脚本验证范围、结果和限制 |

## 直接开始

1. 按清单修复/补齐应用并在本地构建；现有main尚不能通过完整用例。
2. 用系统后台创建六个演示账号；修改profile中的admin用户名，重新生成SQL。
3. 在独立演示环境执行对应数据库的01预检及02基础数据脚本。
4. 在正式页面执行用例；SQL不会伪造Repository、Branch、Commit、Tag、审批或已完成状态。
5. 用04只读查询辅助核对，05识别尚未落地结构；在独立QA库登记实际测试结果。

只想快速操作时，可以直接看02说明和用例，不要求先建立QA记录库。

**准备好数据 ≠ 测试已通过。** 本次只验证SQLite种子/用例脚本在临时结构样本中的逻辑，没有运行完整ColaGitPLM业务，也没有连接生产或远程数据库。
