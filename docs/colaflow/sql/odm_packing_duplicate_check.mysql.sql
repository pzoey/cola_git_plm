-- Read-only audit after migration 464. Check all types and all task IDs.
SELECT canonical_hash, COUNT(*) AS record_count
FROM odm_packing_unit
GROUP BY canonical_hash
HAVING COUNT(*) > 1;

SELECT u.id, u.code, HEX(u.code) AS raw_scan_hex, u.code_hash, u.canonical_hash,
       u.kind, u.task_id, u.parent_id, u.capacity,
       (SELECT COUNT(*) FROM odm_packing_unit c WHERE c.parent_id = u.id) AS direct_children,
       (SELECT COUNT(*) FROM odm_packing_return r WHERE r.parent_id = u.id) AS returned_children
FROM odm_packing_unit u
JOIN (
    SELECT canonical_hash FROM odm_packing_unit GROUP BY canonical_hash HAVING COUNT(*) > 1
) d ON d.canonical_hash = u.canonical_hash
ORDER BY u.canonical_hash, u.id;

-- If migration 464 found a conflict, it left all active rows intact and did
-- not create the global unique index. When the operator has reconciled the
-- physical cartons and the audit above returns no rows, run the statement
-- below once (skip if SHOW INDEX already lists this key). If a collision
-- remains, MySQL will reject the index without deleting any rows.
-- ALTER TABLE odm_packing_unit ADD UNIQUE KEY UQE_odm_packing_unit_packing_identity (canonical_hash);
