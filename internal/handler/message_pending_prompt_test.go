package handler

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type sessionPromptRepo struct {
	interfaces.AgentPromptRepository
	rows  []*types.AgentPrompt
	calls int
}

func (r *sessionPromptRepo) ListBySession(
	_ context.Context, sessionID string, statuses []string,
) ([]*types.AgentPrompt, error) {
	r.calls++
	var out []*types.AgentPrompt
	for _, p := range r.rows {
		for _, s := range statuses {
			if p.SessionID == sessionID && p.Status == s {
				out = append(out, p)
			}
		}
	}
	return out, nil
}

func TestAttachPendingPrompts(t *testing.T) {
	expires := time.Now().Add(time.Hour)
	caller := types.Principal{Type: "user", ID: "u1"}
	repo := &sessionPromptRepo{rows: []*types.AgentPrompt{
		{
			ID: "p1", SessionID: "s1", AssistantMessageID: "m1", UserID: caller.StorageID(),
			Kind: types.AgentPromptKindToolApproval, ToolCallID: "call-1", Status: types.AgentPromptSuspended,
			Request: types.JSON(`{"service_name":"svc"}`), ExpiresAt: &expires,
		},
		{
			ID: "p2", SessionID: "s1", AssistantMessageID: "m2", UserID: "user:someone-else",
			Kind: types.AgentPromptKindToolApproval, Status: types.AgentPromptSuspended,
		},
	}}
	h := &MessageHandler{Prompts: repo}
	ctx := types.WithPrincipal(context.Background(), caller)

	awaiting := func(id string) *types.Message {
		return &types.Message{ID: id, RunState: types.MessageRunStateAwaitingInput}
	}
	m1, m2, done := awaiting("m1"), awaiting("m2"), &types.Message{ID: "m3"}
	h.attachPendingPrompts(ctx, "s1", []*types.Message{m1, m2, done})

	require.NotNil(t, m1.PendingPrompt)
	assert.Equal(t, "p1", m1.PendingPrompt.ID)
	assert.Equal(t, "call-1", m1.PendingPrompt.ToolCallID)
	assert.JSONEq(t, `{"service_name":"svc"}`, string(m1.PendingPrompt.Request))
	assert.Equal(t, &expires, m1.PendingPrompt.ExpiresAt)
	assert.Nil(t, m2.PendingPrompt, "another user's prompt stays hidden")
	assert.Nil(t, done.PendingPrompt)

	repo.calls = 0
	h.attachPendingPrompts(ctx, "s1", []*types.Message{{ID: "m3"}})
	assert.Equal(t, 1, repo.calls, "completed messages also restore approval history")
}

func TestRetiredSessionRestoresOpenPromptAsClosedHistory(t *testing.T) {
	caller := types.Principal{Type: types.PrincipalWebUser, ID: "u1"}
	prompt := &types.AgentPrompt{
		ID: "p1", SessionID: "legacy-schedule", AssistantMessageID: "m1", UserID: caller.StorageID(),
		TenantID: 1, Kind: types.AgentPromptKindAskUser, Status: types.AgentPromptSuspended,
	}
	h := &MessageHandler{
		Prompts: &sessionPromptRepo{rows: []*types.AgentPrompt{prompt}},
		IsRetiredAutomationSession: func(_ context.Context, tenantID uint64, sessionID string) (bool, error) {
			return tenantID == 1 && sessionID == "legacy-schedule", nil
		},
	}
	ctx := types.WithCaller(types.WithPrincipal(context.Background(), caller), types.Caller{TenantID: 1})
	m := &types.Message{ID: "m1", Role: "assistant", RunState: types.MessageRunStateAwaitingInput}
	h.attachPendingPrompts(ctx, "legacy-schedule", []*types.Message{m})
	require.Nil(t, m.PendingPrompt)
	require.True(t, m.IsCompleted)
	require.Equal(t, types.MessageRunStateInterrupted, m.RunState)
	require.Len(t, m.PromptHistory, 1)
	require.Equal(t, types.AgentPromptCanceled, m.PromptHistory[0].Status)
	require.Equal(t, types.AgentPromptSuspended, prompt.Status)
}

func TestRetiredSessionCompletesInterruptedReplies(t *testing.T) {
	h := &MessageHandler{
		IsRetiredAutomationSession: func(_ context.Context, _ uint64, sessionID string) (bool, error) {
			return sessionID == "retired", nil
		},
	}
	interrupted := &types.Message{ID: "interrupted", Role: "assistant", Content: "Partial report"}
	interactive := &types.Message{ID: "interactive", Role: "assistant"}
	h.attachPendingPrompts(context.Background(), "retired", []*types.Message{interrupted})
	h.attachPendingPrompts(context.Background(), "active", []*types.Message{interactive})
	require.True(t, interrupted.IsCompleted)
	require.Equal(t, types.MessageRunStateInterrupted, interrupted.RunState)
	require.Equal(t, "Partial report", interrupted.Content)
	require.False(t, interactive.IsCompleted)
}

func TestAttachResolvedApprovalHistory(t *testing.T) {
	caller := types.Principal{Type: "user", ID: "u1"}
	repo := &sessionPromptRepo{rows: []*types.AgentPrompt{
		{
			ID:                 "approved",
			SessionID:          "s",
			AssistantMessageID: "m",
			UserID:             caller.StorageID(),
			Kind:               types.AgentPromptKindToolApproval,
			Status:             types.AgentPromptDone,
			Response:           types.JSON(`{"approved":true}`),
		},
		{
			ID:                 "rejected",
			SessionID:          "s",
			AssistantMessageID: "m",
			UserID:             caller.StorageID(),
			Kind:               types.AgentPromptKindToolApproval,
			Status:             types.AgentPromptDone,
			Response:           types.JSON(`{"approved":false}`),
		},
		{
			ID:                 "other-owner",
			SessionID:          "s",
			AssistantMessageID: "m",
			UserID:             "other",
			Kind:               types.AgentPromptKindToolApproval,
			Status:             types.AgentPromptDone,
		},
		{
			ID:                 "other-tenant",
			TenantID:           9,
			SessionID:          "s",
			AssistantMessageID: "m",
			UserID:             caller.StorageID(),
			Kind:               types.AgentPromptKindToolApproval,
			Status:             types.AgentPromptDone,
		},
		{
			ID:                 "oauth",
			SessionID:          "s",
			AssistantMessageID: "m",
			UserID:             caller.StorageID(),
			Kind:               types.AgentPromptKindMCPOAuth,
			Status:             types.AgentPromptDone,
		},
	}}
	m := &types.Message{ID: "m", IsCompleted: true}
	(&MessageHandler{Prompts: repo}).attachPendingPrompts(
		types.WithPrincipal(context.Background(), caller),
		"s",
		[]*types.Message{m},
	)
	require.Len(t, m.PromptHistory, 2)
	require.Equal(t, "done", m.PromptHistory[0].Status)
	require.JSONEq(t, `{"approved":true}`, string(m.PromptHistory[0].Response))
	require.Nil(t, m.PendingPrompt)
}
