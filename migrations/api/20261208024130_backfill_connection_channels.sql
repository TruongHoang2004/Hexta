-- Connections written by an API without channels (during a rollout or after a rollback) get theirs.
INSERT INTO "channels" (id, tenant_id, platform, account_id, account_name, account_username)
SELECT DISTINCT ON (tenant_id, platform, account_id)
 md5(tenant_id || '|' || platform || '|' || account_id)::uuid, tenant_id, platform, account_id, account_name, account_username
FROM "messaging_connections" WHERE channel_id IS NULL
ORDER BY tenant_id, platform, account_id, updated_at DESC
ON CONFLICT (id) DO NOTHING;

UPDATE "messaging_connections" SET channel_id = md5(tenant_id || '|' || platform || '|' || account_id)::uuid
WHERE channel_id IS NULL;
