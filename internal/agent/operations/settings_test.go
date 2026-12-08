package operations

import (
	"encoding/json"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPublicSearchProviderOperationsAreUnavailable(t *testing.T) {
	for _, name := range []string{"list", "get", "list_types", "test", "update", "delete"} {
		_, ok := Builtin().Get("web_search_provider." + name)
		assert.False(t, ok, name)
	}
	assert.Empty(t, Builtin().Find("", "web_search_provider"))
}

func TestSyncSettingsCatalogPreservesExplicitValuesAndLimitsSelection(t *testing.T) {
	op, ok := Builtin().Get("data_source.update_sync")
	require.True(t, ok)
	assert.Equal(t, types.TenantRoleAdmin, op.Role)
	assert.Equal(t, RiskWrite, op.Risk)
	call, err := op.Build(
		map[string]json.RawMessage{
			"data_source_id": raw("ds1"),
			"sync_schedule":  raw(""),
			"sync_deletions": raw(false),
			"resource_ids":   raw([]string{"a"}),
		},
	)
	require.NoError(t, err)
	assert.Equal(t, "/api/v1/datasource/ds1/sync-settings", call.URI())
	assert.JSONEq(t, `{"sync_schedule":"","sync_deletions":false,"resource_ids":["a"]}`, string(call.Body))
	for _, params := range []map[string]json.RawMessage{
		{
			"sync_mode": raw(
				"bad",
			),
		}, {
			"conflict_strategy": raw(
				"bad",
			),
		}, {
			"resource_ids": raw(
				make(
					[]string,
					51,
				),
			),
		}, {
			"credentials": raw(
				"secret",
			),
		}, {
			"status": raw(
				"active",
			),
		},
	} {
		params["data_source_id"] = raw("ds1")
		_, err = op.Build(params)
		require.Error(t, err)
	}
	get, _ := Builtin().Get("data_source.get")
	assert.JSONEq(t, `{"data":{"resource_ids":["a","b"]}}`, projectJSON(t, get, `{
  "config": {
    "resource_ids": [
      "a",
      "b"
    ],
    "credentials": {
      "token": "secret"
    },
    "settings": {
      "key": "secret"
    }
  }
}`))
	resources, _ := Builtin().Get("data_source.list_resources")
	call, err = resources.Build(map[string]json.RawMessage{"data_source_id": raw("ds1"), "parent_id": raw("folder")})
	require.NoError(t, err)
	assert.Equal(t, "/api/v1/datasource/ds1/resources?parent_id=folder", call.URI())
	out := projectJSON(t, resources, `[
  {
    "external_id": "a",
    "name": "Docs",
    "has_children": true,
    "url": "secret",
    "metadata": {
      "token": "secret"
    }
  }
]`)
	assert.Contains(t, out, `"external_id":"a"`)
	assert.NotContains(t, out, "secret")
}

func TestAgentUpdateCannotConfigurePublicSearch(t *testing.T) {
	op, ok := Builtin().Get("agent.update")
	require.True(t, ok)
	for name, value := range map[string]json.RawMessage{
		"web_search_provider_id": raw("saved-provider"),
		"web_search_enabled":     raw(true),
	} {
		_, err := op.Build(map[string]json.RawMessage{"agent_id": raw("a"), name: value})
		require.Error(t, err, name)
	}
}
