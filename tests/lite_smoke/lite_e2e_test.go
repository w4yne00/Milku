package lite_smoke_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	embeddingDims         = 8
	smokeKnowledgePassage = "configures the zero-dependency Lite retrieval engine."
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// TestLiteEditionEndToEndSmoke boots a real compiled WeKnora-lite server
// subprocess (SQLite + sqlite-vec + FTS5 + local storage + in-memory stream
// manager, zero external services) and exercises the full user journey:
// health/system info -> register & login -> model creation -> KB creation ->
// Markdown upload & async indexing -> hybrid vector/FTS5 search -> streaming
// RAG chat over SSE -> persisted message history -> graceful SIGTERM shutdown.
func TestLiteEditionEndToEndSmoke(t *testing.T) {
	repoRoot := findRepoRoot(t)
	llmSrv := startLoopbackOpenAIServer(t)

	workDir := t.TempDir()
	require.NoError(t, os.Symlink(filepath.Join(repoRoot, "config"), filepath.Join(workDir, "config")))
	require.NoError(t, os.Symlink(filepath.Join(repoRoot, "migrations"), filepath.Join(workDir, "migrations")))

	binPath := filepath.Join(workDir, "WeKnora-lite")
	if runtime.GOOS == "windows" {
		binPath += ".exe"
	}
	ldflags := strings.Join([]string{
		"-X github.com/Tencent/WeKnora/internal/handler.Edition=lite",
		"-X google.golang.org/protobuf/reflect/protoregistry.conflictPolicy=warn",
	}, " ")
	buildCmd := exec.Command(
		"go", "build",
		"-tags", "sqlite_fts5",
		"-ldflags", ldflags,
		"-o", binPath,
		"./cmd/server",
	)
	buildCmd.Dir = repoRoot
	buildCmd.Env = append(os.Environ(),
		"CGO_ENABLED=1",
		"CGO_CFLAGS=-Wno-deprecated-declarations",
	)
	buildOut, err := buildCmd.CombinedOutput()
	require.NoErrorf(t, err, "build WeKnora-lite failed:\n%s", string(buildOut))

	port := allocateFreePort(t)
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port)

	dbPath := filepath.Join(workDir, "data", "weknora.db")
	serverEnv := append(os.Environ(),
		"ENV_FILE=",
		"REDIS_ADDR=",
		"NO_PROXY=127.0.0.1,localhost",
		"no_proxy=127.0.0.1,localhost",
		"GIN_MODE=debug",
		"LOG_LEVEL=info",
		"SERVER_HOST=127.0.0.1",
		"SERVER_PORT="+strconv.Itoa(port),
		"DB_DRIVER=sqlite",
		"DB_PATH="+dbPath,
		"RETRIEVE_DRIVER=sqlite",
		"STORAGE_TYPE=local",
		"DUCKDB_SKIP_EXTENSION_LOAD=1",
		"LOCAL_STORAGE_BASE_DIR="+filepath.Join(workDir, "data", "files"),
		"STREAM_MANAGER_TYPE=memory",
		"JWT_SECRET=lite-smoke-jwt-secret-at-least-32-bytes!!",
		"SYSTEM_AES_KEY=0123456789abcdef0123456789abcdef",
		"NEO4J_ENABLE=false",
		"WEKNORA_SANDBOX_MODE=disabled",
		"ENABLE_GRAPH_RAG=false",
		"DISABLE_REGISTRATION=false",
		"SSRF_WHITELIST=127.0.0.1,localhost",
		"SSRF_WHITELIST_EXTRA=",
		"SSRF_DNS_WHITELIST_ONLY=true",
		"DOCREADER_ADDR=https://weknora.weixin.qq.com/api/v1/doc/reader",
		"CONCURRENCY_POOL_SIZE=2",
	)
	client := &http.Client{
		Timeout:   30 * time.Second,
		Transport: &http.Transport{Proxy: nil},
	}
	stopLiteServer := startLiteServer(t, client, baseURL, binPath, workDir, serverEnv)

	// 1. Register + login user and verify Lite edition metadata.
	const (
		email    = "smoke@example.com"
		password = "SmokeTestPassword!2026"
	)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/auth/register", "", map[string]any{
		"username": "smoke-admin",
		"email":    email,
		"password": password,
	}, http.StatusCreated, nil)

	var loginResp struct {
		Success bool   `json:"success"`
		Token   string `json:"token"`
		User    *struct {
			ID string `json:"id"`
		} `json:"user"`
		ActiveTenant *struct {
			ID uint64 `json:"id"`
		} `json:"active_tenant"`
	}
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/auth/login", "", map[string]any{
		"email":    email,
		"password": password,
	}, http.StatusOK, &loginResp)
	require.True(t, loginResp.Success)
	require.NotEmpty(t, loginResp.Token)
	require.NotNil(t, loginResp.User)
	require.NotEmpty(t, loginResp.User.ID)
	require.NotNil(t, loginResp.ActiveTenant)
	require.NotZero(t, loginResp.ActiveTenant.ID)
	token := loginResp.Token

	t.Run("retired scheduled Agent routes", func(t *testing.T) {
		for _, route := range []struct{ method, path string }{
			{http.MethodGet, "/automations"},
			{http.MethodPost, "/automations"},
			{http.MethodPost, "/automations/legacy-task/resume"},
			{http.MethodPost, "/automations/legacy-task/run"},
		} {
			doJSON(t, client, route.method, baseURL+"/api/v1"+route.path, token, nil, http.StatusNotFound, nil)
		}
		doJSON(t, client, http.MethodGet, baseURL+"/api/v1/notifications", token, nil, http.StatusOK, nil)
		var archive struct{ Total int }
		doJSON(t, client, http.MethodGet, baseURL+"/api/v1/sessions?kind=automation", token, nil, http.StatusOK, &archive)
		require.Zero(t, archive.Total)
		doJSON(t, client, http.MethodPost, baseURL+"/api/v1/sessions", token,
			map[string]string{"kind": "automation", "title": "Retired task"}, http.StatusBadRequest, nil)
	})

	t.Run("offline integrations with an authenticated workspace owner", func(t *testing.T) {
		for _, path := range []string{"/web-search/providers", "/web-search-providers"} {
			doJSON(t, client, http.MethodGet, baseURL+"/api/v1"+path, token, nil, http.StatusNotFound, nil)
		}
		doJSON(t, client, http.MethodPost, baseURL+"/api/v1/wechat/qrcode", token, nil, http.StatusNotFound, nil)
		for _, method := range []string{http.MethodGet, http.MethodPut} {
			doJSON(t, client, method, baseURL+"/api/v1/tenants/kv/web-search-config", token, nil, http.StatusNotFound, nil)
		}
		doJSON(t, client, http.MethodPut, baseURL+"/api/v1/auth/me/preferences", token, map[string]any{
			"browser_search_instructions": "Use the saved public search service.",
		}, http.StatusNotFound, nil)

		var connectors []struct {
			Type string `json:"type"`
		}
		doJSON(t, client, http.MethodGet, baseURL+"/api/v1/datasource/types", token, nil, http.StatusOK, &connectors)
		var kinds []string
		for _, connector := range connectors {
			kinds = append(kinds, connector.Type)
		}
		require.Contains(t, kinds, "rss")
		require.NotContains(t, kinds, "notion")
		require.NotContains(t, kinds, "dingtalk")

		validateURL := baseURL + "/api/v1/datasource/validate-credentials"
		for _, input := range []map[string]any{
			{"type": "notion", "credentials": map[string]any{"api_key": "sample"}},
			{"type": "dingtalk", "credentials": map[string]any{"client_id": "sample"}},
			{"type": "feishu", "credentials": map[string]any{"app_id": "sample", "app_secret": "sample"}},
			{"type": "confluence", "credentials": map[string]any{"edition": "cloud", "base_url": "https://team.atlassian.net/wiki"}},
		} {
			doJSON(t, client, http.MethodPost, validateURL, token, input, http.StatusBadRequest, nil)
		}

		feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/rss+xml")
			_, _ = io.WriteString(w, `<rss version="2.0"><channel><title>Team updates</title><description>Sample feed</description><link>http://localhost/</link><item><title>Maintenance window</title><description>Friday at 17:00</description></item></channel></rss>`)
		}))
		t.Cleanup(feed.Close)
		var connection struct {
			Status string `json:"status"`
		}
		doJSON(t, client, http.MethodPost, validateURL, token, map[string]any{
			"type":        "rss",
			"credentials": map[string]any{"feed_urls": feed.URL},
		}, http.StatusOK, &connection)
		require.Equal(t, "connected", connection.Status)
	})

	var sysInfo struct {
		Success bool `json:"success"`
		Data    struct {
			Edition string `json:"edition"`
		} `json:"data"`
	}
	doJSON(t, client, http.MethodGet, baseURL+"/api/v1/system/info", token, nil, http.StatusOK, &sysInfo)
	require.Equal(t, "lite", sysInfo.Data.Edition)

	t.Run("retired model and parser services", func(t *testing.T) {
		for _, route := range []struct{ method, path string }{
			{http.MethodPost, "/weknoracloud/credentials"},
			{http.MethodGet, "/models/weknoracloud/status"},
			{http.MethodPost, "/initialization/ollama/models/download"},
		} {
			doJSON(t, client, route.method, baseURL+"/api/v1"+route.path, token, nil, http.StatusNotFound, nil)
		}
		var providers struct {
			Data []struct{ Value string }
		}
		doJSON(t, client, http.MethodGet, baseURL+"/api/v1/models/providers", token, nil, http.StatusOK, &providers)
		require.NotEmpty(t, providers.Data)
		for _, provider := range providers.Data {
			require.NotEqual(t, "weknoracloud", provider.Value)
		}

		var parsers struct {
			DocReaderAddr string `json:"docreader_addr"`
			Data          []struct{ Name string }
		}
		doJSON(t, client, http.MethodGet, baseURL+"/api/v1/system/parser-engines", token, nil, http.StatusOK, &parsers)
		require.Empty(t, parsers.DocReaderAddr)
		require.NotEmpty(t, parsers.Data)
		for _, parser := range parsers.Data {
			require.NotEqual(t, "weknoracloud", parser.Name)
		}

		doJSON(t, client, http.MethodPost, baseURL+"/api/v1/models", token, map[string]any{
			"name":       "missing-address",
			"type":       "KnowledgeQA",
			"source":     "remote",
			"parameters": map[string]any{"provider": "openai"},
		}, http.StatusBadRequest, nil)

		checkURL := baseURL + "/api/v1/initialization/remote/check"
		doJSON(t, client, http.MethodPost, checkURL, token, map[string]any{
			"provider": "openai", "modelName": "smoke-chat-v1",
		}, http.StatusBadRequest, nil)
		var check struct {
			Data struct {
				Available bool
				Message   string
			}
		}
		doJSON(t, client, http.MethodPost, checkURL, token, map[string]any{
			"provider":  "openai",
			"modelName": "smoke-chat-v1",
			"baseUrl":   fmt.Sprintf("http://127.0.0.1:%d/v1", allocateFreePort(t)),
			"apiKey":    "sk-smoke-local",
		}, http.StatusOK, &check)
		require.False(t, check.Data.Available)
		require.Contains(t, strings.ToLower(check.Data.Message), "connect")
	})

	// 2. Register loopback OpenAI-compatible Embedding and KnowledgeQA models.
	embedModelID := createModel(t, client, baseURL, token, map[string]any{
		"name":         "smoke-embed-v1",
		"display_name": "Smoke Embedding",
		"type":         "Embedding",
		"source":       "remote",
		"parameters": map[string]any{
			"provider":   "openai",
			"base_url":   llmSrv.URL + "/v1",
			"api_key":    "sk-smoke-local",
			"interfaces": []string{"embeddings"},
			"embedding_parameters": map[string]any{
				"dimension": embeddingDims,
			},
		},
	})

	chatModelID := createModel(t, client, baseURL, token, map[string]any{
		"name":         "smoke-chat-v1",
		"display_name": "Smoke Chat",
		"type":         "KnowledgeQA",
		"source":       "remote",
		"parameters": map[string]any{
			"provider":   "openai",
			"base_url":   llmSrv.URL + "/v1",
			"api_key":    "sk-smoke-local",
			"interfaces": []string{"chat"},
		},
	})

	// 3. Create Knowledge Base bound to both models.
	var kbResp struct {
		Success bool `json:"success"`
		Data    struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/knowledge-bases", token, map[string]any{
		"name":               "Lite Smoke KB",
		"description":        "End-to-end Lite smoke verification",
		"embedding_model_id": embedModelID,
		"summary_model_id":   chatModelID,
		"chunking_config": map[string]any{
			"chunk_size":    300,
			"chunk_overlap": 30,
			"separators":    []string{"\n\n", "\n"},
		},
	}, http.StatusCreated, &kbResp)
	kbID := kbResp.Data.ID
	require.NotEmpty(t, kbID)

	// 4. Upload a Markdown document containing both English & CJK tokens so
	// both sqlite-vec vector search and FTS5 bigram keyword search are exercised.
	docContent := strings.Join([]string{
		"# Aurora Borealis Deployment Guide",
		"",
		"Codename **Helios-7492** " + smokeKnowledgePassage,
		"离线单二进制架构内置 SQLite 向量检索与 FTS5 双字分词全文索引，无需外部容器依赖。",
	}, "\n")
	knowledgeID := uploadMarkdownDocument(t, client, baseURL, token, kbID, "helios-guide.md", docContent)
	waitKnowledgeIndexed(t, client, baseURL, token, knowledgeID, 45*time.Second)

	// 5. Verify hybrid search finds the indexed chunk for both English and CJK queries.
	rerankOff := false
	for _, query := range []string{"Helios-7492", "双字分词全文索引"} {
		var searchResp struct {
			Success bool `json:"success"`
			Data    []struct {
				ID      string `json:"id"`
				Content string `json:"content"`
			} `json:"data"`
		}
		doJSON(t, client, http.MethodPost, baseURL+"/api/v1/knowledge-search", token, map[string]any{
			"query":              query,
			"knowledge_base_ids": []string{kbID},
			"rerank":             map[string]any{"enabled": rerankOff},
		}, http.StatusOK, &searchResp)
		require.True(t, searchResp.Success, "search query=%q", query)
		require.NotEmpty(t, searchResp.Data, "expected indexed chunk for query=%q", query)
		require.Contains(t, searchResp.Data[0].Content, "Helios-7492")
	}

	// 6. Create conversation session and stream a full RAG answer via SSE.
	var sessResp struct {
		Success bool `json:"success"`
		Data    struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/sessions", token, map[string]any{
		"title": "Lite Smoke Session",
	}, http.StatusCreated, &sessResp)
	sessionID := sessResp.Data.ID
	require.NotEmpty(t, sessionID)

	answer := streamChat(t, client, baseURL+"/api/v1/knowledge-chat/"+sessionID, token, map[string]any{
		"query":              "What codename configures the Lite retrieval engine?",
		"knowledge_base_ids": []string{kbID},
		"summary_model_id":   chatModelID,
		"disable_title":      true,
		"web_search_enabled": true,
	})
	require.Contains(t, answer, "Helios-7492")

	t.Run("interactive agent uses the configured model", func(t *testing.T) {
		var agentResponse struct {
			Data struct{ ID string }
		}
		doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agents", token, map[string]any{
			"name": "Office notes",
			"config": map[string]any{
				"agent_mode":            "smart-reasoning",
				"agent_type":            "custom",
				"model_id":              chatModelID,
				"system_prompt":         "Summarize the user's office note in one sentence.",
				"kb_selection_mode":     "none",
				"mcp_selection_mode":    "none",
				"skills_selection_mode": "none",
			},
		}, http.StatusCreated, &agentResponse)
		require.NotEmpty(t, agentResponse.Data.ID)

		var agentSession struct {
			Data struct{ ID string }
		}
		doJSON(t, client, http.MethodPost, baseURL+"/api/v1/sessions", token, map[string]any{
			"title": "Office notes",
		}, http.StatusCreated, &agentSession)
		require.NotEmpty(t, agentSession.Data.ID)
		answer := streamChat(t, client, baseURL+"/api/v1/agent-chat/"+agentSession.Data.ID, token, map[string]any{
			"agent_id":      agentResponse.Data.ID,
			"agent_enabled": true,
			"disable_title": true,
			"query":         "Summarize this office note: the equipment inspection moved to Monday at 09:30.",
		})
		require.Contains(t, answer, "Inspection: Monday at 09:30.")
	})

	// 7. Verify assistant reply was persisted to SQLite message history.
	var msgResp struct {
		Success bool `json:"success"`
		Data    []struct {
			Role        string `json:"role"`
			Content     string `json:"content"`
			IsCompleted bool   `json:"is_completed"`
		} `json:"data"`
	}
	messagesURL := baseURL + "/api/v1/messages/" + sessionID + "/load?limit=10"
	doJSON(t, client, http.MethodGet, messagesURL, token, nil, http.StatusOK, &msgResp)
	require.GreaterOrEqual(t, len(msgResp.Data), 2, "expected user + assistant messages persisted")

	// 8. Exercise KB copy + cross-KB document move (reuse_vectors & reparse) without Redis.
	var copyResp struct {
		Success bool `json:"success"`
		Data    struct {
			TaskID   string `json:"task_id"`
			TargetID string `json:"target_id"`
		} `json:"data"`
	}
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/knowledge-bases/copy", token, map[string]any{
		"source_id": kbID,
	}, http.StatusOK, &copyResp)
	require.NotEmpty(t, copyResp.Data.TaskID)
	require.NotEmpty(t, copyResp.Data.TargetID)
	waitTaskProgressCompleted(
		t, client, baseURL+"/api/v1/knowledge-bases/copy/progress/"+copyResp.Data.TaskID, token, 30*time.Second,
	)

	var clonedSearchResp struct {
		Success bool `json:"success"`
		Data    []struct {
			Content string `json:"content"`
		} `json:"data"`
	}
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/knowledge-search", token, map[string]any{
		"query":              "Helios-7492",
		"knowledge_base_ids": []string{copyResp.Data.TargetID},
		"rerank":             map[string]any{"enabled": rerankOff},
	}, http.StatusOK, &clonedSearchResp)
	require.NotEmpty(t, clonedSearchResp.Data)
	require.Contains(t, clonedSearchResp.Data[0].Content, "Helios-7492")

	var moveTargetResp struct {
		Success bool `json:"success"`
		Data    struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/knowledge-bases", token, map[string]any{
		"name":               "Lite Move Target KB",
		"embedding_model_id": embedModelID,
		"summary_model_id":   chatModelID,
	}, http.StatusCreated, &moveTargetResp)
	moveDstKBID := moveTargetResp.Data.ID
	require.NotEmpty(t, moveDstKBID)

	moveAndVerify := func(srcKB, dstKB, mode string, ids []string) {
		var moveResp struct {
			Success bool `json:"success"`
			Data    struct {
				TaskID string `json:"task_id"`
			} `json:"data"`
		}
		doJSON(t, client, http.MethodPost, baseURL+"/api/v1/knowledge/move", token, map[string]any{
			"source_kb_id":  srcKB,
			"target_kb_id":  dstKB,
			"knowledge_ids": ids,
			"mode":          mode,
		}, http.StatusOK, &moveResp)
		require.NotEmpty(t, moveResp.Data.TaskID)
		waitTaskProgressCompleted(
			t, client, baseURL+"/api/v1/knowledge/move/progress/"+moveResp.Data.TaskID, token, 30*time.Second,
		)
	}

	extraID := uploadMarkdownDocument(
		t, client, baseURL, token, kbID, "helios-appendix.md", "# Appendix\n\nExtra batch move item.",
	)
	waitKnowledgeIndexed(t, client, baseURL, token, extraID, 45*time.Second)
	moveIDs := []string{knowledgeID, extraID}

	moveAndVerify(kbID, moveDstKBID, "reuse_vectors", moveIDs)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/knowledge-search", token, map[string]any{
		"query":              "Helios-7492",
		"knowledge_base_ids": []string{moveDstKBID},
		"rerank":             map[string]any{"enabled": rerankOff},
	}, http.StatusOK, &clonedSearchResp)
	require.NotEmpty(t, clonedSearchResp.Data)

	moveAndVerify(moveDstKBID, kbID, "reparse", moveIDs)
	for _, id := range moveIDs {
		waitKnowledgeIndexed(t, client, baseURL, token, id, 45*time.Second)
	}
	moveAndVerify(kbID, moveDstKBID, "reuse_vectors", moveIDs)

	t.Run("restored GitLab schedule runs while legacy Agent work stays idle", func(t *testing.T) {
		firstSync := time.Now().Add(5 * time.Second).Truncate(time.Second)
		nextSync := firstSync.Add(40 * time.Second)
		schedule := fmt.Sprintf("%d,%d * * * * *", firstSync.Second(), nextSync.Second())
		sourceID, publishNextRevision := registerScheduledGitLabSource(t, client, baseURL, token, kbID, schedule)
		waitForScheduledGitLabContent(t, client, baseURL, token, kbID, "Atlas-4017")
		waitForScheduledGitLabSync(t, client, baseURL, token, sourceID, nextSync.Add(-15*time.Second))
		stopLiteServer(t)

		verifyLegacyAutomation := seedLegacyAutomation(t, dbPath, loginResp.ActiveTenant.ID, loginResp.User.ID)
		publishNextRevision()
		stopRestartedServer := startLiteServer(t, client, baseURL, binPath, workDir, serverEnv)
		waitForScheduledGitLabContent(t, client, baseURL, token, kbID, "Meridian-5163")
		verifyLegacyAutomation(t)
		doJSON(t, client, http.MethodPost, baseURL+"/api/v1/datasource/"+sourceID+"/pause", token, nil, http.StatusOK, nil)
		stopRestartedServer(t)
	})
}

func TestSmokeModelOmitsKnowledgeAnswerWithoutRetrievedContext(t *testing.T) {
	modelServer := startLoopbackOpenAIServer(t)
	payload := `{
		"model": "smoke-chat-v1",
		"stream": true,
		"messages": [{"role": "user", "content": "What codename configures the Lite retrieval engine?"}]
	}`
	req, err := http.NewRequestWithContext(
		t.Context(), http.MethodPost, modelServer.URL+"/v1/chat/completions", strings.NewReader(payload),
	)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer sk-smoke-local")
	req.Header.Set("Content-Type", "application/json")
	resp, err := modelServer.Client().Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	reply, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.NotContains(t, string(reply), "Helios-7492")
}

func startLoopbackOpenAIServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()

	mux.HandleFunc("/v1/embeddings", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-smoke-local" {
			http.Error(w, "missing model credentials", http.StatusUnauthorized)
			return
		}
		var req struct {
			Model string `json:"model"`
			Input any    `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var inputs []string
		switch v := req.Input.(type) {
		case string:
			inputs = []string{v}
		case []any:
			for _, item := range v {
				inputs = append(inputs, fmt.Sprint(item))
			}
		default:
			inputs = []string{fmt.Sprint(v)}
		}

		type embItem struct {
			Object    string    `json:"object"`
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		}
		data := make([]embItem, len(inputs))
		for i, text := range inputs {
			data[i] = embItem{
				Object:    "embedding",
				Index:     i,
				Embedding: deterministicEmbedding(text),
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"object": "list",
			"model":  req.Model,
			"data":   data,
			"usage":  map[string]int{"prompt_tokens": 8, "total_tokens": 8},
		})
	})

	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-smoke-local" {
			http.Error(w, "missing model credentials", http.StatusUnauthorized)
			return
		}
		var req struct {
			Model    string `json:"model"`
			Stream   bool   `json:"stream"`
			Messages []struct {
				Role    string `json:"role"`
				Content any    `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		parts := []string{"No matching document context."}
		for _, m := range req.Messages {
			text := fmt.Sprint(m.Content)
			if m.Role == "user" && strings.Contains(text, "equipment inspection moved to Monday") {
				parts = []string{"Inspection: Monday at 09:30."}
				break
			}
			if strings.Contains(text, smokeKnowledgePassage) {
				parts = []string{"Helios-7492 ", "configures WeKnora Lite."}
			} else if !req.Stream && (strings.Contains(text, "rewrite") || strings.Contains(text, "改写")) {
				parts = []string{"What is the codename of the Lite retrieval engine?"}
			}
		}

		if !req.Stream {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":      "chatcmpl-smoke",
				"object":  "chat.completion",
				"created": time.Now().Unix(),
				"model":   req.Model,
				"choices": []map[string]any{{
					"index":         0,
					"finish_reason": "stop",
					"message":       map[string]string{"role": "assistant", "content": strings.Join(parts, "")},
				}},
			})
			return
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		flusher, _ := w.(http.Flusher)
		for _, part := range parts {
			chunk, _ := json.Marshal(map[string]any{
				"id":      "chatcmpl-smoke",
				"object":  "chat.completion.chunk",
				"created": time.Now().Unix(),
				"model":   req.Model,
				"choices": []map[string]any{{
					"index": 0,
					"delta": map[string]string{"content": part},
				}},
			})
			_, _ = fmt.Fprintf(w, "data: %s\n\n", chunk)
			if flusher != nil {
				flusher.Flush()
			}
		}
		doneChunk, _ := json.Marshal(map[string]any{
			"id":      "chatcmpl-smoke",
			"object":  "chat.completion.chunk",
			"created": time.Now().Unix(),
			"model":   req.Model,
			"choices": []map[string]any{{
				"index":         0,
				"delta":         map[string]string{},
				"finish_reason": "stop",
			}},
		})
		_, _ = fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", doneChunk)
		if flusher != nil {
			flusher.Flush()
		}
	})

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func deterministicEmbedding(text string) []float32 {
	vec := make([]float32, embeddingDims)
	vec[0] = 0.75
	lower := strings.ToLower(text)
	if strings.Contains(lower, "helios") || strings.Contains(lower, "lite") {
		vec[1] = 0.65
	}
	if strings.Contains(text, "双字") || strings.Contains(text, "索引") {
		vec[2] = 0.65
	}
	return vec
}

func findRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		require.NotEqual(t, dir, parent, "could not locate repository root")
		dir = parent
	}
}

func allocateFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = ln.Close() }()
	return ln.Addr().(*net.TCPAddr).Port
}

func startLiteServer(t *testing.T, client *http.Client, baseURL, binPath, workDir string, env []string) func(*testing.T) {
	t.Helper()
	var serverLogs syncBuffer
	srvCmd := exec.Command(binPath)
	srvCmd.Dir = workDir
	srvCmd.Stdout = &serverLogs
	srvCmd.Stderr = &serverLogs
	srvCmd.Env = env
	require.NoError(t, srvCmd.Start())

	var waitErr error
	done := make(chan struct{})
	go func() {
		waitErr = srvCmd.Wait()
		close(done)
	}()
	t.Cleanup(func() {
		select {
		case <-done:
		default:
			if srvCmd.Process != nil {
				_ = srvCmd.Process.Signal(syscall.SIGTERM)
			}
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				if srvCmd.Process != nil {
					_ = srvCmd.Process.Kill()
				}
				<-done
			}
		}
		if t.Failed() {
			t.Logf("WeKnora-lite server logs:\n%s", serverLogs.String())
		}
	})

	waitForHealth(t, client, baseURL, done, func() error { return waitErr }, &serverLogs)
	return func(t *testing.T) {
		t.Helper()
		require.NoError(t, srvCmd.Process.Signal(syscall.SIGTERM))
		select {
		case <-done:
			require.NoErrorf(t, waitErr, "WeKnora-lite did not exit cleanly on SIGTERM:\n%s", serverLogs.String())
		case <-time.After(15 * time.Second):
			t.Fatalf("timed out waiting for WeKnora-lite graceful shutdown:\n%s", serverLogs.String())
		}
	}
}

func waitForHealth(
	t *testing.T, client *http.Client, baseURL string, done <-chan struct{}, waitErr func() error, logs *syncBuffer,
) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-done:
			t.Fatalf("WeKnora-lite exited before becoming healthy (%v):\n%s", waitErr(), logs.String())
		default:
		}
		resp, err := client.Get(baseURL + "/health")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Fatalf("WeKnora-lite health check timed out:\n%s", logs.String())
}

func createModel(t *testing.T, client *http.Client, baseURL, token string, payload map[string]any) string {
	t.Helper()
	var resp struct {
		Success bool `json:"success"`
		Data    struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/models", token, payload, http.StatusCreated, &resp)
	require.True(t, resp.Success)
	require.NotEmpty(t, resp.Data.ID)
	return resp.Data.ID
}

func uploadMarkdownDocument(
	t *testing.T, client *http.Client, baseURL, token, kbID, filename, content string,
) string {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", filename)
	require.NoError(t, err)
	_, err = io.WriteString(part, content)
	require.NoError(t, err)
	require.NoError(t, mw.Close())

	req, err := http.NewRequestWithContext(
		context.Background(),
		http.MethodPost,
		fmt.Sprintf("%s/api/v1/knowledge-bases/%s/knowledge/file", baseURL, kbID),
		&body,
	)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", mw.FormDataContentType())

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equalf(t, http.StatusOK, resp.StatusCode, "upload document status=%d body=%s", resp.StatusCode, string(raw))

	var out struct {
		Success bool `json:"success"`
		Data    struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(raw, &out))
	require.NotEmpty(t, out.Data.ID)
	return out.Data.ID
}

func waitKnowledgeIndexed(
	t *testing.T, client *http.Client, baseURL, token, knowledgeID string, timeout time.Duration,
) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		var resp struct {
			Success bool `json:"success"`
			Data    struct {
				ParseStatus  string `json:"parse_status"`
				ErrorMessage string `json:"error_message"`
			} `json:"data"`
		}
		doJSON(t, client, http.MethodGet, baseURL+"/api/v1/knowledge/"+knowledgeID, token, nil, http.StatusOK, &resp)
		switch resp.Data.ParseStatus {
		case "completed":
			return
		case "failed":
			t.Fatalf("document indexing failed: %s", resp.Data.ErrorMessage)
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for knowledge %s to finish indexing", knowledgeID)
}

func waitTaskProgressCompleted(
	t *testing.T, client *http.Client, progressURL, token string, timeout time.Duration,
) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		var resp struct {
			Success bool `json:"success"`
			Data    struct {
				Status   string `json:"status"`
				Progress int    `json:"progress"`
				Failed   int    `json:"failed"`
				Error    string `json:"error"`
			} `json:"data"`
		}
		doJSON(t, client, http.MethodGet, progressURL, token, nil, http.StatusOK, &resp)
		switch resp.Data.Status {
		case "completed":
			require.Equal(t, 100, resp.Data.Progress)
			require.Zero(t, resp.Data.Failed, "task reported failed items: %s", resp.Data.Error)
			return
		case "failed":
			t.Fatalf("task %s failed: %s", progressURL, resp.Data.Error)
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for task %s to complete", progressURL)
}

func streamChat(
	t *testing.T, client *http.Client, url, token string, payload map[string]any,
) string {
	t.Helper()
	rawBody, err := json.Marshal(payload)
	require.NoError(t, err)

	req, err := http.NewRequestWithContext(
		context.Background(),
		http.MethodPost,
		url,
		bytes.NewReader(rawBody),
	)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("chat status=%d body=%s", resp.StatusCode, string(body))
	}

	var answer strings.Builder
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var ev struct {
			ResponseType string `json:"response_type"`
			Content      string `json:"content"`
		}
		require.NoErrorf(t, json.Unmarshal([]byte(data), &ev), "parse SSE payload: %s", data)
		if ev.ResponseType == "error" {
			t.Fatalf("SSE stream returned error event: %s", ev.Content)
		}
		if ev.ResponseType == "answer" {
			answer.WriteString(ev.Content)
		}
	}
	require.NoError(t, scanner.Err())
	return answer.String()
}

func doJSON(
	t *testing.T, client *http.Client, method, url, token string, body any, wantStatus int, out any,
) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(context.Background(), method, url, reader)
	require.NoError(t, err)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	respBytes, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equalf(
		t, wantStatus, resp.StatusCode,
		"%s %s returned %d: %s", method, url, resp.StatusCode, string(respBytes),
	)
	if out != nil {
		require.NoErrorf(t, json.Unmarshal(respBytes, out), "decode %s %s: %s", method, url, string(respBytes))
	}
}
