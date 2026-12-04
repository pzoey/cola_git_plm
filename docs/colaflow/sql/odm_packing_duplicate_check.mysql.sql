-- Read-only audit. Compare original code bytes, including case and GS separators.
SELECT HEX(code) AS raw_scan_hex, COUNT(*) AS record_count
FROM odm_packing_unit
WHERE returned = FALSE
GROUP BY HEX(code)
HAVING COUNT(*) > 1;

SELECT u.id, u.code, HEX(u.code) AS raw_scan_hex, u.kind, u.task_id, u.parent_id, u.capacity,
       (SELECT COUNT(*) FROM odm_packing_unit c WHERE c.parent_id = u.id) AS direct_children,
       (SELECT COUNT(*) FROM odm_packing_return r WHERE r.parent_id = u.id) AS returned_children
FROM odm_packing_unit u
JOIN (
    SELECT HEX(code) AS raw_scan_hex
    FROM odm_packing_unit
    WHERE returned = FALSE
    GROUP BY HEX(code)
    HAVING COUNT(*) > 1
) d ON d.raw_scan_hex = HEX(u.code)
WHERE u.returned = FALSE
ORDER BY d.raw_scan_hex, u.id;

-- Migration 465 removes the obsolete hash indexes. Do not recreate them.
-- Reconcile existing duplicates against the physical cartons before changing any rows.
-- Startup converts the active code column to VARBINARY and adds the
-- exact unique index in one operation when there are no duplicates.
-- If duplicates exist it leaves the column and all rows unchanged.
-- After all conflicts are reconciled, restart to apply the index automatically.
-- To add it manually instead, first check the column and SHOW INDEX:
-- ALTER TABLE odm_packing_unit MODIFY COLUMN code VARBINARY(2048) NOT NULL,
--   ADD UNIQUE KEY UQE_odm_packing_unit_code (code);
