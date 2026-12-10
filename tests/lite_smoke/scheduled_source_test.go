package lite_smoke_test

import (
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/require"
)

func registerScheduledGitLabSource(t *testing.T, client *http.Client, baseURL, token, kbID, schedule string) (string, func()) {
	t.Helper()
	const sourceToken = "smoke-docs-reader"
	var updated atomic.Bool
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != sourceToken {
			http.Error(w, "invalid source credentials", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v4/user":
			_, _ = io.WriteString(w, `{"id":2}`)
		case "/api/v4/projects/1":
			_, _ = io.WriteString(w, `{"id":1,"name":"operations","default_branch":"main"}`)
		case "/api/v4/projects/1/repository/commits/main":
			if updated.Load() {
				_, _ = io.WriteString(w, `{"id":"rev2"}`)
			} else {
				_, _ = io.WriteString(w, `{"id":"rev1"}`)
			}
		case "/api/v4/projects/1/repository/compare":
			_, _ = io.WriteString(w, `{"diffs":[{"old_path":"docs/inspection.md","new_path":"docs/inspection.md"}]}`)
		case "/api/v4/projects/1/repository/tree":
			if r.URL.Query().Get("path") != "docs" {
				http.Error(w, "unexpected source path", http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, `[{"name":"inspection.md","path":"docs/inspection.md","type":"blob"}]`)
		case "/api/v4/projects/1/repository/files/docs/inspection.md/raw":
			w.Header().Set("Content-Type", "text/plain")
			if updated.Load() {
				_, _ = io.WriteString(w, "# Inspection plan\n\nScheduled inspection code: Meridian-5163.\n")
			} else {
				_, _ = io.WriteString(w, "# Inspection plan\n\nScheduled inspection code: Atlas-4017.\n")
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(source.Close)

	endpoint := baseURL + "/api/v1/datasource"
	var created struct{ ID string }
	doJSON(t, client, http.MethodPost, endpoint, token, map[string]any{
		"knowledge_base_id": kbID,
		"type":              "gitlab",
		"name":              "Authorized operations documents",
		"sync_schedule":     schedule,
		"sync_mode":         "incremental",
		"status":            "active",
		"config": map[string]any{
			"credentials": map[string]any{"base_url": source.URL, "access_token": sourceToken},
			"settings": map[string]any{
				"projects": []map[string]any{{"project_id": "1", "paths": []string{"docs"}}},
			},
		},
	}, http.StatusCreated, &created)
	require.NotEmpty(t, created.ID)
	return created.ID, func() { updated.Store(true) }
}

func waitForScheduledGitLabSync(t *testing.T, client *http.Client, baseURL, token, sourceID string, shutdownBy time.Time) {
	t.Helper()
	endpoint := baseURL + "/api/v1/datasource/" + sourceID
	// Leave the server's full shutdown window before the next scheduled call.
	for time.Now().Before(shutdownBy) {
		var logs []struct {
			Status    string
			StartedAt time.Time `json:"started_at"`
		}
		doJSON(t, client, http.MethodGet, endpoint+"/logs?limit=1", token, nil, http.StatusOK, &logs)
		if len(logs) == 1 && logs[0].Status == "success" {
			// The terminal log is written before the data source's cursor.
			var source struct {
				LastSyncAt *time.Time `json:"last_sync_at"`
			}
			doJSON(t, client, http.MethodGet, endpoint, token, nil, http.StatusOK, &source)
			if source.LastSyncAt != nil && !source.LastSyncAt.Before(logs[0].StartedAt) && time.Now().Before(shutdownBy) {
				return
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatal("GitLab sync did not finish before the shutdown window")
}

func waitForScheduledGitLabContent(t *testing.T, client *http.Client, baseURL, token, kbID, marker string) {
	t.Helper()
	// Search can only find each marker after the scheduled import is parsed and indexed.
	for deadline := time.Now().Add(45 * time.Second); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
		var search struct {
			Data []struct{ Content string }
		}
		doJSON(t, client, http.MethodPost, baseURL+"/api/v1/knowledge-search", token, map[string]any{
			"query":              marker,
			"knowledge_base_ids": []string{kbID},
			"rerank":             map[string]any{"enabled": false},
		}, http.StatusOK, &search)
		for _, hit := range search.Data {
			if strings.Contains(hit.Content, marker) {
				return
			}
		}
	}
	t.Fatalf("scheduled GitLab content %s was not indexed", marker)
}

func seedLegacyAutomation(t *testing.T, dbPath string, tenantID uint64, userID string) func(*testing.T) {
	t.Helper()
	const automationID, runID = "lite-smoke-legacy", "lite-smoke-legacy-run"
	db, err := sql.Open("sqlite3", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	// run_once makes the old scheduler pick up this task even after its original slot passes.
	due := time.Now().UTC().Add(-time.Minute)
	_, err = db.Exec(`INSERT INTO automations
		(id, tenant_id, owner_user_id, name, enabled, instruction, trigger_config, misfire_policy,
		 next_run_at, created_at, updated_at)
		VALUES (?, ?, ?, 'Legacy report', 1, 'Return the weekly report.', ?, 'run_once', ?, ?, ?)`,
		automationID, tenantID, userID, `{"type":"cron","expr":"*/5 * * * *","timezone":"UTC"}`, due, due, due)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO automation_runs
		(id, automation_id, tenant_id, scheduled_at, trigger_kind, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, 'manual', 'queued', ?, ?)`, runID, automationID, tenantID, due, due, due)
	require.NoError(t, err)

	return func(t *testing.T) {
		t.Helper()
		var status string
		var startedAt sql.NullTime
		err := db.QueryRow(`SELECT status, started_at FROM automation_runs WHERE id = ?`, runID).Scan(&status, &startedAt)
		require.NoError(t, err)
		require.Equal(t, "queued", status)
		require.False(t, startedAt.Valid, "legacy queued run was claimed")

		var count int
		err = db.QueryRow(`SELECT COUNT(*) FROM automation_runs WHERE automation_id = ?`, automationID).Scan(&count)
		require.NoError(t, err)
		require.Equal(t, 1, count, "the legacy schedule added a run")
	}
}
