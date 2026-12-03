-- READ ONLY. Run after application migration 388 (database version 389).
-- Compatible with SQLite and MySQL. REVIEW_HISTORY identifies historical
-- inactive/deleted users; it does not authorize new assignment to those users.
SELECT 'DB-CUSTOMER-TEAM-UNIQUE' AS check_id,
       CASE WHEN EXISTS (
           SELECT customer_id, user_id FROM odm_customer_team_member
           GROUP BY customer_id, user_id HAVING COUNT(*) > 1
       ) THEN 'FAIL' ELSE 'PASS_DB' END AS result
UNION ALL
SELECT 'DB-CUSTOMER-TEAM-CUSTOMER',
       CASE WHEN EXISTS (
           SELECT 1 FROM odm_customer_team_member m
           LEFT JOIN odm_customer c ON c.id = m.customer_id
           WHERE c.id IS NULL
       ) THEN 'FAIL' ELSE 'PASS_DB' END
UNION ALL
SELECT 'DB-CUSTOMER-OWNER-ID',
       CASE WHEN EXISTS (
           SELECT 1 FROM odm_customer WHERE owner_id < 0
       ) THEN 'FAIL' ELSE 'PASS_DB' END
UNION ALL
SELECT 'DB-CUSTOMER-OWNER-HISTORY',
       CASE WHEN EXISTS (
           SELECT 1 FROM odm_customer c LEFT JOIN `user` u ON u.id = c.owner_id
           WHERE c.owner_id > 0 AND
               (u.id IS NULL OR u.type <> 0 OR u.is_active = 0 OR u.prohibit_login = 1)
       ) THEN 'REVIEW_HISTORY' ELSE 'PASS_DB' END
UNION ALL
SELECT 'DB-CUSTOMER-MEMBER-HISTORY',
       CASE WHEN EXISTS (
           SELECT 1 FROM odm_customer_team_member m LEFT JOIN `user` u ON u.id = m.user_id
           WHERE u.id IS NULL OR u.type <> 0 OR u.is_active = 0 OR u.prohibit_login = 1
       ) THEN 'REVIEW_HISTORY' ELSE 'PASS_DB' END;
