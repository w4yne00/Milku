package runtime_test

import (
	"strings"
	"testing"

	modelruntime "github.com/Tencent/WeKnora/internal/models/runtime"
	"github.com/Tencent/WeKnora/internal/types"
)

func TestModelConnectionRequiresAConfiguredAddress(t *testing.T) {
	rt := modelruntime.New()
	ref := modelruntime.Ref{Provider: "openai", Model: "office-chat", ModelType: types.ModelTypeKnowledgeQA}
	resolved, err := rt.Resolve(ref)
	if err != nil {
		t.Fatal(err)
	}
	if ep, err := resolved.Endpoint(ref.ModelType, modelruntime.Connection{}); err == nil ||
		!strings.Contains(err.Error(), "Configure the model service address") {
		t.Fatalf("endpoint = %q, error = %v, want an actionable configuration error", ep.BaseURL, err)
	}

	ref.BaseURL = "http://models.internal:8000/v1"
	resolved, err = rt.Resolve(ref)
	if err != nil {
		t.Fatal(err)
	}
	ep, err := resolved.Endpoint(ref.ModelType, modelruntime.Connection{})
	if err != nil || ep.Resolve("/chat/completions") != "http://models.internal:8000/v1/chat/completions" {
		t.Fatalf("endpoint = %q, error = %v, want the configured model service", ep.Resolve("/chat/completions"), err)
	}
}

func TestWeKnoraCloudIsUnavailableForStoredModels(t *testing.T) {
	rt := modelruntime.New()
	if _, ok := rt.Get("weknoracloud"); ok {
		t.Error("WeKnora Cloud is still in the model provider catalog")
	}
	for _, ref := range []modelruntime.Ref{
		{Provider: "weknoracloud", Model: "old-chat"},
		{Provider: "generic", Model: "old-embedding", BaseURL: "https://WEKNORA.WEIXIN.QQ.COM.:443/api/v1", ModelType: types.ModelTypeEmbedding},
	} {
		if _, err := rt.Resolve(ref); err == nil || !strings.Contains(err.Error(), "Configure an authorized model service") {
			t.Errorf("Resolve(%+v) = %v, want instructions to choose a model service", ref, err)
		}
	}
}
