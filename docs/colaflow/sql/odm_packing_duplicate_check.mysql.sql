-- Read-only check after migration 463. Stops neither scanning nor shipments.
-- Do not delete or mark a row returned before checking the physical cartons.
SELECT COALESCE(NULLIF(canonical_hash, ''), code_hash) AS product_identity,
       COUNT(*) AS active_records
FROM odm_packing_unit
WHERE kind = 'product' AND returned = FALSE AND parent_id > 0
GROUP BY COALESCE(NULLIF(canonical_hash, ''), code_hash)
HAVING COUNT(*) > 1
ORDER BY active_records DESC, product_identity;

-- Set the identity above to see the affected rows and cartons.
SET @packing_product_identity = '';
SELECT p.id AS product_record_id, p.task_id, p.parent_id AS inner_id,
       b.code AS inner_code, p.packed_at, p.packed_by,
       HEX(p.code) AS raw_scan_hex
FROM odm_packing_unit p
LEFT JOIN odm_packing_unit b ON b.id = p.parent_id
WHERE p.kind = 'product' AND p.returned = FALSE AND p.parent_id > 0
  AND COALESCE(NULLIF(p.canonical_hash, ''), p.code_hash) = @packing_product_identity
ORDER BY p.packed_at, p.id;
