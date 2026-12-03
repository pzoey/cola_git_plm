-- READ ONLY. PRD/SDD §24.7 lead ownership: pending list for manual confirmation.
-- Run after migration 427 (database version 428). Compatible with SQLite and MySQL.
-- Nothing here changes data: every row returned is kept as-is and stays viewable;
-- confirm it by hand (bind the product on the lead, close a duplicate lead,
-- assign / trim a requirement's lead on the requirement or lead detail page).

-- 1. Summary.
SELECT 'PENDING-LEAD-PRODUCT-UNRESOLVED' AS check_id, COUNT(*) AS pending_count
  FROM odm_lead WHERE product_version_id > 0 AND product_id = 0
UNION ALL
SELECT 'PENDING-LEAD-DUPLICATE-EFFECTIVE', COUNT(*) FROM (
  SELECT customer_id, product_id FROM odm_lead
   WHERE product_id > 0 AND status IN ('open', 'in_progress', 'won')
   GROUP BY customer_id, product_id HAVING COUNT(*) > 1
) d
UNION ALL
SELECT 'PENDING-REQUIREMENT-NO-LEAD', COUNT(*) FROM odm_project_requirement r
  WHERE NOT EXISTS (SELECT 1 FROM odm_requirement_lead rl WHERE rl.requirement_id = r.id)
UNION ALL
SELECT 'PENDING-REQUIREMENT-MULTI-LEAD', COUNT(*) FROM (
  SELECT requirement_id FROM odm_requirement_lead GROUP BY requirement_id HAVING COUNT(*) > 1
) m
UNION ALL
SELECT 'REVIEW-SCHEMA-LEAD-PRODUCT-VERSION-PATH', COUNT(*) FROM odm_schema_definition
  WHERE schema_json LIKE '%requirement.lead.product_version%';

-- 2. Leads whose legacy product_version_id could not be resolved to a product
--    repository by migration 427 (version deleted or without product).
SELECT 'LEAD-PRODUCT-UNRESOLVED' AS check_id, l.id AS lead_id, l.lead_code, l.name,
       l.customer_id, l.project_id, l.product_version_id, l.status
  FROM odm_lead l
 WHERE l.product_version_id > 0 AND l.product_id = 0
 ORDER BY l.id;

-- 3. Customers with more than one effective lead (open / in_progress / won)
--    for the same product. New bindings are refused; existing ones are kept.
SELECT 'LEAD-DUPLICATE-EFFECTIVE' AS check_id, l.customer_id, l.product_id,
       l.id AS lead_id, l.lead_code, l.name, l.status, l.project_id
  FROM odm_lead l
  JOIN (
    SELECT customer_id, product_id FROM odm_lead
     WHERE product_id > 0 AND status IN ('open', 'in_progress', 'won')
     GROUP BY customer_id, product_id HAVING COUNT(*) > 1
  ) d ON d.customer_id = l.customer_id AND d.product_id = l.product_id
 WHERE l.status IN ('open', 'in_progress', 'won')
 ORDER BY l.customer_id, l.product_id, l.id;

-- 4. Historical requirements without a lead. They stay visible on the
--    opportunity (project_id) and can be assigned once to a lead of the same
--    customer.
SELECT 'REQUIREMENT-NO-LEAD' AS check_id, r.id AS requirement_id, r.requirement_code, r.title,
       r.customer_id, r.project_id, r.status, r.created_at
  FROM odm_project_requirement r
 WHERE NOT EXISTS (SELECT 1 FROM odm_requirement_lead rl WHERE rl.requirement_id = r.id)
 ORDER BY r.id;

-- 5. Historical requirements linked to several leads. Every source lead keeps
--    showing the requirement; keep the correct one and remove the rest.
SELECT 'REQUIREMENT-MULTI-LEAD' AS check_id, rl.requirement_id, r.requirement_code, r.title,
       rl.lead_id, l.lead_code, l.name AS lead_name, l.project_id
  FROM odm_requirement_lead rl
  JOIN (SELECT requirement_id FROM odm_requirement_lead GROUP BY requirement_id HAVING COUNT(*) > 1) m
    ON m.requirement_id = rl.requirement_id
  LEFT JOIN odm_project_requirement r ON r.id = rl.requirement_id
  LEFT JOIN odm_lead l ON l.id = rl.lead_id
 ORDER BY rl.requirement_id, rl.lead_id;

-- 6. Schemas using requirement.lead.product_version. The path keeps its old
--    meaning (the lead's legacy product version); the bound repository is
--    requirement.lead.product. Review whether these schemas should switch.
SELECT 'SCHEMA-LEAD-PRODUCT-VERSION-PATH' AS check_id, s.id AS schema_id, s.object_type,
       s.category_id, s.version, s.status
  FROM odm_schema_definition s
 WHERE s.schema_json LIKE '%requirement.lead.product_version%'
 ORDER BY s.object_type, s.category_id, s.version;
