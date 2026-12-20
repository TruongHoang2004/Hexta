//go:build w7apending

package service

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/messagingmodel"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/google/uuid"
)

// Customer messages and staff replies racing on one thread still get dense, unique per-thread numbers (EPIC-013 R1,
// design invariant 5): every write path takes the number under the thread row lock. Each returned message carries
// the number it was stored with, the thread's last_seq equals the message count, and the session's range covers
// them all. Closing the session ends its range there; the next customer message opens a session right after it.
func TestThreadSeqUnderConcurrentInboundAndSend(t *testing.T) {
	f, s, first, turn := messagingFixture(t)
	ctx := context.Background()
	turn, err := s.Command(ctx, f.tenant, f.sale, turn.ID, "claim", types.MessagingCommand{ExpectedVersion: turn.Version})
	if err != nil {
		t.Fatal(err)
	}
	const inbound, replies = 8, 4
	var mu sync.Mutex
	returned := map[string]int64{first.ID: first.ThreadSeq}
	record := func(message *types.MessagingMessage) {
		mu.Lock()
		defer mu.Unlock()
		returned[message.ID] = message.ThreadSeq
	}
	start := make(chan struct{})
	failures := make(chan error, inbound+replies)
	var wg sync.WaitGroup
	for i := range inbound {
		wg.Go(func() {
			<-start
			message, err := s.Inbound(ctx, f.tenant, f.peer, types.MessagingInbound{ExternalKey: "customer-1", DisplayName: "Customer", Body: fmt.Sprintf("question %d", i), RequestKey: uuid.NewString()})
			if err != nil {
				failures <- err
				return
			}
			record(message)
		})
	}
	wg.Go(func() {
		<-start
		for i := range replies {
			key := uuid.NewString()
			// A reply needs the latest version and context: a customer message landing first is a conflict to retry.
			for attempt := 0; ; attempt++ {
				detail, err := s.Detail(ctx, f.tenant, f.sale, first.ThreadID, types.MessagingQuery{Limit: 1})
				if err != nil {
					failures <- err
					return
				}
				current := detail.Conversation.Turn
				message, err := s.SendSimulation(ctx, f.tenant, f.sale, current.ID, types.MessagingCommand{ExpectedVersion: current.Version,
					ContextRevision: current.ContextRevision, Body: fmt.Sprintf("answer %d", i), RequestKey: key})
				if err == nil {
					record(message)
					break
				}
				if err.HTTPStatus != 409 || attempt > 50 {
					failures <- err
					return
				}
			}
		}
	})
	close(start)
	wg.Wait()
	close(failures)
	for err := range failures {
		t.Fatal(err)
	}

	total := int64(1 + inbound + replies)
	var rows []messagingmodel.Message
	if err := f.db.Where("tenant_id = ? AND thread_id = ?", f.tenant, first.ThreadID).Order("thread_seq").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if int64(len(rows)) != total {
		t.Fatalf("stored %d messages, want %d", len(rows), total)
	}
	numbers := make([]int64, 0, len(rows))
	for _, row := range rows {
		if row.ThreadSeq == nil || returned[row.ID] != *row.ThreadSeq {
			t.Fatalf("message %s returned number %d, stored %v", row.ID, returned[row.ID], row.ThreadSeq)
		}
		numbers = append(numbers, *row.ThreadSeq)
	}
	if !sort.SliceIsSorted(numbers, func(i, j int) bool { return numbers[i] < numbers[j] }) || numbers[0] != 1 || numbers[len(numbers)-1] != total {
		t.Fatal("numbers are not dense from 1", numbers)
	}
	if findings := testutil.ThreadSeqFindings(t, f.db); len(findings) != 0 {
		t.Fatal("numbering check", findings)
	}
	sessions, err := s.Sessions(ctx, f.tenant, f.sale, first.ThreadID, types.MessagingQuery{Limit: 10})
	if err != nil || len(sessions.Items) != 1 || sessions.Items[0].MessageCount != total || sessions.Items[0].Turn.FirstSeq != 1 ||
		sessions.Items[0].Turn.LastSeq != nil || sessions.Items[0].FirstMessageID != first.ID {
		t.Fatal("the open session covers every message", sessions, err)
	}

	// Closing ends the range at the thread's last number; the next customer message opens a session after it.
	detail, err := s.Detail(ctx, f.tenant, f.sale, first.ThreadID, types.MessagingQuery{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CloseSession(ctx, f.tenant, f.sale, detail.Conversation.Turn.ID, types.SessionInput{ExpectedVersion: detail.Conversation.Turn.Version, Outcome: "consulted"}); err != nil {
		t.Fatal(err)
	}
	next, err := s.Inbound(ctx, f.tenant, f.peer, types.MessagingInbound{ExternalKey: "customer-1", DisplayName: "Customer", Body: "one more thing", RequestKey: uuid.NewString()})
	if err != nil || next.ThreadSeq != total+1 {
		t.Fatal("the next message continues the numbering", next, err)
	}
	sessions, err = s.Sessions(ctx, f.tenant, f.sale, first.ThreadID, types.MessagingQuery{Limit: 10})
	if err != nil || len(sessions.Items) != 2 {
		t.Fatal("two sessions", sessions, err)
	}
	opened, closed := sessions.Items[0], sessions.Items[1]
	if closed.Turn.LastSeq == nil || *closed.Turn.LastSeq != total || closed.MessageCount != total ||
		opened.Turn.FirstSeq != total+1 || opened.MessageCount != 1 || opened.FirstMessageID != next.ID || opened.Turn.OpenedAt.Sub(next.CreatedAt).Abs() > time.Microsecond {
		t.Fatal("ranges after close", opened, closed)
	}
	if findings := testutil.ThreadSeqFindings(t, f.db); len(findings) != 0 {
		t.Fatal("numbering check after close", findings)
	}
}
