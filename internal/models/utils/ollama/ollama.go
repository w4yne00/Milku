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
	"slices"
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
		Transport: modelTransport{base: &http.Transport{
			DialContext:         (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
			TLSHandshakeTimeout: 10 * time.Second,
			IdleConnTimeout:     90 * time.Second,
			MaxIdleConns:        10,
		}},
	}
	client := api.NewClient(parsedURL, ollamaHTTPClient)

	service := &OllamaService{
		client:  client,
		baseURL: baseURL,
	}

	return service, nil
}

type modelTransport struct {
	base http.RoundTripper
}

func (t modelTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if utils.IsWeKnoraCloudAddress(req.URL.Host) {
		return nil, fmt.Errorf("Set OLLAMA_BASE_URL to the authorized Ollama service")
	}
	if err := utils.CheckSSRFWhitelistOnly(req.URL.Hostname()); err != nil {
		return nil, err
	}
	return t.base.RoundTrip(req)
}

// BaseURL is the configured address used for inference and connection checks.
func (s *OllamaService) BaseURL() string { return s.baseURL }

// StartService checks whether the configured service can be reached.
func (s *OllamaService) StartService(ctx context.Context) error {
	if err := s.client.Heartbeat(ctx); err != nil {
		return fmt.Errorf("cannot reach Ollama. Check OLLAMA_BASE_URL and the service: %w", err)
	}
	return nil
}

func (s *OllamaService) installedModels(ctx context.Context) ([]api.ListModelResponse, error) {
	if err := s.StartService(ctx); err != nil {
		return nil, err
	}
	list, err := s.client.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get model list: %w", err)
	}
	return slices.DeleteFunc(list.Models, func(model api.ListModelResponse) bool {
		return model.RemoteModel != "" || model.RemoteHost != ""
	}), nil
}

// IsModelAvailable checks for a locally installed model.
func (s *OllamaService) IsModelAvailable(ctx context.Context, modelName string) (bool, error) {
	models, err := s.installedModels(ctx)
	if err != nil {
		return false, err
	}

	// If no version is specified for the model, add ":latest" by default
	checkModelName := modelName
	if strings.LastIndex(modelName, ":") <= strings.LastIndex(modelName, "/") {
		checkModelName = modelName + ":latest"
	}
	// Check if model is in the list
	for _, model := range models {
		if model.Name == checkModelName {
			return true, nil
		}
	}

	return false, nil
}

// EnsureModelAvailable checks for a model already installed on the service.
func (s *OllamaService) EnsureModelAvailable(ctx context.Context, modelName string) error {
	if s == nil {
		return fmt.Errorf("Configure OLLAMA_BASE_URL to use an installed Ollama model")
	}
	available, err := s.IsModelAvailable(ctx, modelName)
	if err != nil {
		return err
	}
	if !available {
		return fmt.Errorf("Ollama model %q is missing. Select an installed model or install it on the configured Ollama service", modelName)
	}
	return nil
}

type checkedRegistration struct {
	service *OllamaService
	model   string
}

// WithCheckedRegistration records an installation check for this batch of writes.
func (s *OllamaService) WithCheckedRegistration(ctx context.Context, model string) (context.Context, error) {
	if err := s.EnsureModelAvailable(ctx, model); err != nil {
		return ctx, err
	}
	return context.WithValue(ctx, checkedRegistration{s, model}, struct{}{}), nil
}

// CheckRegistration uses a completed batch preflight when one is available.
func (s *OllamaService) CheckRegistration(ctx context.Context, model string) error {
	if ctx.Value(checkedRegistration{s, model}) != nil {
		return nil
	}
	return s.EnsureModelAvailable(ctx, model)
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
	installed, err := s.installedModels(ctx)
	if err != nil {
		return nil, err
	}
	modelNames := make([]string, 0, len(installed))
	for _, model := range installed {
		modelNames = append(modelNames, model.Name)
	}
	return modelNames, nil
}

// ListModelsDetailed lists all available models with detailed information
func (s *OllamaService) ListModelsDetailed(ctx context.Context) ([]OllamaModelInfo, error) {
	installed, err := s.installedModels(ctx)
	if err != nil {
		return nil, err
	}
	models := make([]OllamaModelInfo, 0, len(installed))
	for _, model := range installed {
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
