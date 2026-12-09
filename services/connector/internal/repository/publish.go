package repository

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/publishing"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/service"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// EnqueuePublish records an intent; a redelivered attempt_id is ignored.
func (s *Store) EnqueuePublish(ctx context.Context, intent publishing.PublishRequested, now time.Time) error {
	payload, err := json.Marshal(intent)
	if err != nil {
		return err
	}
	_, err = s.Pool.Exec(ctx, `INSERT INTO connector.publish_jobs(attempt_id,post_id,channel_id,intent,stage,available_at,created_at)
		VALUES($1,$2,$3,$4,'queued',now(),$5) ON CONFLICT(attempt_id) DO NOTHING`, intent.AttemptID, intent.PostID, intent.ChannelID, payload, now)
	return err
}

// ClaimPublish leases one due job under a new fence.
func (s *Store) ClaimPublish(ctx context.Context) (*service.PublishJob, error) {
	var job service.PublishJob
	var intent []byte
	var committed *time.Time
	err := s.Pool.QueryRow(ctx, `UPDATE connector.publish_jobs SET fence=fence+1,available_at=now()+$1::interval
		WHERE attempt_id=(SELECT attempt_id FROM connector.publish_jobs WHERE stage<>'done' AND available_at<=now()
			ORDER BY available_at,attempt_id FOR UPDATE SKIP LOCKED LIMIT 1)
		RETURNING intent,stage,provider_state,external_post_id,committed_at,fence`, service.PublishLease).
		Scan(&intent, &job.Stage, &job.State, &job.ExternalID, &committed, &job.Fence)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if committed != nil {
		job.CommittedAt = *committed
	}
	return &job, json.Unmarshal(intent, &job.Intent)
}

// PublishGrant matches the channel on every identity the intent carries, so no other tenant's token can be used.
func (s *Store) PublishGrant(ctx context.Context, intent publishing.PublishRequested) (*service.PublishGrant, error) {
	var g service.PublishGrant
	err := s.Pool.QueryRow(ctx, `SELECT g.access_ciphertext,g.key_version,g.seal_context FROM connector.channels c
		JOIN connector.grants g ON g.id=c.grant_id AND g.tenant_id=c.tenant_id
		WHERE c.id=$1 AND c.tenant_id=$2 AND c.platform=$3 AND c.account_id=$4`, intent.ChannelID, intent.TenantID, intent.Platform, intent.AccountID).
		Scan(&g.Credential.Ciphertext, &g.Credential.KeyVersion, &g.SealContext)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &g, nil
}

// SavePublish writes an update and its report atomically. A worker whose job was claimed again changes nothing.
func (s *Store) SavePublish(ctx context.Context, job service.PublishJob, u service.PublishUpdate) error {
	state := u.State
	if state == nil {
		state = map[string]string{}
	}
	status := ""
	if u.Stage == service.StageDone && u.Report != nil {
		status = u.Report.Status
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE connector.publish_jobs SET stage=$3,provider_state=$4,external_post_id=$5,status=NULLIF($6,''),
		available_at=now()+$7::interval,committed_at=CASE WHEN $3='committing' THEN now() ELSE committed_at END
		WHERE attempt_id=$1 AND fence=$2 AND stage<>'done' AND ($3<>'committing' OR available_at>now())`,
		job.Intent.AttemptID, job.Fence, u.Stage, state, u.ExternalID, status, u.Wait)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return service.ErrLeaseLost
	}
	if u.Report != nil {
		if err = u.Report.Validate(); err != nil {
			return err
		}
		payload, err := json.Marshal(u.Report)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO connector.outbound_events(id,topic,event_key,payload,state,available_at) VALUES($1,$2,$3,$4,'pending',now())`,
			uuid.NewString(), publishing.PublishCompletedTopic, u.Report.Key(), payload); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

var _ service.PublishStore = (*Store)(nil)
