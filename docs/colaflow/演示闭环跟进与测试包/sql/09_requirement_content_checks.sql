-- READ ONLY. Run after migration 389 (database version 390).
-- Compatible with SQLite and MySQL. These assertions do not replace object
-- storage checks, HTTP authorization checks or browser acceptance.
SELECT 'DB-REQUIREMENT-DESCRIPTION-FORMAT' AS check_id,
       CASE WHEN EXISTS (
           SELECT 1 FROM odm_project_requirement
           WHERE description_format IS NULL OR description_format NOT IN ('plain', 'html')
       ) THEN 'FAIL' ELSE 'PASS_DB' END AS result
UNION ALL
SELECT 'DB-REQUIREMENT-ATTACHMENT-PARENT',
       CASE WHEN EXISTS (
           SELECT 1 FROM odm_requirement_attachment a
           LEFT JOIN odm_project_requirement r ON r.id = a.requirement_id
           WHERE r.id IS NULL
       ) THEN 'FAIL' ELSE 'PASS_DB' END
UNION ALL
SELECT 'DB-REQUIREMENT-ATTACHMENT-UUID',
       CASE WHEN EXISTS (
           SELECT uuid FROM odm_requirement_attachment GROUP BY uuid HAVING COUNT(*) > 1
       ) OR EXISTS (
           SELECT 1 FROM odm_requirement_attachment WHERE LENGTH(uuid) <> 36
       ) THEN 'FAIL' ELSE 'PASS_DB' END
UNION ALL
SELECT 'DB-REQUIREMENT-ATTACHMENT-METADATA',
       CASE WHEN EXISTS (
           SELECT 1 FROM odm_requirement_attachment
           WHERE size < 0 OR uploader_id <= 0 OR name = '' OR created_at IS NULL
       ) THEN 'FAIL' ELSE 'PASS_DB' END;
