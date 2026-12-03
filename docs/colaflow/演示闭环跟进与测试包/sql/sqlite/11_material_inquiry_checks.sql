-- READ ONLY. Run after migration 394 (database version 395).
SELECT 'RFQ-STATUS' AS check_id, CASE WHEN COUNT(*)=0 THEN 'PASS_DB' ELSE 'FAIL' END AS result
FROM odm_material WHERE inquiry_status IS NULL OR inquiry_status NOT IN ('pending','processing','completed');
SELECT 'RFQ-MATERIAL' AS check_id, CASE WHEN COUNT(*)=0 THEN 'PASS_DB' ELSE 'FAIL' END AS result
FROM odm_material_inquiry i LEFT JOIN odm_material m ON m.id=i.material_id
WHERE m.id IS NULL OR i.status NOT IN ('processing','completed') OR i.inquiry_code='' OR i.subject='';
SELECT 'RFQ-SUPPLIER' AS check_id, CASE WHEN COUNT(*)=0 THEN 'PASS_DB' ELSE 'FAIL' END AS result
FROM odm_material_inquiry_supplier q LEFT JOIN odm_material_inquiry i ON i.id=q.inquiry_id LEFT JOIN odm_supplier s ON s.id=q.supplier_id
WHERE i.id IS NULL OR s.id IS NULL OR q.revision<0 OR (q.revision>0 AND (q.price IS NULL OR q.price<0 OR q.currency='' OR q.quote_date=''));
SELECT 'RFQ-QUOTE-UNIQUE' AS check_id, CASE WHEN COUNT(*)=0 THEN 'PASS_DB' ELSE 'FAIL' END AS result
FROM (SELECT inquiry_id,supplier_id,revision FROM odm_material_inquiry_supplier GROUP BY inquiry_id,supplier_id,revision HAVING COUNT(*)>1) duplicates;
SELECT 'RFQ-FILES' AS check_id, CASE WHEN COUNT(*)=0 THEN 'PASS_DB' ELSE 'FAIL' END AS result
FROM odm_material_attachment a LEFT JOIN odm_material m ON m.id=a.material_id LEFT JOIN odm_commit_workspace w ON w.id=a.workspace_id
LEFT JOIN odm_material_inquiry i ON i.id=a.inquiry_id LEFT JOIN odm_material_inquiry_supplier q ON q.id=a.quote_id
WHERE (a.material_id>0 AND m.id IS NULL) OR (a.material_id=0 AND (w.id IS NULL OR a.draft_uuid='' OR a.inquiry_id<>0 OR a.quote_id<>0))
OR (a.inquiry_id>0 AND (i.id IS NULL OR i.material_id<>a.material_id)) OR (a.quote_id>0 AND (q.id IS NULL OR q.inquiry_id<>a.inquiry_id))
OR a.size<0 OR LENGTH(a.uuid)<>36 OR LENGTH(a.sha256)<>64 OR a.kind NOT IN ('image','file');
SELECT 'RFQ-DRAFT-UNIQUE' AS check_id, CASE WHEN COUNT(*)=0 THEN 'PASS_DB' ELSE 'FAIL' END AS result
FROM (SELECT source_draft_uuid FROM odm_material WHERE source_draft_uuid IS NOT NULL GROUP BY source_draft_uuid HAVING COUNT(*)>1) duplicates;
