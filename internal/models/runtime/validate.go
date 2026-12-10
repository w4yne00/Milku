package runtime

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/providers"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/utils"
)

var errModelServiceAddressRequired = errors.New("Configure the model service address in model settings")

// ValidateServiceProvider rejects the retired provider and its service address.
func ValidateServiceProvider(provider, address string) error {
	if strings.EqualFold(strings.TrimSpace(provider), providers.WeKnoraCloudID) ||
		utils.IsWeKnoraCloudAddress(address) {
		return fmt.Errorf("Configure an authorized model service in model settings")
	}
	return nil
}

// ValidateModelServiceAddress checks that a model can use its configured service.
func ValidateModelServiceAddress(model *types.Model) error {
	provider := model.Parameters.Provider
	baseURL := model.Parameters.BaseURL
	if model.UsesOllama() || !strings.EqualFold(strings.TrimSpace(string(model.Source)), string(types.ModelSourceRemote)) {
		return ValidateServiceProvider(provider, baseURL)
	}
	vendor := Default().selectProvider(provider, baseURL)
	address := modelServiceAddress(baseURL, model.Type, vendor)
	if err := ValidateServiceProvider(provider, address); err != nil {
		return err
	}
	if address == "" {
		return errModelServiceAddressRequired
	}
	return nil
}

func modelServiceAddress(baseURL string, modelType types.ModelType, vendor *Provider) string {
	address := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if address != "" || vendor == nil {
		return address
	}
	return strings.TrimRight(strings.TrimSpace(vendor.GetDefaultURL(modelType)), "/")
}

// ValidateRow checks that a stored model row resolves against the catalog.
//
// Model editors call it before saving protocol and capability overrides.
//
// Every model type is checked: all of them are built from runtime.Resolve,
// so a row that does not resolve cannot be used and should fail the save
// rather than the first call.
func ValidateRow(modelName string, modelType types.ModelType, params *types.ModelParameters) error {
	if params == nil || !resolvesThroughCatalog(modelType) {
		return nil
	}
	if params.Spec != nil {
		for level := range params.Spec.ThinkingLevels {
			if _, ok := api.ParseReasoningEffort(level); !ok || level == "" {
				return fmt.Errorf("spec.thinking_levels: unknown level %q", level)
			}
		}
	}
	if _, err := Resolve(Ref{
		Provider:  params.Provider,
		Model:     modelName,
		BaseURL:   params.BaseURL,
		ModelType: modelType,
		Extra:     params.ExtraConfig,
		Override:  params.Spec,
	}); err != nil {
		return fmt.Errorf("model parameters: %w", err)
	}
	return nil
}

func resolvesThroughCatalog(modelType types.ModelType) bool {
	switch modelType {
	case types.ModelTypeKnowledgeQA, types.ModelTypeVLLM, types.ModelTypeEmbedding, types.ModelTypeRerank,
		types.ModelTypeASR:
		return true
	}
	return false
}
