-- ColaGitPLM 默认创建审批流程初始化（一级「直属上级审批」）
--
-- 目标：
--   为已真正接入 CreateBusinessWithApproval 的 ODM 主业务对象各创建一条
--   启用中的默认审批流程，单节点、审批人类型 initiator_manager（直属上级）。
--
-- 对象清单必须与 services/odm/business_object_registry.go 的 approvalObjects
-- 保持一致（customer / supplier / brand / lead / project / requirement /
-- project_task / material）。注册表新增或移除对象时，本文件同步修改。
--
-- 安全约束：
--   1. 目标表为 odm_approval_definition，字段与迁移 v412 一致。
--   2. DefinitionJSON 结构对应 services/odm 的 ApprovalFlowSpec：
--      {"steps":[{"name":"直属上级审批","approver":{"type":"initiator_manager"}}]}
--   3. 可重复执行：已存在同 code 流程、或该业务对象已有启用流程时不再插入。
--   4. 不覆盖、不停用、不修改管理员已有的自定义流程。
--   5. 全部插入在一个事务内，任一句失败即整体回滚。
--   6. created_by / updated_by 取当前库中第一个可用的系统管理员帐号。
--
-- 执行方式（MySQL 8.0.16+，InnoDB）：
--   mysql --default-character-set=utf8mb4 -u <user> -p <db> < odm_default_approval_flows.sql
-- 执行前请停止应用（流程定义缓存 / 服务层唯一性校验均为运行时读取）。
-- 任意语句报错：不要加 --force，直接断开连接或 ROLLBACK，不要执行后续语句。

SET NAMES utf8mb4;

-- 守卫表：任一校验不成立时 CHECK 失败，整批立即停下（不要继续执行剩余语句，
-- 直接 ROLLBACK 或断开连接）。临时表只存在于当前会话，重复执行前会先删除。
DROP TEMPORARY TABLE IF EXISTS `_cg_approval_guard`;
CREATE TEMPORARY TABLE `_cg_approval_guard` (
	`check_name` VARCHAR(100) PRIMARY KEY,
	`ok` INTEGER NOT NULL CHECK (`ok` = 1)
) ENGINE=InnoDB;

-- 守卫 1：必须存在可用的系统管理员作为流程的操作人。
INSERT INTO `_cg_approval_guard` (`check_name`, `ok`)
SELECT 'admin_operator_exists',
	CASE WHEN EXISTS (SELECT 1 FROM `user` WHERE `is_admin` = 1 AND `is_active` = 1 AND `prohibit_login` = 0) THEN 1 ELSE 0 END;

START TRANSACTION;

-- customer：客户
INSERT INTO `odm_approval_definition`
	(`code`, `business_object_code`, `name`, `description`, `definition_json`,
	 `version`, `enabled`, `created_by`, `updated_by`, `created_at`, `updated_at`)
SELECT
	'default_manager_approval_customer', 'customer', '客户创建审批', '默认流程：发起人的直属上级审批',
	'{"steps":[{"name":"直属上级审批","approver":{"type":"initiator_manager"}}]}',
	1, 1, `operator`.`id`, `operator`.`id`, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
FROM (SELECT `id` FROM `user` WHERE `is_admin` = 1 AND `is_active` = 1 AND `prohibit_login` = 0 ORDER BY `id` LIMIT 1) AS `operator`
WHERE NOT EXISTS (SELECT 1 FROM `odm_approval_definition` WHERE `code` = 'default_manager_approval_customer')
	AND NOT EXISTS (SELECT 1 FROM `odm_approval_definition` WHERE `business_object_code` = 'customer' AND `enabled` = 1);

-- supplier：供应商
INSERT INTO `odm_approval_definition`
	(`code`, `business_object_code`, `name`, `description`, `definition_json`,
	 `version`, `enabled`, `created_by`, `updated_by`, `created_at`, `updated_at`)
SELECT
	'default_manager_approval_supplier', 'supplier', '供应商创建审批', '默认流程：发起人的直属上级审批',
	'{"steps":[{"name":"直属上级审批","approver":{"type":"initiator_manager"}}]}',
	1, 1, `operator`.`id`, `operator`.`id`, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
FROM (SELECT `id` FROM `user` WHERE `is_admin` = 1 AND `is_active` = 1 AND `prohibit_login` = 0 ORDER BY `id` LIMIT 1) AS `operator`
WHERE NOT EXISTS (SELECT 1 FROM `odm_approval_definition` WHERE `code` = 'default_manager_approval_supplier')
	AND NOT EXISTS (SELECT 1 FROM `odm_approval_definition` WHERE `business_object_code` = 'supplier' AND `enabled` = 1);

-- brand：品牌
INSERT INTO `odm_approval_definition`
	(`code`, `business_object_code`, `name`, `description`, `definition_json`,
	 `version`, `enabled`, `created_by`, `updated_by`, `created_at`, `updated_at`)
SELECT
	'default_manager_approval_brand', 'brand', '品牌创建审批', '默认流程：发起人的直属上级审批',
	'{"steps":[{"name":"直属上级审批","approver":{"type":"initiator_manager"}}]}',
	1, 1, `operator`.`id`, `operator`.`id`, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
FROM (SELECT `id` FROM `user` WHERE `is_admin` = 1 AND `is_active` = 1 AND `prohibit_login` = 0 ORDER BY `id` LIMIT 1) AS `operator`
WHERE NOT EXISTS (SELECT 1 FROM `odm_approval_definition` WHERE `code` = 'default_manager_approval_brand')
	AND NOT EXISTS (SELECT 1 FROM `odm_approval_definition` WHERE `business_object_code` = 'brand' AND `enabled` = 1);

-- lead：线索
INSERT INTO `odm_approval_definition`
	(`code`, `business_object_code`, `name`, `description`, `definition_json`,
	 `version`, `enabled`, `created_by`, `updated_by`, `created_at`, `updated_at`)
SELECT
	'default_manager_approval_lead', 'lead', '线索创建审批', '默认流程：发起人的直属上级审批',
	'{"steps":[{"name":"直属上级审批","approver":{"type":"initiator_manager"}}]}',
	1, 1, `operator`.`id`, `operator`.`id`, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
FROM (SELECT `id` FROM `user` WHERE `is_admin` = 1 AND `is_active` = 1 AND `prohibit_login` = 0 ORDER BY `id` LIMIT 1) AS `operator`
WHERE NOT EXISTS (SELECT 1 FROM `odm_approval_definition` WHERE `code` = 'default_manager_approval_lead')
	AND NOT EXISTS (SELECT 1 FROM `odm_approval_definition` WHERE `business_object_code` = 'lead' AND `enabled` = 1);

-- project：机会点
INSERT INTO `odm_approval_definition`
	(`code`, `business_object_code`, `name`, `description`, `definition_json`,
	 `version`, `enabled`, `created_by`, `updated_by`, `created_at`, `updated_at`)
SELECT
	'default_manager_approval_project', 'project', '机会点创建审批', '默认流程：发起人的直属上级审批',
	'{"steps":[{"name":"直属上级审批","approver":{"type":"initiator_manager"}}]}',
	1, 1, `operator`.`id`, `operator`.`id`, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
FROM (SELECT `id` FROM `user` WHERE `is_admin` = 1 AND `is_active` = 1 AND `prohibit_login` = 0 ORDER BY `id` LIMIT 1) AS `operator`
WHERE NOT EXISTS (SELECT 1 FROM `odm_approval_definition` WHERE `code` = 'default_manager_approval_project')
	AND NOT EXISTS (SELECT 1 FROM `odm_approval_definition` WHERE `business_object_code` = 'project' AND `enabled` = 1);

-- requirement：客户需求
INSERT INTO `odm_approval_definition`
	(`code`, `business_object_code`, `name`, `description`, `definition_json`,
	 `version`, `enabled`, `created_by`, `updated_by`, `created_at`, `updated_at`)
SELECT
	'default_manager_approval_requirement', 'requirement', '客户需求创建审批', '默认流程：发起人的直属上级审批',
	'{"steps":[{"name":"直属上级审批","approver":{"type":"initiator_manager"}}]}',
	1, 1, `operator`.`id`, `operator`.`id`, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
FROM (SELECT `id` FROM `user` WHERE `is_admin` = 1 AND `is_active` = 1 AND `prohibit_login` = 0 ORDER BY `id` LIMIT 1) AS `operator`
WHERE NOT EXISTS (SELECT 1 FROM `odm_approval_definition` WHERE `code` = 'default_manager_approval_requirement')
	AND NOT EXISTS (SELECT 1 FROM `odm_approval_definition` WHERE `business_object_code` = 'requirement' AND `enabled` = 1);

-- project_task：工作任务
INSERT INTO `odm_approval_definition`
	(`code`, `business_object_code`, `name`, `description`, `definition_json`,
	 `version`, `enabled`, `created_by`, `updated_by`, `created_at`, `updated_at`)
SELECT
	'default_manager_approval_project_task', 'project_task', '工作任务创建审批', '默认流程：发起人的直属上级审批',
	'{"steps":[{"name":"直属上级审批","approver":{"type":"initiator_manager"}}]}',
	1, 1, `operator`.`id`, `operator`.`id`, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
FROM (SELECT `id` FROM `user` WHERE `is_admin` = 1 AND `is_active` = 1 AND `prohibit_login` = 0 ORDER BY `id` LIMIT 1) AS `operator`
WHERE NOT EXISTS (SELECT 1 FROM `odm_approval_definition` WHERE `code` = 'default_manager_approval_project_task')
	AND NOT EXISTS (SELECT 1 FROM `odm_approval_definition` WHERE `business_object_code` = 'project_task' AND `enabled` = 1);

-- material：物料
INSERT INTO `odm_approval_definition`
	(`code`, `business_object_code`, `name`, `description`, `definition_json`,
	 `version`, `enabled`, `created_by`, `updated_by`, `created_at`, `updated_at`)
SELECT
	'default_manager_approval_material', 'material', '物料创建审批', '默认流程：发起人的直属上级审批',
	'{"steps":[{"name":"直属上级审批","approver":{"type":"initiator_manager"}}]}',
	1, 1, `operator`.`id`, `operator`.`id`, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
FROM (SELECT `id` FROM `user` WHERE `is_admin` = 1 AND `is_active` = 1 AND `prohibit_login` = 0 ORDER BY `id` LIMIT 1) AS `operator`
WHERE NOT EXISTS (SELECT 1 FROM `odm_approval_definition` WHERE `code` = 'default_manager_approval_material')
	AND NOT EXISTS (SELECT 1 FROM `odm_approval_definition` WHERE `business_object_code` = 'material' AND `enabled` = 1);

-- 守卫 2：8 个业务对象每个都必须有且仅有一条启用流程（新插入或管理员已配置）。
INSERT INTO `_cg_approval_guard` (`check_name`, `ok`)
SELECT 'all_objects_have_one_enabled_flow',
	CASE WHEN (
		SELECT COUNT(*) FROM (
			SELECT `business_object_code`
			FROM `odm_approval_definition`
			WHERE `enabled` = 1
				AND `business_object_code` IN
					('customer', 'supplier', 'brand', 'lead', 'project', 'requirement', 'project_task', 'material')
			GROUP BY `business_object_code`
			HAVING COUNT(*) = 1
		) AS `ready`
	) = 8 THEN 1 ELSE 0 END;

COMMIT;

-- 初始化后校验 1：每个纳入审批的业务对象都必须恰好有一条启用流程。
-- 8 行、每行 enabled_count = 1 才算配置成功；count = 0 表示被跳过
-- （已存在启用流程或同 code 流程，属预期），> 1 表示库中存在重复启用流程，需人工处理。
SELECT
	`objects`.`business_object_code`,
	`objects`.`object_name`,
	COUNT(`d`.`id`) AS `enabled_count`,
	MAX(`d`.`code`) AS `flow_code`,
	MAX(`d`.`version`) AS `flow_version`
FROM (
	SELECT 'customer' AS `business_object_code`, '客户' AS `object_name`
	UNION ALL SELECT 'supplier', '供应商'
	UNION ALL SELECT 'brand', '品牌'
	UNION ALL SELECT 'lead', '线索'
	UNION ALL SELECT 'project', '机会点'
	UNION ALL SELECT 'requirement', '客户需求'
	UNION ALL SELECT 'project_task', '工作任务'
	UNION ALL SELECT 'material', '物料'
) AS `objects`
LEFT JOIN `odm_approval_definition` AS `d`
	ON `d`.`business_object_code` = `objects`.`business_object_code` AND `d`.`enabled` = 1
GROUP BY `objects`.`business_object_code`, `objects`.`object_name`
ORDER BY `objects`.`business_object_code`;

-- 初始化后校验 2：逐条确认流程 JSON 只有一个 initiator_manager 节点。
-- 期望返回 8 行，且每行 steps = 1、approver_type = 'initiator_manager'。
SELECT
	`code`,
	`business_object_code`,
	`version`,
	`enabled`,
	JSON_LENGTH(JSON_EXTRACT(`definition_json`, '$.steps')) AS `steps`,
	JSON_UNQUOTE(JSON_EXTRACT(`definition_json`, '$.steps[0].name')) AS `step_name`,
	JSON_UNQUOTE(JSON_EXTRACT(`definition_json`, '$.steps[0].approver.type')) AS `approver_type`
FROM `odm_approval_definition`
WHERE `business_object_code` IN
	('customer', 'supplier', 'brand', 'lead', 'project', 'requirement', 'project_task', 'material')
	AND `enabled` = 1
ORDER BY `business_object_code`;

-- 初始化后校验 3：确认同一业务对象没有被插入多条启用流程（期望 0 行）。
SELECT `business_object_code`, COUNT(*) AS `enabled_count`
FROM `odm_approval_definition`
WHERE `enabled` = 1
	AND `business_object_code` IN
		('customer', 'supplier', 'brand', 'lead', 'project', 'requirement', 'project_task', 'material')
GROUP BY `business_object_code`
HAVING COUNT(*) > 1;
