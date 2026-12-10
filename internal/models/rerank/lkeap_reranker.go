package rerank

import (
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/api/tencentlkeap"
	modelruntime "github.com/Tencent/WeKnora/internal/models/runtime"
)

// Tencent action defaults retained for existing callers.
const (
	LKEAPDefaultRegion      = tencentlkeap.LKEAPDefaultRegion
	LKEAPDefaultRerankModel = tencentlkeap.LKEAPDefaultRerankModel
)

func newLKEAPClient(config *RerankerConfig, resolved *modelruntime.Resolved) (api.Reranker, error) {
	secret := strings.TrimSpace(config.AppSecret)
	if secret == "" {
		secret = config.ExtraConfig["secret_key"]
	}
	return tencentlkeap.New(
		tencentlkeap.Config{
			SecretID:  config.APIKey,
			SecretKey: secret,
			Region:    config.ExtraConfig["region"],
			Model:     resolved.RemoteModel,
			BaseURL:   resolved.BaseURL,
			Transport: newRerankHTTPClient(time.Duration(resolved.Rerank.RequestTimeout) * time.Second).Transport,
		},
	)
}
