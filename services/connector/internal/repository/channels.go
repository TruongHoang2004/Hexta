package repository

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// channelOf is events.ChannelID in SQL, over a connections row aliased c.
const channelOf = `md5(c.tenant_id || '|' || c.platform || '|' || c.account_id)::uuid`

// mirrorStatements copy messaging connections into grants and channels. A connection's grant shares its channel's ID
// and is marked by a 'connection:' seal context, so grants created any other way are never touched. $1 limits the
// copy to one connection; NULL copies all.
var mirrorStatements = []string{
	`INSERT INTO connector.grants(id,tenant_id,platform,access_ciphertext,key_version,seal_context,updated_at)
		SELECT ` + channelOf + `,c.tenant_id,c.platform,c.credential_ciphertext,c.key_version,'connection:' || c.id,now()
		FROM connector.connections c WHERE c.credential_ciphertext IS NOT NULL AND ($1::uuid IS NULL OR c.id=$1)
		ON CONFLICT(id) DO UPDATE SET access_ciphertext=excluded.access_ciphertext,key_version=excluded.key_version,
			seal_context=excluded.seal_context,scopes='{}',version=grants.version+1,updated_at=excluded.updated_at
		WHERE grants.access_ciphertext IS DISTINCT FROM excluded.access_ciphertext`,
	`INSERT INTO connector.channels(id,tenant_id,platform,account_id,grant_id,updated_at)
		SELECT ` + channelOf + `,c.tenant_id,c.platform,c.account_id,
			CASE WHEN c.credential_ciphertext IS NULL THEN NULL ELSE ` + channelOf + ` END,now()
		FROM connector.connections c WHERE $1::uuid IS NULL OR c.id=$1
		ON CONFLICT(id) DO UPDATE SET grant_id=excluded.grant_id,updated_at=excluded.updated_at
		WHERE channels.grant_id IS DISTINCT FROM excluded.grant_id`,
}

// dropOrphanedGrants removes copied tokens whose connection was disconnected (credential wiped) or replaced.
const dropOrphanedGrants = `DELETE FROM connector.grants g WHERE g.seal_context LIKE 'connection:%' AND NOT EXISTS(
	SELECT 1 FROM connector.connections c WHERE 'connection:' || c.id = g.seal_context AND c.credential_ciphertext IS NOT NULL)`

func mirrorConnections(ctx context.Context, tx pgx.Tx, id *string) error {
	for _, statement := range mirrorStatements {
		if _, err := tx.Exec(ctx, statement, id); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, dropOrphanedGrants)
	return err
}

// SaveGrantScopes records the permissions of the token copied from a connection.
func (s *Store) SaveGrantScopes(ctx context.Context, connectionID string, scopes []string) error {
	_, err := s.Pool.Exec(ctx, "UPDATE connector.grants SET scopes=$2,updated_at=now() WHERE seal_context='connection:' || $1::text", connectionID, scopes)
	return err
}

// SyncChannels brings grants and channels in line with every connection. It runs at startup: it backfills existing
// connections and repairs anything an older connector wrote during a rollout or rollback.
func (s *Store) SyncChannels(ctx context.Context) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = mirrorConnections(ctx, tx, nil); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
