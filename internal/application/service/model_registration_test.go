package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestCreateRemoteModelRequiresServiceAddress(t *testing.T) {
	for _, source := range []types.ModelSource{types.ModelSourceRemote, "REMOTE"} {
		t.Run(string(source), func(t *testing.T) {
			repo := &stubCopyModelRepo{}
			models := NewModelService(repo, nil, nil, nil, nil, nil)
			err := models.CreateModel(t.Context(), &types.Model{
				Name:       "office-chat",
				Type:       types.ModelTypeKnowledgeQA,
				Source:     source,
				Parameters: types.ModelParameters{Provider: "openai"},
			})
			require.ErrorContains(t, err, "Configure the model service address")
			require.Nil(t, repo.created)
		})
	}
}

func TestCreateOllamaVisionModelChecksInstallation(t *testing.T) {
	repo := &stubCopyModelRepo{}
	models := NewModelService(repo, nil, nil, nil, nil, nil)
	err := models.CreateModel(t.Context(), &types.Model{
		Name:       "office-vision",
		Type:       types.ModelTypeVLLM,
		Source:     types.ModelSourceRemote,
		Parameters: types.ModelParameters{InterfaceType: "ollama"},
	})
	require.ErrorContains(t, err, "Configure OLLAMA_BASE_URL")
	require.Nil(t, repo.created)
}

func TestUpdateRemoteModelToOllamaChecksInstallation(t *testing.T) {
	remote := &types.Model{
		ID:         "office",
		TenantID:   7,
		Name:       "office-chat",
		Type:       types.ModelTypeKnowledgeQA,
		Source:     types.ModelSourceRemote,
		Status:     types.ModelStatusActive,
		Parameters: types.ModelParameters{BaseURL: "http://models.internal:8000/v1"},
	}
	repo := &stubCopyModelRepo{source: remote}
	models := NewModelService(repo, nil, nil, nil, nil, nil)
	ctx := context.WithValue(t.Context(), types.TenantIDContextKey, uint64(7))
	local := *remote
	local.Source = types.ModelSourceLocal

	err := models.UpdateModel(ctx, &local)
	require.ErrorContains(t, err, "Configure OLLAMA_BASE_URL")
	require.Zero(t, repo.updates)
}

func TestListModelsOmitsRetiredCloudRows(t *testing.T) {
	repo := &stubCopyModelRepo{listed: []*types.Model{
		{ID: "legacy", Parameters: types.ModelParameters{Provider: "weknoracloud"}},
		{ID: "legacy-address", Parameters: types.ModelParameters{BaseURL: "https://weknora.weixin.qq.com"}},
		{ID: "office-chat", Parameters: types.ModelParameters{BaseURL: "http://models.internal:8000/v1"}},
	}}
	models := NewModelService(repo, nil, nil, nil, nil, nil)
	ctx := context.WithValue(t.Context(), types.TenantIDContextKey, uint64(7))
	available, err := models.ListModels(ctx)
	require.NoError(t, err)
	require.Len(t, available, 1)
	require.Equal(t, "office-chat", available[0].ID)
}
