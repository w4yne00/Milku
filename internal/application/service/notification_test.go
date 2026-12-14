package service

import (
	"fmt"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestNotificationHistoryCursorAndOwnerIsolation(t *testing.T) {
	f := newAutomationFixture(t)
	svc := NewNotificationService(f.db)
	svc.now = func() time.Time { return f.now }
	for i := 0; i < 25; i++ {
		svc.Notify(f.ctx, &types.Notification{
			ID: fmt.Sprintf("n-%02d", i), TenantID: automationTenant, UserID: "u",
			Kind: "system.notice", Title: "done", CreatedAt: f.now,
		})
	}
	svc.Notify(f.ctx, &types.Notification{
		TenantID: automationTenant, UserID: "other",
		Kind: "system.notice", Title: "private", CreatedAt: f.now,
	})
	svc.Notify(f.ctx, &types.Notification{
		TenantID: automationTenant + 1, UserID: "u",
		Kind: "system.notice", Title: "other tenant", CreatedAt: f.now,
	})
	page, err := svc.List(f.ctx, 20, false, "")
	require.NoError(t, err)
	require.Len(t, page.Items, 20)
	require.EqualValues(t, 25, page.Unread)
	require.Equal(t, "n-24", page.Items[0].ID)
	require.NotEmpty(t, page.NextCursor)
	// A new arrival and a deleted boundary row must not shift the second page.
	svc.Notify(f.ctx, &types.Notification{
		TenantID: automationTenant, UserID: "u",
		Kind: "system.notice", Title: "new", CreatedAt: f.now.Add(time.Minute),
	})
	require.NoError(t, f.db.Delete(&types.Notification{}, "id = ?", page.Items[19].ID).Error)
	next, err := svc.List(f.ctx, 20, false, page.NextCursor)
	require.NoError(t, err)
	require.Len(t, next.Items, 5)
	require.Equal(t, "n-04", next.Items[0].ID)
	require.Equal(t, "n-00", next.Items[4].ID)
	require.Empty(t, next.NextCursor)
	_, err = svc.List(f.ctx, 20, false, "broken")
	require.Error(t, err)
}

func TestNotificationsHideLegacyAutomationEventsAndPrompts(t *testing.T) {
	f := newAutomationFixture(t)
	svc := NewNotificationService(f.db)
	a := f.create(t, types.AutomationPatch{})
	prompt := &types.AgentPrompt{
		ID: "prompt", TenantID: automationTenant, UserID: automationGrantUser("u"),
		SessionID: "chat", Kind: types.AgentPromptKindToolApproval,
		Status: types.AgentPromptSuspended, CreatedAt: f.now,
	}
	require.NoError(t, f.db.Create(prompt).Error)
	require.NoError(t, f.db.Create(&types.AutomationRun{
		ID: "run", AutomationID: a.ID, TenantID: automationTenant, SessionID: "chat", PendingPromptID: prompt.ID,
		Status: types.AutomationRunAwaitingApproval, ScheduledAt: f.now, UpdatedAt: f.now,
	}).Error)
	for _, row := range []*types.Notification{
		{ID: "notice", Kind: "system.notice"},
		{ID: "automation", Kind: types.NotificationAutomationSucceeded, SourceType: "automation"},
		{ID: "legacy", Kind: types.NotificationAutomationAwaitingApproval},
	} {
		row.TenantID, row.UserID, row.CreatedAt = automationTenant, "u", f.now
		svc.Notify(f.ctx, row)
	}

	page, err := svc.List(f.ctx, 20, false, "")
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Equal(t, "notice", page.Items[0].ID)
	require.EqualValues(t, 1, page.Unread)
	require.NotNil(t, page.Pending)
	require.Empty(t, page.Pending)
}

func TestNotificationClearReadOnlyTouchesCallersReadHistory(t *testing.T) {
	f := newAutomationFixture(t)
	svc := NewNotificationService(f.db)
	svc.now = func() time.Time { return f.now }
	rows := []*types.Notification{
		{ID: "read", TenantID: automationTenant, UserID: "u", ReadAt: &f.now},
		{ID: "unread", TenantID: automationTenant, UserID: "u"},
		{ID: "other-user", TenantID: automationTenant, UserID: "other", ReadAt: &f.now},
		{ID: "other-tenant", TenantID: automationTenant + 1, UserID: "u", ReadAt: &f.now},
	}
	for _, row := range rows {
		row.Kind = "system.notice"
		svc.Notify(f.ctx, row)
	}
	require.NoError(t, svc.ClearRead(f.ctx))
	var remaining []types.Notification
	require.NoError(t, f.db.Order("id").Find(&remaining).Error)
	require.Len(t, remaining, 3)
	require.Equal(t, "other-tenant", remaining[0].ID)
	require.Equal(t, "other-user", remaining[1].ID)
	require.Equal(t, "unread", remaining[2].ID)
	require.NoError(t, svc.MarkRead(f.ctx, []string{"unread", "other-user"}))
	page, err := svc.List(f.ctx, 20, true, "")
	require.NoError(t, err)
	require.Empty(t, page.Items)
	require.EqualValues(t, 1, page.ReadCount)
	require.Zero(t, page.Unread)
}

func TestNotificationRetentionKeepsRecentRecords(t *testing.T) {
	f := newAutomationFixture(t)
	svc := NewNotificationService(f.db)
	svc.now = func() time.Time { return f.now }
	for _, row := range []*types.Notification{
		{ID: "expired", CreatedAt: f.now.Add(-31 * 24 * time.Hour)},
		{ID: "recent", CreatedAt: f.now.Add(-29 * 24 * time.Hour)},
	} {
		row.TenantID, row.UserID, row.Kind = automationTenant, "u", "system.notice"
		svc.Notify(f.ctx, row)
	}
	require.NoError(t, svc.Prune(f.ctx))
	page, err := svc.List(f.ctx, 20, false, "")
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Equal(t, "recent", page.Items[0].ID)
}
