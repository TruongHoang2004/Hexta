package ai

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/config"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	aiv1 "github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/ai/rpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// runCallTimeout bounds one unary RPC. StartRun only accepts work; inference runs asynchronously in the AI service.
const runCallTimeout = 5 * time.Second

// errRunFailed is the sanitized transport/protocol failure; RPC details never reach business errors.
var errRunFailed = errors.New("AI run request failed")

// RunClient calls the internal Python AIService (StartRun/GetRun/CancelRun) with the shared service token.
// The token authenticates the service, not a user; Go still authorizes every business decision.
type RunClient struct {
	conn   *grpc.ClientConn
	client aiv1.AIServiceClient
	token  string
}

// NewRunClient builds the client from ai.run_addr and ai.internal_token. An empty address yields a client that
// reports types.ErrAIUnavailable, so the router hands conversations to staff instead of failing startup.
// Transport is plaintext gRPC on the private service network (as the AI service serves it); TLS is not yet
// configured for this hop.
func NewRunClient(cfg *config.Config) (*RunClient, error) {
	if cfg == nil {
		return nil, errors.New("AI configuration required")
	}
	addr := strings.TrimSpace(cfg.AI.RunAddr)
	if addr == "" {
		return &RunClient{}, nil
	}
	if len(cfg.AI.InternalToken) < 24 || strings.ContainsAny(addr, "/@?#") {
		return nil, errors.New("invalid internal AI run configuration")
	}
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, errors.New("invalid internal AI run configuration")
	}
	return &RunClient{conn: conn, client: aiv1.NewAIServiceClient(conn), token: cfg.AI.InternalToken}, nil
}

// Close releases the connection; safe on an unconfigured client.
func (c *RunClient) Close() error {
	if c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

func (c *RunClient) call(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(ctx, runCallTimeout)
	return metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+c.token), cancel
}

func (c *RunClient) StartRun(ctx context.Context, input types.AIRunRequest) (types.AIRun, error) {
	if c.client == nil {
		return types.AIRun{}, types.ErrAIUnavailable
	}
	call, cancel := c.call(ctx)
	defer cancel()
	run, err := c.client.StartRun(call, startRunRequest(input))
	if status.Code(err) == codes.AlreadyExists {
		// The AI service reports ALREADY_EXISTS only when the run ID is stored with different input (a resend of the
		// same input returns the stored run). That run does not answer this request, so it is never read back.
		return types.AIRun{}, types.ErrAIRunConflict
	}
	if err != nil {
		return types.AIRun{}, errRunFailed
	}
	return runResult(run), nil
}

func (c *RunClient) GetRun(ctx context.Context, tenant, runID string) (types.AIRun, error) {
	if c.client == nil {
		return types.AIRun{}, types.ErrAIUnavailable
	}
	call, cancel := c.call(ctx)
	defer cancel()
	run, err := c.client.GetRun(call, &aiv1.RunRequest{TenantId: tenant, RunId: runID})
	if status.Code(err) == codes.NotFound {
		return types.AIRun{}, types.ErrAIRunNotFound
	}
	if err != nil {
		return types.AIRun{}, errRunFailed
	}
	return runResult(run), nil
}

func (c *RunClient) CancelRun(ctx context.Context, tenant, runID string) error {
	if c.client == nil {
		return types.ErrAIUnavailable
	}
	call, cancel := c.call(ctx)
	defer cancel()
	if _, err := c.client.CancelRun(call, &aiv1.RunRequest{TenantId: tenant, RunId: runID}); err != nil {
		return errRunFailed
	}
	return nil
}

// UpsertKnowledge pushes one authorized knowledge source. The AI service is idempotent per (source, revision), so a
// retry with the same revision is safe.
func (c *RunClient) UpsertKnowledge(ctx context.Context, tenant string, document types.KnowledgeUpsert) (string, error) {
	if c.client == nil {
		return "", types.ErrAIUnavailable
	}
	call, cancel := c.call(ctx)
	defer cancel()
	response, err := c.client.UpsertKnowledge(call, &aiv1.UpsertKnowledgeRequest{TenantId: tenant, Documents: []*aiv1.KnowledgeDocument{{
		SourceType: document.SourceType, SourceId: document.SourceID, SourceRevision: document.Revision,
		Title: document.Title, Body: document.Body, Attributes: document.Attributes, Tags: document.Tags,
	}}})
	if err != nil {
		return "", knowledgeError(err)
	}
	if results := response.GetResults(); len(results) == 1 {
		return safeOutcome(results[0].GetOutcome()), nil
	}
	return "", types.ErrKnowledgeRetryable
}

// DeleteKnowledge removes a source at revision (a tombstone fences older upserts).
func (c *RunClient) DeleteKnowledge(ctx context.Context, tenant, sourceType, sourceID string, revision int64) (string, error) {
	if c.client == nil {
		return "", types.ErrAIUnavailable
	}
	call, cancel := c.call(ctx)
	defer cancel()
	response, err := c.client.DeleteKnowledge(call, &aiv1.DeleteKnowledgeRequest{TenantId: tenant, SourceType: sourceType, SourceId: sourceID, SourceRevision: revision})
	if err != nil {
		return "", knowledgeError(err)
	}
	return safeOutcome(response.GetOutcome()), nil
}

// knowledgeError keeps only the gRPC status category: INVALID_ARGUMENT and FAILED_PRECONDITION are permanent for
// this revision; everything else (UNAVAILABLE, RESOURCE_EXHAUSTED, deadline, transport, auth) is retried later.
func knowledgeError(err error) error {
	switch status.Code(err) {
	case codes.InvalidArgument:
		return &types.KnowledgeRejectedError{Code: "invalid_argument"}
	case codes.FailedPrecondition:
		return &types.KnowledgeRejectedError{Code: "failed_precondition"}
	}
	return types.ErrKnowledgeRetryable
}

func safeOutcome(value string) string {
	switch value {
	case "created", "updated", "attributes_updated", "unchanged", "stale", "deleted", "not_found":
		return value
	}
	return "unknown"
}

func startRunRequest(input types.AIRunRequest) *aiv1.StartRunRequest {
	request := &aiv1.StartRunRequest{TenantId: input.TenantID, RunId: input.RunID, TurnId: input.TurnID, ContextRevision: input.ContextRevision,
		ControlGeneration: input.ControlGeneration, Message: input.Message, AllowGeneration: input.AllowGeneration,
		AllowKnowledgeAnswer: input.AllowKnowledgeAnswer, Constraints: append([]string(nil), input.Constraints...),
		DisabledTools: append([]string(nil), input.DisabledTools...), KnowledgeTags: append([]string(nil), input.KnowledgeTags...)}
	for _, script := range input.Scripts {
		request.Scripts = append(request.Scripts, &aiv1.Script{Id: script.ID, Trigger: script.Trigger, Text: script.Text, Active: true})
	}
	for _, item := range input.History {
		request.History = append(request.History, &aiv1.ConversationMessage{Id: item.ID, Role: item.Role, Text: item.Text})
	}
	return request
}

func runResult(run *aiv1.Run) types.AIRun {
	result := types.AIRun{RunID: run.GetRunId(), Route: run.GetRoute(), Text: run.GetText(), ScriptID: run.GetScriptId(), Reason: run.GetReason(),
		ErrorCode: run.GetErrorCode(), ContextRevision: run.GetContextRevision(), ControlGeneration: run.GetControlGeneration(),
		CandidateKind: run.GetCandidateKind(), CitedSourceIDs: append([]string(nil), run.GetCitedSourceIds()...), NeedsHuman: run.GetNeedsHuman(),
		HandoffReason: run.GetHandoffReason(), RequiresReview: run.GetRequiresReview(), Router: run.GetRouter(), RouterModel: run.GetRouterModel(),
		RouteProbability: run.GetRouteProbability(), RouterFallbackReason: run.GetRouterFallbackReason(), CustomerIntent: run.GetCustomerIntent(), Confidence: run.GetConfidence(), Simulated: run.GetSimulated(),
		Usage: types.TokenUsage{InputTokens: run.GetInputTokens(), OutputTokens: run.GetOutputTokens(), CachedInputTokens: run.GetCachedInputTokens()}}
	switch run.GetStatus() {
	case aiv1.RunStatus_RUN_STATUS_QUEUED:
		result.Status = types.AIRunQueued
	case aiv1.RunStatus_RUN_STATUS_RUNNING:
		result.Status = types.AIRunRunning
	case aiv1.RunStatus_RUN_STATUS_SUCCEEDED:
		result.Status = types.AIRunSucceeded
	case aiv1.RunStatus_RUN_STATUS_CANCELLED:
		result.Status = types.AIRunCancelled
	default:
		result.Status = types.AIRunFailed
	}
	return result
}
