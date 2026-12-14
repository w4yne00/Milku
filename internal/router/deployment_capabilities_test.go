package router

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/handler/session"
	"github.com/Tencent/WeKnora/internal/mcpserver"
	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/gin-gonic/gin"
)

func TestDeploymentDoesNotExposePublicSearch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("LOCAL_STORAGE_BASE_DIR", t.TempDir())
	params := RouterParams{
		Config:                      &config.Config{},
		SystemHandler:               &handler.SystemHandler{},
		MCPServer:                   &mcpserver.Server{},
		MCPEndpointService:          &stubMCPEndpointServiceForRoutes{},
		WebSearchHandler:            &handler.WebSearchHandler{},
		WebSearchProviderHandler:    &handler.WebSearchProviderHandler{},
		WebSearchCredentialsHandler: &handler.WebSearchProviderCredentialsHandler{},
	}
	for _, route := range NewRouter(params).Routes() {
		if strings.HasPrefix(route.Path, "/api/v1/web-search") {
			t.Errorf("public search route registered: %s %s", route.Method, route.Path)
		}
	}
	if deploymentCapabilitiesFromRouter(params).Capabilities["settings.websearch"].Supported {
		t.Error("the deployment advertises public search")
	}
}

func TestDeploymentRetiresScheduledAgentRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("LOCAL_STORAGE_BASE_DIR", t.TempDir())
	engine := NewRouter(RouterParams{
		Config:              &config.Config{},
		SystemHandler:       &handler.SystemHandler{},
		NotificationHandler: &handler.NotificationHandler{},
		SessionHandler:      &session.Handler{},
		MCPServiceHandler:   &handler.MCPServiceHandler{},
		DataSourceHandler:   &handler.DataSourceHandler{},
	})
	active := make(map[string]bool)
	for _, route := range engine.Routes() {
		if strings.HasPrefix(route.Path, "/api/v1/automations") || strings.HasPrefix(route.Path, "/api/v1/automation-runs") {
			t.Errorf("scheduled Agent route is registered: %s %s", route.Method, route.Path)
		}
		active[route.Method+" "+route.Path] = true
	}
	for _, route := range []string{
		"GET /api/v1/notifications",
		"POST /api/v1/agent/prompts/:prompt_id",
		"POST /api/v1/agent-chat/:session_id",
		"PATCH /api/v1/datasource/:id/sync-settings",
	} {
		if !active[route] {
			t.Errorf("expected route %s to remain registered", route)
		}
	}
}

func allDeploymentFeaturesAvailable() handler.DeploymentFeatureAvailability {
	return handler.DeploymentFeatureAvailability{
		Organizations: true,
		Agents:        true,
		IM:            true,
		Embed:         true,
		API:           true,
		MCP:           true,
		WebSearch:     true,
		VectorStore:   true,
		Storage:       true,
		Sandbox:       true,
	}
}

func TestBuildDeploymentCapabilitiesHidesOrganizationsInLite(t *testing.T) {
	result := handler.BuildDeploymentCapabilities("lite", allDeploymentFeaturesAvailable())

	organization := result.Capabilities["organizations"]
	if organization.Supported {
		t.Fatal("organizations should be unsupported in lite edition")
	}
	if organization.Reason != "not_supported_in_lite" {
		t.Fatalf("organization reason = %q, want not_supported_in_lite", organization.Reason)
	}
	if !result.Capabilities["agents"].Supported {
		t.Fatal("agents should remain supported in lite edition")
	}
}

func TestBuildDeploymentCapabilitiesHidesDockerUnlessOptedIn(t *testing.T) {
	result := handler.BuildDeploymentCapabilities("standard", allDeploymentFeaturesAvailable())
	docker := result.Capabilities["settings.sandbox.docker"]
	if docker.Supported {
		t.Fatal("docker sandbox must stay disabled until the deployment opts in")
	}
	if docker.Reason != "docker_backend_disabled" {
		t.Fatalf("docker reason = %q, want docker_backend_disabled", docker.Reason)
	}

	available := allDeploymentFeaturesAvailable()
	available.SandboxDocker = true
	enabled := handler.BuildDeploymentCapabilities("standard", available)
	if !enabled.Capabilities["settings.sandbox.docker"].Supported {
		t.Fatal("SandboxDocker true must expose the docker backend")
	}
}

func TestBuildDeploymentCapabilitiesReflectsMissingRoutes(t *testing.T) {
	available := allDeploymentFeaturesAvailable()
	available.Embed = false
	available.MCP = false

	result := handler.BuildDeploymentCapabilities("standard", available)

	for _, key := range []string{"integrations.embed", "settings.mcp"} {
		capability := result.Capabilities[key]
		if capability.Supported {
			t.Fatalf("%s should be unsupported", key)
		}
		if capability.Reason != "route_not_registered" {
			t.Fatalf("%s reason = %q, want route_not_registered", key, capability.Reason)
		}
	}
	if !result.Capabilities["settings.storage"].Supported {
		t.Fatal("an available route should remain supported")
	}
}

func TestDeploymentCapabilitiesExposeHostWhenManagerPresent(t *testing.T) {
	params := RouterParams{SandboxConfigHandler: &handler.SandboxConfigHandler{}}
	hostOff := deploymentCapabilitiesFromRouter(params).Capabilities["settings.sandbox.host"]
	if hostOff.Supported {
		t.Fatal("host capability must stay off when no host manager is provided")
	}

	params.HostSandbox = service.HostSandboxManager{Manager: stubHostCapabilityManager{}}
	hostOn := deploymentCapabilitiesFromRouter(params).Capabilities["settings.sandbox.host"]
	if !hostOn.Supported {
		t.Fatal("host capability must be on when the host manager is non-nil")
	}
}

type stubHostCapabilityManager struct{}

func (stubHostCapabilityManager) Execute(context.Context, *sandbox.ExecuteConfig) (*sandbox.ExecuteResult, error) {
	return nil, nil
}
func (stubHostCapabilityManager) Cleanup(context.Context) error { return nil }
func (stubHostCapabilityManager) GetSandbox() sandbox.Sandbox   { return nil }
func (stubHostCapabilityManager) GetType() sandbox.SandboxType  { return sandbox.SandboxTypeHost }

func TestGetDeploymentCapabilitiesHandlerReturnsSnapshot(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	want := handler.BuildDeploymentCapabilities("standard", allDeploymentFeaturesAvailable())
	systemHandler := &handler.SystemHandler{}
	systemHandler.BindDeploymentCapabilities(want)
	engine.GET("/capabilities", systemHandler.GetDeploymentCapabilities)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/capabilities", nil)
	engine.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	var body struct {
		Code int                                `json:"code"`
		Data handler.DeploymentCapabilitiesData `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Code != 0 || body.Data.Edition != "standard" {
		t.Fatalf("response = %#v", body)
	}
	if !body.Data.Capabilities["integrations.embed"].Supported {
		t.Fatal("embed capability should be returned")
	}
}
