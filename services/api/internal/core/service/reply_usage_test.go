package service

import (
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// Tenant statistics (EPIC-012): the token use of the AI run behind a proposal is kept on the proposal. It is informational
// and never changes a decision.

func TestAIRunTokenUsageIsStoredOnTheProposal(t *testing.T) {
	b := newBotFixture(t, types.ReplyModeSuggest)
	b.ai.run = groundedAnswer()
	b.ai.run.Usage = types.TokenUsage{InputTokens: 1200, OutputTokens: 80, CachedInputTokens: 900}
	message := b.customer(t, "usage-1", "áo thun giá bao nhiêu")
	b.route(t)
	turn := b.turnOf(t, message.ThreadID)
	rows := b.proposals(t, turn.ID)
	require.Len(t, rows, 1)
	require.Equal(t, int64(1200), rows[0].AIInputTokens)
	require.Equal(t, int64(80), rows[0].AIOutputTokens)
	require.Equal(t, int64(900), rows[0].AICachedInputTokens)
}

func TestAIRunWithoutUsageStoresZero(t *testing.T) {
	b := newBotFixture(t, types.ReplyModeSuggest)
	b.ai.run = groundedAnswer()
	message := b.customer(t, "usage-2", "áo thun giá bao nhiêu")
	b.route(t)
	rows := b.proposals(t, b.turnOf(t, message.ThreadID).ID)
	require.Len(t, rows, 1)
	require.Zero(t, rows[0].AIInputTokens+rows[0].AIOutputTokens+rows[0].AICachedInputTokens)
}

func TestImplausibleUsageIsBoundedBeforeItIsStored(t *testing.T) {
	b := newBotFixture(t, types.ReplyModeSuggest)
	b.ai.run = groundedAnswer()
	// A faulty report: negative output, cached above input, input beyond any context window.
	b.ai.run.Usage = types.TokenUsage{InputTokens: 9_000_000_000, OutputTokens: -5, CachedInputTokens: 9_500_000_000}
	message := b.customer(t, "usage-3", "áo thun giá bao nhiêu")
	b.route(t)
	rows := b.proposals(t, b.turnOf(t, message.ThreadID).ID)
	require.Len(t, rows, 1)
	require.Equal(t, types.MaxTokenUsage, rows[0].AIInputTokens)
	require.Equal(t, int64(0), rows[0].AIOutputTokens)
	require.Equal(t, types.MaxTokenUsage, rows[0].AICachedInputTokens)
}

func TestBotSendActionStoresBoundedUsage(t *testing.T) {
	b, refs := actionsFixture(t, types.ReplyModeSuggest)
	message := b.customer(t, "c1", "giá áo")
	turn := b.turnOf(t, message.ThreadID)
	request := uuid.NewString()
	result, err := botSend(b, refs.bot, turn, types.BotSendInput{RequestID: request, Route: types.RouteAnswer, Source: types.SourceAI, Text: "Dạ áo giá 200k ạ",
		Usage: types.TokenUsage{InputTokens: 500, OutputTokens: 40, CachedInputTokens: 600}})
	require.Nil(t, err)
	require.Equal(t, types.ProposalPending, result.Status)
	rows := b.proposals(t, turn.ID)
	require.Len(t, rows, 1)
	// The cached part can never exceed the input: the bot's report is untrusted.
	require.Equal(t, [3]int64{500, 40, 500}, [3]int64{rows[0].AIInputTokens, rows[0].AIOutputTokens, rows[0].AICachedInputTokens})
}
