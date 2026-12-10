// Package ollama manages calls to the Ollama service.
package ollama

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/ollama/ollama/api"
)

// OllamaService manages Ollama service
type OllamaService struct {
	client  *api.Client
	baseURL string
}

// GetOllamaService gets Ollama service instance (singleton pattern)
func GetOllamaService() (*OllamaService, error) {
	// Get Ollama base URL from environment variable, if not set use provided baseURL or default value
	logger.GetLogger(context.Background()).Infof("Ollama base URL: %s", os.Getenv("OLLAMA_BASE_URL"))
	baseURL := "http://localhost:11434"
	envURL := os.Getenv("OLLAMA_BASE_URL")
	if envURL != "" {
		baseURL = envURL
	}

	// Create URL object
	parsedURL, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid Ollama service URL: %w", err)
	}

	// Dedicated HTTP client for Ollama instead of http.DefaultClient.
	// - Dial timeout prevents hanging when Ollama process is down or port unreachable
	// - No overall Timeout so long-running streaming calls are controlled by context cancellation
	ollamaHTTPClient := &http.Client{
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				host, _, err := net.SplitHostPort(address)
				if err != nil {
					return nil, err
				}
				if err := utils.CheckDialWhitelistOnly(host); err != nil {
					return nil, err
				}
				return (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, network, address)
			},
			TLSHandshakeTimeout: 10 * time.Second,
			IdleConnTimeout:     90 * time.Second,
			MaxIdleConns:        10,
		},
	}
	client := api.NewClient(parsedURL, ollamaHTTPClient)

	service := &OllamaService{
		client:  client,
		baseURL: baseURL,
	}

	return service, nil
}

// BaseURL is the configured address used for inference and connection checks.
func (s *OllamaService) BaseURL() string { return s.baseURL }

// StartService checks whether the configured service can be reached.
func (s *OllamaService) StartService(ctx context.Context) error {
	if utils.IsWeKnoraCloudAddress(s.baseURL) {
		return fmt.Errorf("Set OLLAMA_BASE_URL to the authorized Ollama service")
	}
	if err := s.client.Heartbeat(ctx); err != nil {
		return fmt.Errorf("cannot reach Ollama. Check OLLAMA_BASE_URL and the service: %w", err)
	}
	return nil
}

// IsModelAvailable checks if a model is available
func (s *OllamaService) IsModelAvailable(ctx context.Context, modelName string) (bool, error) {
	if err := s.StartService(ctx); err != nil {
		return false, err
	}

	// Get model list
	listResp, err := s.client.List(ctx)
	if err != nil {
		return false, fmt.Errorf("failed to get model list: %w", err)
	}

	// If no version is specified for the model, add ":latest" by default
	checkModelName := modelName
	if strings.LastIndex(modelName, ":") <= strings.LastIndex(modelName, "/") {
		checkModelName = modelName + ":latest"
	}
	// Check if model is in the list
	for _, model := range listResp.Models {
		if model.Name == checkModelName && model.RemoteModel == "" && model.RemoteHost == "" {
			return true, nil
		}
	}

	return false, nil
}

// EnsureModelAvailable checks for a model already installed on the service.
func (s *OllamaService) EnsureModelAvailable(ctx context.Context, modelName string) error {
	available, err := s.IsModelAvailable(ctx, modelName)
	if err != nil {
		return err
	}
	if !available {
		return fmt.Errorf("Ollama model %q is missing. Select an installed model or install it on the configured Ollama service", modelName)
	}
	return nil
}

// GetVersion gets Ollama version
func (s *OllamaService) GetVersion(ctx context.Context) (string, error) {
	version, err := s.client.Version(ctx)
	if err != nil {
		return "", fmt.Errorf("failed to get Ollama version: %w", err)
	}
	return version, nil
}

// GetModelInfo gets model information
func (s *OllamaService) GetModelInfo(ctx context.Context, modelName string) (*api.ShowResponse, error) {
	req := &api.ShowRequest{
		Name: modelName,
	}

	resp, err := s.client.Show(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("failed to get model information: %w", err)
	}

	return resp, nil
}

// OllamaModelInfo represents detailed information about an Ollama model
type OllamaModelInfo struct {
	Name       string    `json:"name"`
	Size       int64     `json:"size"`
	Digest     string    `json:"digest"`
	ModifiedAt time.Time `json:"modified_at"`
}

// ListModels lists all available models with basic info (names only)
func (s *OllamaService) ListModels(ctx context.Context) ([]string, error) {
	listResp, err := s.client.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get model list: %w", err)
	}

	modelNames := make([]string, 0, len(listResp.Models))
	for _, model := range listResp.Models {
		if model.RemoteModel == "" && model.RemoteHost == "" {
			modelNames = append(modelNames, model.Name)
		}
	}

	return modelNames, nil
}

// ListModelsDetailed lists all available models with detailed information
func (s *OllamaService) ListModelsDetailed(ctx context.Context) ([]OllamaModelInfo, error) {
	if err := s.StartService(ctx); err != nil {
		return nil, err
	}
	listResp, err := s.client.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get model list: %w", err)
	}
	models := make([]OllamaModelInfo, 0, len(listResp.Models))
	for _, model := range listResp.Models {
		if model.RemoteModel != "" || model.RemoteHost != "" {
			continue
		}
		models = append(models, OllamaModelInfo{
			Name:       model.Name,
			Size:       model.Size,
			Digest:     model.Digest,
			ModifiedAt: model.ModifiedAt,
		})
	}

	return models, nil
}

// DeleteModel deletes a model
func (s *OllamaService) DeleteModel(ctx context.Context, modelName string) error {
	req := &api.DeleteRequest{
		Name: modelName,
	}

	err := s.client.Delete(ctx, req)
	if err != nil {
		return fmt.Errorf("failed to delete model: %w", err)
	}

	return nil
}

// IsValidModelName checks if model name is valid
func IsValidModelName(name string) bool {
	// Simple check for model name format
	return name != "" && !strings.Contains(name, " ")
}

// Chat uses Ollama chat
func (s *OllamaService) Chat(ctx context.Context, req *api.ChatRequest, fn api.ChatResponseFunc) error {
	if err := s.EnsureModelAvailable(ctx, req.Model); err != nil {
		return err
	}

	// The SDK accepts EOF even if no completion arrived, for both streaming
	// and non-streaming requests. Do not let callers accept a partial answer
	// or tool round as a successful response.
	completed := false
	err := s.client.Chat(ctx, req, func(resp api.ChatResponse) error {
		completed = completed || resp.Done
		return fn(resp)
	})
	if err != nil {
		return err
	}
	if !completed {
		if err := ctx.Err(); err != nil {
			return err
		}
		return fmt.Errorf("ollama chat ended before done: %w", io.ErrUnexpectedEOF)
	}
	return nil
}

// Embeddings gets text embedding vectors
func (s *OllamaService) Embeddings(ctx context.Context, req *api.EmbedRequest) (*api.EmbedResponse, error) {
	if err := s.EnsureModelAvailable(ctx, req.Model); err != nil {
		return nil, err
	}
	// Use official client Embed method
	return s.client.Embed(ctx, req)
}

// Generate generates text (used for Rerank)
func (s *OllamaService) Generate(ctx context.Context, req *api.GenerateRequest, fn api.GenerateResponseFunc) error {
	if err := s.EnsureModelAvailable(ctx, req.Model); err != nil {
		return err
	}

	// Use official client Generate method
	return s.client.Generate(ctx, req, fn)
}
