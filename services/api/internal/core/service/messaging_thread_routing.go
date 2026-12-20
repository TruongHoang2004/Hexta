package service

import (
	"context"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
)

// routeInbound decides which thread a customer message goes to (EPIC-013 R4, design section 4.3) and returns it
// locked. candidate is the thread of the customer and the agent their connection points to now (the tenant's default
// agent for a simulator thread); it is created when the rule needs it and it does not exist. The caller holds the
// connection row's share lock (ingress), so the connection's agent cannot change underneath, and this function locks
// every thread of the customer before deciding:
//
//  1. an engaged thread that waits for a member or that a member handles keeps receiving the customer's messages,
//     whatever agent the connection points to now (E2): a person is involved and must not lose the customer;
//  2. an engaged thread the bot handles keeps them while its agent is still the connection's agent;
//  3. an engaged thread the bot handles whose connection now points to another agent has its bot session closed
//     (rerouted), and the message goes to the thread of the connection's current agent;
//  4. otherwise the message goes to the thread of the customer and the connection's current agent (D13).
//
// What the message then does to that thread (start, append, wait, history) is placeInbound's.
func routeInbound(ctx context.Context, r repository.MessagingStore, candidate types.MessagingThread, now time.Time) (*types.MessagingThread, *apperrors.Error) {
	// Two passes at most: the second runs after the candidate was inserted, with every thread of the customer locked.
	for range 2 {
		threads, err := r.CustomerThreads(ctx, candidate.TenantID, candidate.ExternalKey)
		if err != nil {
			return nil, err
		}
		var engaged, own *types.MessagingThread
		for i := range threads {
			if threads[i].Engaged() {
				engaged = &threads[i]
			}
			if threads[i].AgentID == candidate.AgentID {
				own = &threads[i]
			}
		}
		if engaged != nil {
			if engaged.State != types.ThreadBot || engaged.AgentID == candidate.AgentID {
				return engaged, nil
			}
			if err := rerouteBotThread(ctx, r, engaged, candidate.AgentID, now); err != nil {
				return nil, err
			}
		}
		if own != nil {
			return own, nil
		}
		if err := r.InsertThread(ctx, candidate); err != nil {
			return nil, err
		}
	}
	return nil, apperrors.ErrSystemError(ctx, "conversation thread could not be resolved")
}

// rerouteBotThread closes the bot session of a thread whose connection now points to another agent (rule 3): the old
// agent's bot stops, its unsent replies are cancelled and its pending draft is dropped. The thread goes idle and keeps
// its history; the customer continues on the new agent's thread.
func rerouteBotThread(ctx context.Context, r repository.MessagingStore, thread *types.MessagingThread, toAgent string, now time.Time) *apperrors.Error {
	turn, err := r.CurrentTurn(ctx, thread.TenantID, thread.ID)
	if err != nil {
		return err
	}
	if turn == nil {
		return apperrors.ErrSystemError(ctx, "bot thread has no open session")
	}
	cancelled, err := endSession(ctx, r, thread, turn, types.TurnClosure{Cause: types.TurnCloseRerouted}, false, now)
	if err != nil {
		return err
	}
	return r.Audit(ctx, thread.TenantID, types.BotActorID, "messaging.rerouted", "messaging_turn", turn.ID, map[string]any{
		"thread_id": thread.ID, "from_agent_id": thread.AgentID, "to_agent_id": toAgent, "version": turn.Version, "cancelled_bot_sends": cancelled,
	})
}
