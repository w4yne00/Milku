package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/im"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newIMChannelTestRouter(t *testing.T) (*gorm.DB, *im.Service, *gin.Engine) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "channels.sqlite")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.Exec(`CREATE TABLE im_channels (
		id TEXT PRIMARY KEY, tenant_id INTEGER, agent_id TEXT, platform TEXT,
		name TEXT, enabled INTEGER, mode TEXT, output_mode TEXT, locale TEXT,
		knowledge_base_id TEXT, bot_identity TEXT, session_mode TEXT, credentials TEXT,
		created_at DATETIME, updated_at DATETIME, deleted_at DATETIME
	)`).Error)
	svc := im.NewService(db, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	t.Cleanup(svc.Stop)
	router := gin.New()
	handler := NewIMHandler(svc)
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), types.TenantIDContextKey, uint64(1)))
		c.Next()
	})
	router.GET("/agents/:id/im-channels", handler.ListIMChannels)
	router.GET("/im-channels", handler.ListAllIMChannels)
	router.PUT("/im-channels/:id", handler.UpdateIMChannel)
	return db, svc, router
}

func requestIMChannel(t *testing.T, router *gin.Engine, method, path, body string, status int) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)
	require.Equal(t, status, recorder.Code, recorder.Body.String())
	return recorder
}

func TestUpdateIMChannelRepairsEndpointWithoutReplacingCredentials(t *testing.T) {
	db, svc, router := newIMChannelTestRouter(t)
	require.NoError(t, db.Exec(`INSERT INTO im_channels (
		id, tenant_id, agent_id, platform, name, enabled, mode, output_mode, session_mode, credentials, updated_at
	) VALUES (?, 1, 'agent-1', 'feishu', 'On-call', 0, 'webhook', 'stream', 'user', ?, CURRENT_TIMESTAMP)`,
		"channel-1", `{"app_id":"app-test","app_secret":"test-secret","verification_token":"test-token"}`).Error)

	requestIMChannel(t, router, http.MethodPut, "/im-channels/channel-1",
		`{"enabled":true,"credential_updates":{"api_base_url":"https://im.example.test"}}`, http.StatusOK)
	saved, err := svc.GetChannelByIDAndTenant("channel-1", 1)
	require.NoError(t, err)
	require.True(t, saved.Enabled)
	require.JSONEq(t, `{"app_id":"app-test","app_secret":"test-secret","verification_token":"test-token","api_base_url":"https://im.example.test"}`,
		string(saved.Credentials))
}

func TestIMChannelListsKeepDisabledChannelVisibleDuringEndpointRepair(t *testing.T) {
	db, _, router := newIMChannelTestRouter(t)
	require.NoError(t, db.Exec(`CREATE TABLE custom_agents (id TEXT, tenant_id INTEGER, name TEXT, deleted_at DATETIME)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO custom_agents (id, tenant_id, name) VALUES ('agent-1', 1, 'Operations')`).Error)
	require.NoError(t, db.Exec(`INSERT INTO im_channels (
		id, tenant_id, agent_id, platform, name, enabled, mode, output_mode, session_mode, credentials, updated_at
	) VALUES
		('internal', 1, 'agent-1', 'feishu', 'Internal', 1, 'webhook', 'stream', 'user', ?, CURRENT_TIMESTAMP),
		('hosted', 1, 'agent-1', 'feishu', 'Hosted', 0, 'webhook', 'stream', 'user', ?, CURRENT_TIMESTAMP),
		('removed', 1, 'agent-1', 'slack', 'Removed', 0, 'webhook', 'stream', 'user', '{}', CURRENT_TIMESTAMP)`,
		`{"app_id":"internal-test","app_secret":"test-secret","api_base_url":"https://im.example.test"}`,
		`{"app_id":"hosted-test","api_base_url":"https://open.feishu.cn"}`).Error)

	requestIMChannel(t, router, http.MethodPut, "/im-channels/internal",
		`{"enabled":false,"credentials":{"app_id":"internal-test","app_secret":"test-secret"}}`, http.StatusOK)
	for _, route := range []string{"/agents/agent-1/im-channels", "/im-channels"} {
		t.Run(route, func(t *testing.T) {
			response := requestIMChannel(t, router, http.MethodGet, route, "", http.StatusOK)
			var body struct {
				Data []struct {
					ID      string `json:"id"`
					Enabled bool   `json:"enabled"`
				} `json:"data"`
			}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
			require.Len(t, body.Data, 1)
			require.Equal(t, "internal", body.Data[0].ID)
			require.False(t, body.Data[0].Enabled)
			require.NotContains(t, response.Body.String(), "test-secret")
		})
	}
	requestIMChannel(t, router, http.MethodPut, "/im-channels/internal", `{"enabled":true}`, http.StatusBadRequest)
}
