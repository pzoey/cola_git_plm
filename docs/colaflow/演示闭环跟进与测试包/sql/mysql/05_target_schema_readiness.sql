-- READ ONLY: candidate field names from SDD / follow-up design, not claimed as implemented.
-- READY_FOR_REVIEW means fields exist, not correctness. Approvals, board and delivery need final design adapters.
-- When final migration uses different names, update this script under that migration task. Never create columns here.
-- W08 requires workspace_uuid + a Workspace/status lookup index; W09 requires revision/hash for CAS.
-- W10 currently reuses commit_message/commit_sha/status; column presence does not prove recovery behavior.
SELECT 'TARGET-REQ' AS check_id, CASE WHEN (SELECT COUNT(DISTINCT column_name) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_project_requirement' AND column_name IN ('id','project_id','product_version_id','owner_id'))=4 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-TASK-SOURCE' AS check_id, CASE WHEN (SELECT COUNT(DISTINCT column_name) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_project_task' AND column_name IN ('source_type','source_id'))=2 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-WORKSPACE-SNAPSHOT' AS check_id, CASE WHEN (SELECT COUNT(DISTINCT column_name) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_commit_workspace' AND column_name IN ('task_id','task_code_snapshot','task_title_snapshot','task_source_type_snapshot','task_source_id_snapshot','task_linked_by','task_linked_at'))=7 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-BOM-BATCH' AS check_id, CASE WHEN (SELECT COUNT(DISTINCT column_name) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_bom_update_record' AND column_name IN ('workspace_uuid'))=1 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-APPROVAL-DELIVERY-BOARD' AS check_id, 'NEEDS_FINAL_SCHEMA_ADAPTER' AS result;

-- W08: field and index readiness. Legacy rows may remain NULL; new writes must be bound by Service.
SELECT 'TARGET-W08-BOM-BATCH-INDEX' AS check_id,
CASE WHEN EXISTS (
  SELECT INDEX_NAME
  FROM information_schema.STATISTICS
  WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='odm_bom_update_record'
  GROUP BY INDEX_NAME
  HAVING COUNT(DISTINCT CASE WHEN COLUMN_NAME = 'workspace_uuid' THEN COLUMN_NAME END)=1
) THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;

-- W09: optimistic concurrency fields; presence is not proof that CAS is correctly implemented.
SELECT 'TARGET-W09-WORKSPACE-CAS' AS check_id,
CASE WHEN (SELECT COUNT(DISTINCT column_name) FROM information_schema.columns
  WHERE table_schema=DATABASE() AND table_name='odm_commit_workspace'
  AND column_name IN ('workspace_revision','content_hash','frozen_revision','frozen_content_hash'))=4
THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;

-- W10: current recovery credentials are reused; this only checks the required columns exist.
SELECT 'TARGET-W10-WORKSPACE-RECOVERY' AS check_id,
CASE WHEN
  (SELECT COUNT(DISTINCT column_name) FROM information_schema.columns
   WHERE table_schema=DATABASE() AND table_name='odm_commit_workspace'
   AND column_name IN ('commit_message','commit_sha','status'))=3
  AND
  (SELECT COUNT(DISTINCT column_name) FROM information_schema.columns
   WHERE table_schema=DATABASE() AND table_name='odm_bom_update_record'
   AND column_name IN ('commit_sha','update_status'))=2
THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;


-- W09: activity uniqueness is one PK-addressed slot per ProductVersion, not a
-- UNIQUE(owner,status) key that would prevent completed history.
SELECT 'TARGET-W09-VERSION-COORDINATION' AS check_id,
CASE WHEN (SELECT COUNT(DISTINCT column_name) FROM information_schema.columns
 WHERE table_schema=DATABASE() AND table_name='odm_product_version'
 AND column_name IN ('active_workspace_id','active_release_id','coordination_revision'))=3
THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-W09-VERSION-STATUS-INDEX' AS check_id,
CASE WHEN EXISTS (
 SELECT INDEX_NAME FROM information_schema.STATISTICS
 WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='odm_commit_workspace'
 GROUP BY INDEX_NAME
 HAVING COUNT(DISTINCT CASE WHEN COLUMN_NAME IN ('product_version_id','status') THEN COLUMN_NAME END)=2
) THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;


-- Migration 386: core business field storage (schema evidence only).
SELECT 'TARGET-CORE-TASK-FIELDS' AS check_id, CASE WHEN (SELECT COUNT(DISTINCT COLUMN_NAME) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='odm_project_task' AND COLUMN_NAME IN ('description','work_goal','acceptance_criteria','result_text','started_at'))=5 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-CORE-PROJECT-TYPE' AS check_id, CASE WHEN (SELECT COUNT(DISTINCT COLUMN_NAME) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='odm_project' AND COLUMN_NAME='project_type_id')=1 AND (SELECT COUNT(DISTINCT COLUMN_NAME) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='odm_project_type' AND COLUMN_NAME IN ('id','name','status','sort_order'))=4 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;

-- Migration 387: requirement type configuration exists; historical requirement_type column is retained.
SELECT 'TARGET-REQ-TYPE-CONFIG' AS check_id, CASE WHEN (SELECT COUNT(DISTINCT COLUMN_NAME) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='odm_requirement_type' AND COLUMN_NAME IN ('id','name','description','status','sort_order','created_at','updated_at'))=7 AND (SELECT COUNT(DISTINCT COLUMN_NAME) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='odm_project_requirement' AND COLUMN_NAME='requirement_type')=1 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;

-- Material inquiry and product workbench, migration 394.
SELECT 'TARGET-MATERIAL-INQUIRY' AS check_id,
 CASE WHEN COUNT(*)=3 THEN 'READY_FOR_REVIEW' ELSE 'NOT_READY' END AS result
 FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name IN ('odm_material_inquiry','odm_material_inquiry_supplier','odm_material_attachment');
SELECT 'TARGET-WORKSPACE-MATERIAL' AS check_id,
 CASE WHEN COUNT(*)=3 THEN 'READY_FOR_REVIEW' ELSE 'NOT_READY' END AS result
 FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_commit_workspace' AND column_name IN ('material_changes_json','task_id','task_title');
SELECT 'TARGET-MATERIAL-FIELDS' AS check_id,
 CASE WHEN COUNT(*)=4 THEN 'READY_FOR_REVIEW' ELSE 'NOT_READY' END AS result
 FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_material' AND column_name IN ('inquiry_status','model','manufacturer','source_draft_uuid');

SELECT 'TARGET-MATERIAL-DRAFT-KEY' AS check_id, CASE WHEN COUNT(*)=1 THEN 'READY_FOR_REVIEW' ELSE 'NOT_READY' END AS result FROM information_schema.statistics WHERE table_schema=DATABASE() AND table_name='odm_material' AND non_unique=0 AND column_name='source_draft_uuid';
SELECT 'TARGET-QUOTE-KEY' AS check_id, CASE WHEN COUNT(*)=3 THEN 'READY_FOR_REVIEW' ELSE 'NOT_READY' END AS result FROM information_schema.statistics WHERE table_schema=DATABASE() AND table_name='odm_material_inquiry_supplier' AND non_unique=0 AND column_name IN ('inquiry_id','supplier_id','revision');


-- Migration 401: sales leads, requirement mail sources, and task lead links.
SELECT 'TARGET-LEAD-TABLE' AS check_id,
 CASE WHEN COUNT(*)=16 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result
 FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_lead'
 AND column_name IN ('id','lead_code','name','customer_id','requirement_id','project_id','product_version_id','sales_expectation','target_quantity','expected_amount_fen','expected_close_at','owner_id','status','created_by','created_at','updated_at');
SELECT 'TARGET-LEAD-FOLLOWUP-TABLE' AS check_id,
 CASE WHEN COUNT(*)=8 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result
 FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_lead_followup'
 AND column_name IN ('id','lead_id','content','next_step','status_before','status_after','created_by','created_at');
SELECT 'TARGET-REQ-SOURCE-FIELDS' AS check_id,
 CASE WHEN COUNT(*)=3 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result
 FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_project_requirement'
 AND column_name IN ('source_type','source_mail_message_id','source_note');
SELECT 'TARGET-REQ-FOLLOWUP-MAIL' AS check_id,
 CASE WHEN COUNT(*)=1 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result
 FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_requirement_followup'
 AND column_name='source_mail_message_id';
SELECT 'TARGET-TASK-LEAD' AS check_id,
 CASE WHEN COUNT(*)=1 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result
 FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_project_task'
 AND column_name='lead_id';
SELECT 'TARGET-LEAD-CODE-KEY' AS check_id,
 CASE WHEN COUNT(*)>=1 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result
 FROM information_schema.statistics WHERE table_schema=DATABASE() AND table_name='odm_lead' AND non_unique=0 AND column_name='lead_code';


-- Migration 419 (T01): requirement product brief moved to lead; requirement-lead links are many-to-many.
SELECT 'TARGET-T01-REQ-LEAD-TABLE' AS check_id,
 CASE WHEN (SELECT COUNT(DISTINCT column_name) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_requirement_lead'
  AND column_name IN ('id','requirement_id','lead_id','created_by','created_at'))=5 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-T01-REQ-LEAD-UNIQUE' AS check_id,
 CASE WHEN EXISTS (
  SELECT INDEX_NAME FROM information_schema.STATISTICS
  WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='odm_requirement_lead' AND NON_UNIQUE=0
  GROUP BY INDEX_NAME
  HAVING COUNT(DISTINCT CASE WHEN COLUMN_NAME IN ('requirement_id','lead_id') THEN COLUMN_NAME END)=2 AND COUNT(*)=2
 ) THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-T01-LEAD-BRIEF-FIELDS' AS check_id,
 CASE WHEN (SELECT COUNT(DISTINCT column_name) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_lead'
  AND column_name IN ('brand_id','brand_position_note','product_category','product_form','capacity_spec','texture','color','efficacy','ingredient_preference','packaging','target_market','target_consumer','sales_channel','competitor_benchmark','usage_scenario','launch_milestone','marketing_support','why_change_supplier','decision_focus','business_challenge','why_choose_us','decision_process'))=22 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-T01-REQ-BRIEF-DROPPED' AS check_id,
 CASE WHEN (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_project_requirement'
  AND column_name IN ('brand_id','brand_position_note','product_category','product_form','capacity_spec','texture','color','efficacy','ingredient_preference','packaging','target_market','target_consumer','sales_channel','competitor_benchmark','usage_scenario','launch_milestone','marketing_support','why_change_supplier','decision_focus','business_challenge','why_choose_us','decision_process'))=0 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;

-- Migration 421 (T03): requirement category ID, schema version, extension JSON, priority, expected completion date, last editor.
SELECT 'TARGET-T03-REQ-CATEGORY-FIELDS' AS check_id,
 CASE WHEN (SELECT COUNT(DISTINCT column_name) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_project_requirement'
  AND column_name IN ('requirement_type_id','schema_version','ext_json','priority','expected_completion_at','updated_by'))=6 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-T03-REQ-CATEGORY-UNMATCHED' AS check_id,
 CASE WHEN COUNT(*)=0 THEN 'READY_FOR_REVIEW' ELSE 'REVIEW_LEGACY_ROWS' END AS result
 FROM odm_project_requirement WHERE requirement_type_id=0;

-- Migration 422 (T04): task requirement, task category ID, schema version, extension JSON, release info.
SELECT 'TARGET-T04-TASK-FIELDS' AS check_id,
 CASE WHEN (SELECT COUNT(DISTINCT column_name) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_project_task'
  AND column_name IN ('requirement_id','task_type_id','schema_version','ext_json','released_at','released_by'))=6 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-T04-TASK-LEGACY-NO-REQUIREMENT' AS check_id,
 CASE WHEN COUNT(*)=0 THEN 'READY_FOR_REVIEW' ELSE 'REVIEW_LEGACY_ROWS' END AS result
 FROM odm_project_task WHERE requirement_id=0;

-- Migration 423 (T05): business event outbox and per-executor delivery records.
SELECT 'TARGET-T05-EVENT-TABLE' AS check_id,
 CASE WHEN (SELECT COUNT(DISTINCT column_name) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_business_event'
  AND column_name IN ('id','event_key','event_type','requirement_id','task_id','status','result_text','payload_json','operator_id','trace_id','created_at'))=11 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-T05-DELIVERY-TABLE' AS check_id,
 CASE WHEN (SELECT COUNT(DISTINCT column_name) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_business_event_delivery'
  AND column_name IN ('id','event_id','executor_key','idempotency_key','status','claim_token','attempts','result_text','last_error','next_retry_at','locked_until','processed_at','created_at','updated_at'))=14 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-T05-UNIQUE-KEYS' AS check_id,
 CASE WHEN (SELECT COUNT(DISTINCT CONCAT(TABLE_NAME,'.',COLUMN_NAME)) FROM information_schema.STATISTICS
  WHERE TABLE_SCHEMA=DATABASE() AND NON_UNIQUE=0
  AND ((TABLE_NAME='odm_business_event' AND COLUMN_NAME='event_key') OR (TABLE_NAME='odm_business_event_delivery' AND COLUMN_NAME='idempotency_key')))=2
 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-T05-FAILED-DELIVERIES' AS check_id,
 CASE WHEN COUNT(*)=0 THEN 'READY_FOR_REVIEW' ELSE 'REVIEW_FAILED_DELIVERIES' END AS result
 FROM odm_business_event_delivery WHERE status='failed';

-- Migration 425 (T07): action item templates, process instances, generated items and task process columns.
SELECT 'TARGET-T07-TEMPLATE-TABLE' AS check_id,
 CASE WHEN (SELECT COUNT(DISTINCT column_name) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_requirement_process_template'
  AND column_name IN ('id','requirement_type_id','version','name','status','enabled','requirement_schema_version','config_json','note','created_by','updated_by','published_by','published_at','created_at','updated_at'))=15 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-T07-INSTANCE-TABLE' AS check_id,
 CASE WHEN (SELECT COUNT(DISTINCT column_name) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_requirement_process_instance'
  AND column_name IN ('id','requirement_id','round','template_id','template_version','requirement_type_id','items_json','created_by','created_at'))=9 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-T07-ITEM-TABLE' AS check_id,
 CASE WHEN (SELECT COUNT(DISTINCT column_name) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_requirement_process_item'
  AND column_name IN ('id','instance_id','requirement_id','template_version','item_key','round','task_id','sort_order','created_at'))=9 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-T07-TASK-PROCESS-FIELDS' AS check_id,
 CASE WHEN (SELECT COUNT(DISTINCT column_name) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_project_task'
  AND column_name IN ('process_instance_id','process_item_id','process_template_id','process_template_version','process_item_key','process_config_json'))=6 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-T07-UNIQUE-KEYS' AS check_id,
 CASE WHEN (SELECT COUNT(DISTINCT CONCAT(TABLE_NAME,'.',INDEX_NAME)) FROM information_schema.STATISTICS
  WHERE TABLE_SCHEMA=DATABASE() AND NON_UNIQUE=0 AND INDEX_NAME<>'PRIMARY'
  AND TABLE_NAME IN ('odm_requirement_process_template','odm_requirement_process_instance','odm_requirement_process_item'))=3
 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;

-- Migration 426 (T02 default-value patch): source object/id on generated items and tasks, unique key includes the source.
SELECT 'TARGET-T02-FILL-ITEM-SOURCE-FIELDS' AS check_id,
 CASE WHEN (SELECT COUNT(DISTINCT column_name) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_requirement_process_item'
  AND column_name IN ('source_object','source_id'))=2 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-T02-FILL-TASK-SOURCE-FIELDS' AS check_id,
 CASE WHEN (SELECT COUNT(DISTINCT column_name) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_project_task'
  AND column_name IN ('source_object','source_id'))=2 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-T02-FILL-ITEM-UNIQUE' AS check_id,
 CASE WHEN EXISTS (
   SELECT INDEX_NAME FROM information_schema.STATISTICS
    WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='odm_requirement_process_item' AND NON_UNIQUE=0 AND INDEX_NAME<>'PRIMARY'
    GROUP BY INDEX_NAME
    HAVING COUNT(DISTINCT CASE WHEN COLUMN_NAME IN ('requirement_id','template_version','item_key','round','source_object','source_id') THEN COLUMN_NAME END)=6
       AND COUNT(*)=6
 ) THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;

-- Migration 427 (T08 / §24.7 lead ownership): product repository binding on the lead.
-- Pending rows (unresolved legacy versions, duplicates, requirements with 0 / >1 leads) are listed by ../12_lead_ownership_pending.sql.
SELECT 'TARGET-T08-LEAD-PRODUCT-FIELD' AS check_id,
 CASE WHEN (SELECT COUNT(DISTINCT column_name) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_lead'
  AND column_name IN ('product_id','product_version_id'))=2 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-T08-LEAD-PRODUCT-INDEX' AS check_id,
 CASE WHEN EXISTS (SELECT 1 FROM information_schema.STATISTICS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='odm_lead' AND COLUMN_NAME='product_id')
 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-T08-LEAD-PRODUCT-BACKFILL' AS check_id,
 CASE WHEN (SELECT COUNT(*) FROM odm_lead l JOIN odm_product_version v ON v.id=l.product_version_id WHERE l.product_id=0 AND v.product_id>0)=0
 THEN 'READY_FOR_REVIEW' ELSE 'REVIEW_BACKFILL' END AS result;
SELECT 'TARGET-T09-REQUIREMENT-BOM-TABLE' AS check_id,
 CASE WHEN (SELECT COUNT(DISTINCT column_name) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_requirement_bom'
  AND column_name IN ('requirement_id','bom_id','product_version_id','material_id','quantity','unit'))=6 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-T09-BOM-TASK-SOURCE' AS check_id,
 CASE WHEN (SELECT COUNT(*) FROM odm_project_task t LEFT JOIN odm_requirement_bom rb ON rb.requirement_id=t.requirement_id AND rb.material_id=t.source_id
  WHERE t.source_object='material' AND rb.id IS NULL)=0 THEN 'READY_FOR_REVIEW' ELSE 'REVIEW_SOURCE' END AS result;
SELECT 'TARGET-T09-MATERIAL-SINGLE-OPEN-INQUIRY' AS check_id,
 CASE WHEN (SELECT COUNT(*) FROM (SELECT material_id FROM odm_material_inquiry WHERE status='processing'
  GROUP BY material_id HAVING COUNT(*)>1) d)=0 THEN 'READY_FOR_REVIEW' ELSE 'REVIEW_DUPLICATE' END AS result;
SELECT 'TARGET-T09-TASK-INQUIRY-COLUMNS' AS check_id,
 CASE WHEN (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=DATABASE()
  AND ((table_name='odm_project_task' AND column_name='material_inquiry_id') OR (table_name='odm_material_inquiry' AND column_name='effective_quote_id')))=2
 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-T09-TASK-INQUIRY-LINK' AS check_id,
 CASE WHEN (SELECT COUNT(*) FROM odm_project_task t LEFT JOIN odm_material_inquiry i ON i.id=t.material_inquiry_id
  WHERE t.source_object='material' AND (i.id IS NULL OR i.material_id<>t.source_id))=0 THEN 'READY_FOR_REVIEW' ELSE 'REVIEW_LINK' END AS result;
SELECT 'TARGET-T09-COMPLETED-TASK-INQUIRY' AS check_id,
 CASE WHEN (SELECT COUNT(*) FROM odm_project_task t JOIN odm_material_inquiry i ON i.id=t.material_inquiry_id
  WHERE t.task_status='completed' AND (i.status<>'completed' OR i.effective_quote_id=0))=0 THEN 'READY_FOR_REVIEW' ELSE 'REVIEW_COMPLETION' END AS result;
SELECT 'TARGET-T10-PRICE-TIER-TABLE' AS check_id,
 CASE WHEN (SELECT COUNT(DISTINCT column_name) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='odm_product_price_tier'
  AND column_name IN ('product_version_id','moq','target_margin_percent'))=3 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-T10-PRICE-TIER-VALUES' AS check_id,
 CASE WHEN (SELECT COUNT(*) FROM odm_product_price_tier WHERE moq<=0 OR target_margin_percent<0 OR target_margin_percent>=100)=0
 THEN 'READY_FOR_REVIEW' ELSE 'REVIEW_VALUES' END AS result;
SELECT 'TARGET-T11-RELEASE-COST-SCHEMA' AS check_id,
 CASE WHEN (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=DATABASE()
  AND ((table_name='odm_product_release' AND column_name IN ('unit_cost','cost_snapshot'))
   OR (table_name='odm_product_release_price_tier' AND column_name IN ('release_id','moq','target_margin_percent','unit_cost','sale_price','currency'))))=8
 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-T11-RELEASE-TIER-SNAPSHOT' AS check_id,
 CASE WHEN (SELECT COUNT(*) FROM odm_product_release r WHERE r.cost_snapshot IS NOT NULL AND r.cost_snapshot<>''
  AND NOT EXISTS (SELECT 1 FROM odm_product_release_price_tier t WHERE t.release_id=r.id))=0
 THEN 'READY_FOR_REVIEW' ELSE 'REVIEW_SNAPSHOT' END AS result;

SELECT 'TARGET-T12-ORDER-LINE-SOURCE' AS check_id,
 CASE WHEN (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=DATABASE()
  AND table_name='odm_project_order_line' AND column_name IN ('lead_id','release_id','release_price_tier_id','deal_snapshot'))=4
 THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;
SELECT 'TARGET-T12-GOODS-LINE-SNAPSHOT' AS check_id,
 CASE WHEN (SELECT COUNT(*) FROM odm_project_order_line WHERE release_price_tier_id>0 AND (deal_snapshot IS NULL OR deal_snapshot=''))=0
 THEN 'READY_FOR_REVIEW' ELSE 'REVIEW_SNAPSHOT' END AS result;
