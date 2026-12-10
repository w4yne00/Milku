package ollama

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Tencent/WeKnora/internal/utils"

	"github.com/ollama/ollama/api"
)

func TestEnsureModelAvailableDoesNotPullMissingModel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.WriteHeader(http.StatusOK)
		case "/api/tags":
			_, _ = fmt.Fprint(w, `{"models":[]}`)
		default:
			t.Errorf("unexpected Ollama request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	t.Setenv("OLLAMA_BASE_URL", server.URL)
	service, err := GetOllamaService()
	if err != nil {
		t.Fatal(err)
	}
	if err := service.EnsureModelAvailable(t.Context(), "office-chat"); err == nil ||
		!strings.Contains(err.Error(), "install it on the configured Ollama service") {
		t.Fatalf("EnsureModelAvailable error = %v, want instructions for a missing model", err)
	}
}

func TestOllamaRechecksTheWhitelistOnAnExistingConnection(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)
	t.Setenv("OLLAMA_BASE_URL", server.URL)
	t.Setenv("SSRF_DNS_WHITELIST_ONLY", "true")
	t.Setenv("SSRF_WHITELIST", "127.0.0.1")
	t.Setenv("SSRF_WHITELIST_EXTRA", "")
	utils.ResetSSRFWhitelistForTest()
	t.Cleanup(utils.ResetSSRFWhitelistForTest)

	service, err := GetOllamaService()
	if err != nil {
		t.Fatal(err)
	}
	if err := service.StartService(t.Context()); err != nil {
		t.Fatal(err)
	}
	utils.SetSSRFWhitelistFromRaw("models.internal")
	if err := service.StartService(t.Context()); err == nil ||
		!strings.Contains(err.Error(), utils.ErrSSRFHostNotWhitelisted.Error()) {
		t.Fatalf("StartService error = %v, want an outbound whitelist error", err)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("service received %d requests, want only the initial authorized request", got)
	}
}

func TestRegistrationReusesTheCheckedModelInTheSameRequest(t *testing.T) {
	var listings atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.WriteHeader(http.StatusOK)
		case "/api/tags":
			listings.Add(1)
			_, _ = fmt.Fprint(w, `{"models":[{"name":"office:latest"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	t.Setenv("OLLAMA_BASE_URL", server.URL)
	service, err := GetOllamaService()
	if err != nil {
		t.Fatal(err)
	}
	checked, err := service.WithCheckedRegistration(t.Context(), "office")
	if err != nil {
		t.Fatal(err)
	}
	if err := service.CheckRegistration(checked, "office"); err != nil {
		t.Fatal(err)
	}
	if got := listings.Load(); got != 1 {
		t.Fatalf("installation checks = %d, want one preflight", got)
	}
	if err := service.CheckRegistration(checked, "other"); err == nil {
		t.Fatal("a different model reused the preflight")
	}
}

func TestConcurrentAvailabilityChecks(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.WriteHeader(http.StatusOK)
		case "/api/tags":
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{"models":[{"name":"example:latest"}]}`)
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	base, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	service := &OllamaService{client: api.NewClient(base, server.Client())}
	start := make(chan struct{})
	done := make(chan error, 8)
	for actor := 0; actor < 8; actor++ {
		go func(ensure bool) {
			<-start
			for range 20 {
				if ensure {
					if err := service.EnsureModelAvailable(t.Context(), "example"); err != nil {
						done <- err
						return
					}
				} else {
					available, err := service.IsModelAvailable(t.Context(), "example")
					if err != nil {
						done <- err
						return
					}
					if !available {
						done <- fmt.Errorf("installed model reported unavailable")
						return
					}
				}
			}
			done <- nil
		}(actor%2 == 0)
	}
	close(start)
	for range 8 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}
