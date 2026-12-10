package repository

import (
	"context"
	"sync/atomic"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/packages/shared/pkg/outbox"
	"gorm.io/gorm"
)

// IOutboxRepository is the lease store the shared relay drives (packages/shared/pkg/outbox).
type IOutboxRepository = outbox.Store

// OutboxRepository leases events for publication from one or more outbox tables. Each bounded context owns its own
// table (DDD plan phase 2.2); a process relays only the tables of the contexts it hosts. A lease is a committed fence,
// so no transaction or row lock is held while the relay performs network I/O.
type OutboxRepository struct {
	db     *gorm.DB
	tables []string
	next   atomic.Uint64
}

// NewOutboxRepository relays the given outbox tables, or the publishing outbox when none is named. A table name that is
// not an outbox table panics at wiring time.
func NewOutboxRepository(db *gorm.DB, tables ...string) *OutboxRepository {
	if len(tables) == 0 {
		tables = []string{outbox.Publishing}
	}
	for _, table := range tables {
		if !outbox.ValidTable(table) {
			panic("outbox: unknown table " + table)
		}
	}
	return &OutboxRepository{db: db, tables: tables}
}

func outboxError(ctx context.Context) *apperrors.Error {
	return apperrors.ErrSystemError(ctx, "outbox persistence operation failed")
}

type outboxRow struct {
	ID          string
	TenantID    string
	EventType   string
	AggregateID string
	Payload     string
	Fence       int64
	Attempts    int
	CreatedAt   time.Time
}

// ClaimEvent leases the oldest due event of the next outbox that has one, including an event whose earlier lease
// expired. Tables are tried round-robin so one busy context cannot starve another. It returns nil when none is due.
func (r *OutboxRepository) ClaimEvent(ctx context.Context) (*outbox.Event, *apperrors.Error) {
	db := r.db.WithContext(ctx)
	start := int(r.next.Add(1))
	for i := range r.tables {
		table := r.tables[(start+i)%len(r.tables)]
		if err := db.Exec(outbox.ExhaustSQL(table), outbox.MaxAttempts).Error; err != nil {
			return nil, outboxError(ctx)
		}
		var rows []outboxRow
		if err := db.Raw(outbox.ClaimSQL(table), outbox.LeaseSeconds, outbox.MaxAttempts).Scan(&rows).Error; err != nil {
			return nil, outboxError(ctx)
		}
		if len(rows) == 0 {
			continue
		}
		row := rows[0]
		return &outbox.Event{ID: row.ID, TenantID: row.TenantID, EventType: row.EventType, AggregateID: row.AggregateID, Payload: row.Payload,
			Fence: row.Fence, Attempts: row.Attempts, CreatedAt: row.CreatedAt, Table: table}, nil
	}
	return nil, nil
}

// FinishEvent records the publication outcome only while the caller still holds the lease. A failed attempt backs
// off exponentially (capped at 300 seconds) and is marked failed after the final attempt.
func (r *OutboxRepository) FinishEvent(ctx context.Context, event *outbox.Event, published bool) *apperrors.Error {
	if !outbox.ValidTable(event.Table) {
		return outboxError(ctx)
	}
	var result *gorm.DB
	if published {
		result = r.db.WithContext(ctx).Exec(outbox.PublishedSQL(event.Table), event.ID, event.Fence)
	} else {
		result = r.db.WithContext(ctx).Exec(outbox.RetrySQL(event.Table), outbox.MaxAttempts, event.ID, event.Fence)
	}
	if result.Error != nil {
		return outboxError(ctx)
	}
	if result.RowsAffected != 1 {
		return apperrors.ErrConflict(ctx, "outbox event", "lease lost")
	}
	return nil
}
