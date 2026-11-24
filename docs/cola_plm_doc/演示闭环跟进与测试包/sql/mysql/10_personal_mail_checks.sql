-- Read-only checks after application migration 392 (DB version 393).
-- No passwords, ciphertext or raw message bodies are selected.
SELECT version FROM version WHERE id = 1;
SELECT user_id, COUNT(*) AS account_count FROM odm_mail_account GROUP BY user_id;
SELECT account_id, unique_key, COUNT(*) AS duplicates FROM odm_mail_message
GROUP BY account_id, unique_key HAVING COUNT(*) > 1;
SELECT m.id AS inconsistent_owner FROM odm_mail_message m
LEFT JOIN odm_mail_account a ON a.id = m.account_id
WHERE a.id IS NULL OR m.user_id <> a.user_id;
SELECT f.id AS orphan_attachment FROM odm_mail_attachment f
LEFT JOIN odm_mail_message m ON m.id = f.message_id WHERE m.id IS NULL;
SELECT a.id AS missing_credentials FROM odm_mail_account a
LEFT JOIN odm_mail_credential c ON c.account_id = a.id WHERE c.account_id IS NULL;
SELECT direction, status, COUNT(*) AS message_count FROM odm_mail_message GROUP BY direction, status;
-- Must return zero rows: no unset or illegal processing states.
SELECT id, process_status FROM odm_mail_message
WHERE process_status IS NULL OR process_status NOT IN ('pending','processing','processed','ignored','failed');
SELECT direction, process_status, COUNT(*) AS message_count
FROM odm_mail_message GROUP BY direction, process_status;
-- process_status: NOT NULL, default 'pending'; process_updated_at: nullable.
SELECT column_name, column_type, is_nullable, column_default
FROM information_schema.columns
WHERE table_schema = DATABASE() AND table_name = 'odm_mail_message'
AND column_name IN ('process_status','process_updated_at');
SELECT table_name, index_name, non_unique, column_name, seq_in_index
FROM information_schema.statistics
WHERE table_schema = DATABASE() AND table_name IN ('odm_mail_message','odm_mail_attachment')
ORDER BY table_name, index_name, seq_in_index;
