package repository

import (
	"context"
	"database/sql"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"gorm.io/gorm"
)

// ReplyBaselineRepository reads the reply-flow baseline for operator tooling (cmd/reply-baseline). Every query runs
// in one read-only REPEATABLE READ transaction so the counts agree (REP-009); nothing is written.
type ReplyBaselineRepository struct{ db *gorm.DB }

func NewReplyBaselineRepository(db *gorm.DB) *ReplyBaselineRepository {
	return &ReplyBaselineRepository{db: db}
}

// replyJobs is the window's router jobs with their trigger message and, when sent, the sent message. Parameters:
// from, to, tenant, tenant.
const replyJobs = `WITH jobs AS (
	SELECT p.status, COALESCE(p.route, 'none') AS route, p.requested_by IS NULL AS customer, p.text IS NOT NULL AS decided_text,
		p.edited, p.updated_at, m.created_at AS inbound_at, s.created_at AS sent_at
	FROM messaging_reply_proposals p
	JOIN messaging_messages m ON m.tenant_id = p.tenant_id AND m.id = p.trigger_message_id
	LEFT JOIN messaging_messages s ON s.tenant_id = p.tenant_id AND s.id = p.sent_message_id
	WHERE p.created_at >= ? AND p.created_at < ? AND (? = '' OR p.tenant_id = ?)
)`

const replyLatencySelect = `SELECT count(ms) AS count, COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY ms), 0) AS p50,
	COALESCE(percentile_cont(0.9) WITHIN GROUP (ORDER BY ms), 0) AS p90, COALESCE(avg(ms), 0) AS avg, COALESCE(max(ms), 0) AS max`

// ReplyBaseline reports the reply-flow baseline of one tenant (or every tenant when tenant is empty) for proposals
// created in [from, to); the needs-human snapshot is taken at query time.
func (r *ReplyBaselineRepository) ReplyBaseline(ctx context.Context, tenant string, from, to time.Time) (types.ReplyBaseline, *apperrors.Error) {
	report := types.ReplyBaseline{
		Tenant: tenant, From: from, To: to,
		Outcomes: map[string]int64{}, OutcomesByRoute: map[string]map[string]int64{},
		AutoSent:         types.ReplyAutoSent{ByRoute: map[string]int64{}},
		InboundToReply:   map[string]types.ReplyLatency{},
		HandoffsByReason: map[string]types.ReplyHandoffCount{}, OpenTurnsByNeedsHumanReason: map[string]int64{},
	}
	window := []any{from, to, tenant, tenant}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var outcomes []struct {
			Status, Route string
			Customer      bool
			Edited        sql.NullBool
			Count         int64
		}
		if err := tx.Raw(replyJobs+` SELECT status, route, customer, edited, count(*) AS count FROM jobs GROUP BY status, route, customer, edited`, window...).Scan(&outcomes).Error; err != nil {
			return err
		}
		for _, o := range outcomes {
			report.Proposals.Total += o.Count
			if o.Customer {
				report.Proposals.CustomerTriggered += o.Count
			} else {
				report.Proposals.PersonRequested += o.Count
			}
			report.Outcomes[o.Status] += o.Count
			if report.OutcomesByRoute[o.Route] == nil {
				report.OutcomesByRoute[o.Route] = map[string]int64{}
			}
			report.OutcomesByRoute[o.Route][o.Status] += o.Count
			switch o.Status {
			case types.ProposalAutoSent:
				report.AutoSent.Total += o.Count
				report.AutoSent.ByRoute[o.Route] += o.Count
			case types.ProposalSent:
				switch {
				case !o.Edited.Valid:
					report.Sent.Unknown += o.Count
				case o.Edited.Bool:
					report.Sent.Edited += o.Count
				default:
					report.Sent.Unedited += o.Count
				}
			}
		}
		if err := tx.Raw(replyJobs+`, d AS (
				SELECT EXTRACT(EPOCH FROM (CASE WHEN status = 'auto_sent' THEN sent_at ELSE updated_at END) - inbound_at) * 1000 AS ms
				FROM jobs WHERE customer AND status IN ('auto_sent', 'pending', 'handed_off', 'no_candidate'))
			`+replyLatencySelect+` FROM d`, window...).Scan(&report.InboundToDecision).Error; err != nil {
			return err
		}
		for key, status := range map[string]string{"auto_sent": types.ProposalAutoSent, "staff_sent": types.ProposalSent} {
			var latency types.ReplyLatency
			if err := tx.Raw(replyJobs+`, d AS (SELECT EXTRACT(EPOCH FROM sent_at - inbound_at) * 1000 AS ms FROM jobs WHERE status = ? AND sent_at IS NOT NULL)
				`+replyLatencySelect+` FROM d`, append(window, status)...).Scan(&latency).Error; err != nil {
				return err
			}
			report.InboundToReply[key] = latency
		}
		if err := tx.Raw(replyJobs+` SELECT
				count(*) FILTER (WHERE status IN ('pending', 'sent', 'auto_sent', 'discarded', 'handed_off', 'no_candidate') OR (status = 'superseded' AND decided_text)) AS decided,
				count(*) FILTER (WHERE status = 'handed_off') AS handoffs
			FROM jobs WHERE customer`, window...).Row().Scan(&report.DecidedCustomerJobs, &report.RouterHandoffs); err != nil {
			return err
		}
		if report.DecidedCustomerJobs > 0 {
			report.HandoffRate = float64(report.RouterHandoffs) / float64(report.DecidedCustomerJobs)
		}
		var handoffs []struct {
			Reason string
			Bot    bool
			Count  int64
		}
		if err := tx.Raw(`SELECT COALESCE(NULLIF(after_state->>'reason', ''), 'none') AS reason, user_id = ? AS bot, count(*) AS count
			FROM audit_logs WHERE action = 'messaging.handoff' AND created_at >= ? AND created_at < ? AND (? = '' OR tenant_id = ?)
			GROUP BY 1, 2`, types.BotActorID, from, to, tenant, tenant).Scan(&handoffs).Error; err != nil {
			return err
		}
		for _, h := range handoffs {
			count := report.HandoffsByReason[h.Reason]
			if h.Bot {
				count.Bot += h.Count
			} else {
				count.Staff += h.Count
			}
			report.HandoffsByReason[h.Reason] = count
		}
		var open []struct {
			Reason string
			Count  int64
		}
		if err := tx.Raw(`SELECT COALESCE(needs_human_reason, 'none') AS reason, count(*) AS count FROM messaging_turns
			WHERE lifecycle = 'open' AND needs_human AND (? = '' OR tenant_id = ?) GROUP BY 1`, tenant, tenant).Scan(&open).Error; err != nil {
			return err
		}
		for _, o := range open {
			report.OpenTurnsByNeedsHumanReason[o.Reason] = o.Count
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return report, apperrors.ErrSystemError(ctx, "reply baseline read failed")
	}
	return report, nil
}
