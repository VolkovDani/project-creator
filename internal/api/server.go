package api

import (
	"bytes"
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/VolkovDani/project-creator/contracts"
	"github.com/VolkovDani/project-creator/graph"
	"github.com/VolkovDani/project-creator/internal/analysis"
	"github.com/VolkovDani/project-creator/internal/chatlimit"
	"github.com/VolkovDani/project-creator/internal/classification"
	"github.com/VolkovDani/project-creator/internal/explanation"
	"github.com/VolkovDani/project-creator/internal/gitlabreview"
	"github.com/VolkovDani/project-creator/internal/glossary"
	"github.com/VolkovDani/project-creator/internal/processgraph"
	"github.com/VolkovDani/project-creator/internal/processgraphcache"
	"github.com/VolkovDani/project-creator/internal/projectaccess"
	"github.com/VolkovDani/project-creator/internal/proposal"
	"github.com/VolkovDani/project-creator/internal/rag"
	"github.com/VolkovDani/project-creator/internal/storage"
	"github.com/VolkovDani/project-creator/internal/summary"
	"github.com/VolkovDani/project-creator/internal/testcaseassistant"
	"github.com/VolkovDani/project-creator/internal/testcaseimpact"
	graphql "github.com/graph-gophers/graphql-go"
	graphqllog "github.com/graph-gophers/graphql-go/log"
	"github.com/graph-gophers/graphql-go/relay"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

type Server struct {
	gitLab             *gitlabreview.Service
	stopHistoryCleanup func()
	backgroundRuns     *processgraph.BackgroundRuns
	classifications    *classification.Service
	explanations       *explanation.Service
	summaries          *summary.Service
	db                 *sql.DB
	h                  http.Handler
	analysis           *analysis.Service
	indexing           *rag.Service
}

func New(path string, tokens map[string]string) (*Server, error) {
	return NewWithEmbedder(path, tokens, nil)
}

func NewWithEmbedder(path string, tokens map[string]string, embedder rag.Embedder) (*Server, error) {
	return NewWithProviders(path, tokens, embedder, nil)
}
func NewWithProviders(path string, tokens map[string]string, embedder rag.Embedder, generator analysis.Generator) (*Server, error) {
	return NewWithSummaryProviders(path, tokens, embedder, generator, nil)
}
func NewWithSummaryProviders(path string, tokens map[string]string, embedder rag.Embedder, generator analysis.Generator, summarizer summary.Generator) (*Server, error) {
	return NewConfigured(path, tokens, Config{
		Embedder: embedder, Generator: generator, Summarizer: summarizer,
		DefaultAnalysisThreshold: contracts.AnalysisConstraints().DefaultThreshold,
	})
}

type Config struct {
	ProjectAccess                projectaccess.Config
	MCPToken                     string
	GitLab                       *gitlabreview.Config
	InstallationOwnerWorkspace   string
	Classifier                   classification.Classifier
	Embedder                     rag.Embedder
	Generator                    analysis.Generator
	Summarizer                   summary.Generator
	SummaryMinSourceChars        int
	DefaultAnalysisThreshold     float64
	AnalysisHistoryRetentionDays int
	AICacheTTL                   time.Duration
}

func NewConfigured(path string, tokens map[string]string, cfg Config) (*Server, error) {
	if cfg.AICacheTTL < 0 {
		return nil, errors.New("invalid AI cache lifetime")
	}
	if !contracts.AnalysisConstraints().ValidThreshold(cfg.DefaultAnalysisThreshold) {
		return nil, errors.New("invalid analysis default threshold")
	}
	if cfg.AnalysisHistoryRetentionDays == 0 {
		cfg.AnalysisHistoryRetentionDays = analysis.DefaultRetentionDays
	}
	if cfg.AnalysisHistoryRetentionDays < 1 || cfg.AnalysisHistoryRetentionDays > analysis.MaxRetentionDays {
		return nil, errors.New("invalid analysis history retention period")
	}
	if len(tokens) == 0 {
		return nil, errors.New("at least one workspace token is required")
	}
	for token, workspace := range tokens {
		if len(token) < 7 || workspace == "" {
			return nil, errors.New("invalid workspace token")
		}
	}
	models, adapters := configuredChatModels(cfg)
	if cfg.InstallationOwnerWorkspace != "" {
		ownerFound := false
		for _, workspace := range tokens {
			ownerFound = ownerFound || workspace == cfg.InstallationOwnerWorkspace
		}
		if !ownerFound {
			return nil, errors.New("installation owner workspace is not configured")
		}
	}
	db, err := storage.Open(path)
	if err != nil {
		return nil, err
	}
	if !cfg.ProjectAccess.Gateway() {
		if err := projectaccess.CheckLocal(context.Background(), db); err != nil {
			db.Close()
			return nil, err
		}
	} else if cfg.MCPToken != "" {
		if _, exists := tokens[cfg.MCPToken]; exists || len(cfg.MCPToken) < 32 || cfg.InstallationOwnerWorkspace == "" {
			db.Close()
			return nil, errors.New("invalid or reused PROJECT_CREATOR_MCP_TOKEN")
		}
	}
	chatLimits := chatlimit.New(db, models, cfg.InstallationOwnerWorkspace)
	for _, adapter := range adapters {
		adapter.SetChatLimits(chatLimits.Lookup)
	}
	summaries := summary.NewWithThreshold(db, cfg.Summarizer, cfg.SummaryMinSourceChars)
	workspaces := make([]string, 0, len(tokens))
	seen := map[string]bool{}
	for _, w := range tokens {
		if !seen[w] {
			workspaces = append(workspaces, w)
			seen[w] = true
		}
	}
	sort.Strings(workspaces)
	if err = summaries.Start(workspaces); err != nil {
		db.Close()
		return nil, errors.New("summary queue startup unavailable")
	}
	retriever := rag.NewWithCacheTTL(db, cfg.Embedder, cfg.AICacheTTL)
	embeddingProfile := ""
	if cfg.Embedder != nil {
		embeddingProfile = cfg.Embedder.Profile()
	}
	analyzer := analysis.NewWithDefaultThreshold(db, workspaces, retriever, cfg.Generator, embeddingProfile, cfg.DefaultAnalysisThreshold)
	analyzer.SetRetentionDays(cfg.AnalysisHistoryRetentionDays)
	generatorProfile := ""
	if cfg.Generator != nil {
		generatorProfile = analyzer.Profile()
	}
	classifications := classification.New(db, cfg.Classifier)
	explainer, _ := cfg.Summarizer.(explanation.Generator)
	if explainer == nil || explainer.ExplanationProfile() == "" {
		explainer, _ = cfg.Generator.(explanation.Generator)
	}
	definitions, _ := cfg.Summarizer.(glossary.DefinitionGenerator)
	processGraphs, _ := cfg.Summarizer.(processgraph.Generator)
	graphProfile := ""
	if cfg.Summarizer != nil {
		graphProfile = cfg.Summarizer.Profile()
	}
	backgroundRuns := processgraph.NewCachedBackgroundRuns(processGraphs, processgraphcache.NewWithTTL(db, graphProfile, cfg.AICacheTTL))
	syncProfile := graphProfile
	if provider, ok := processGraphs.(interface{ ProcessGraphProfile() string }); ok {
		syncProfile = provider.ProcessGraphProfile()
	}
	var graphDrafts *processgraphcache.Store
	if syncProfile != "" {
		graphDrafts = processgraphcache.NewWithTTL(db, "sync-v1:"+syncProfile, cfg.AICacheTTL)
	}
	assistantModel, _ := cfg.Summarizer.(testcaseassistant.Generator)
	if assistantModel == nil {
		assistantModel, _ = cfg.Generator.(testcaseassistant.Generator)
	}
	impactModel, _ := cfg.Summarizer.(testcaseimpact.ImpactGenerator)
	if impactModel == nil {
		impactModel, _ = cfg.Generator.(testcaseimpact.ImpactGenerator)
	}
	impactReports := testcaseimpact.NewStore(db, testcaseimpact.StoredCaseEditor{})
	impactScanner := testcaseimpact.NewScanner(testcaseimpact.NewSQLScanReader(db), impactReports,
		testcaseimpact.NewEmbeddingSearch(db, retriever, cfg.AICacheTTL), impactModel, cfg.AICacheTTL)
	resolver := &graph.Resolver{
		GitLab:        gitlabreview.New(db, cfg.InstallationOwnerWorkspace, cfg.GitLab, cfg.AICacheTTL),
		ImpactReports: impactReports, ImpactScanner: impactScanner,
		TestCaseAssistant: testcaseassistant.New(testcaseassistant.NewSQLBasisReader(db), assistantModel, testcaseassistant.NewSQLCache(db, cfg.AICacheTTL)),
		DB:                db, Proposals: proposal.New(db), Classifications: classifications, Explanations: explanation.NewWithCacheTTL(db, explainer, cfg.AICacheTTL),
		RAG: retriever, Analysis: analyzer, Summaries: summaries, ChatLimits: chatLimits, Definitions: definitions,
		DefinitionCache: glossary.NewDefinitionCache(db, cfg.AICacheTTL),
		GraphDrafts:     graphDrafts,
		ProcessGraphs:   processGraphs, ProcessGraphRuns: processgraph.NewRunStore(processGraphs), BackgroundGraphs: backgroundRuns,
	}
	schema, err := graphql.ParseSchema(graph.Schema, resolver, graphql.UseFieldResolvers(), graphql.MaxDepth(8), graphql.MaxParallelism(10), graphql.Logger(graphqllog.LoggerFunc(logGraphQLPanic)))
	if err != nil {
		backgroundRuns.Close()
		analyzer.Close()
		summaries.Close()
		db.Close()
		return nil, err
	}
	if err = retriever.StartQueue(workspaces); err != nil {
		backgroundRuns.Close()
		analyzer.Close()
		summaries.Close()
		db.Close()
		return nil, errors.New("index queue startup unavailable")
	}
	if err = classifications.Start(workspaces); err != nil {
		backgroundRuns.Close()
		classifications.Close()
		retriever.Close()
		analyzer.Close()
		summaries.Close()
		db.Close()
		return nil, errors.New("classification queue startup unavailable")
	}
	if err = announceStartup(db, tokens); err != nil {
		backgroundRuns.Close()
		classifications.Close()
		retriever.Close()
		analyzer.Close()
		summaries.Close()
		db.Close()
		return nil, errors.New("startup cache invalidation unavailable")
	}
	resolver.Explanations.Start(workspaces)
	resolver.GitLab.Start()
	h := &relay.Handler{Schema: schema}
	return &Server{gitLab: resolver.GitLab, explanations: resolver.Explanations, stopHistoryCleanup: startAnalysisHistoryCleanup(analyzer.PurgeExpired), db: db, classifications: classifications, analysis: analyzer, indexing: retriever, summaries: summaries, backgroundRuns: backgroundRuns, h: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		if r.URL.Path != "/graphql" && r.URL.Path != "/events" && r.URL.Path != "/healthz" {
			markRequestFailure(r, "route_not_found")
			http.NotFound(w, r)
			return
		}
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "Bearer ") {
			markRequestFailure(r, "authorization_required")
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		token := strings.TrimPrefix(auth, "Bearer ")
		ws := ""
		for candidate, workspace := range tokens {
			if subtle.ConstantTimeCompare([]byte(candidate), []byte(token)) == 1 {
				ws = workspace
			}
		}
		mcp := cfg.ProjectAccess.Gateway() && cfg.MCPToken != "" && subtle.ConstantTimeCompare([]byte(token), []byte(cfg.MCPToken)) == 1 && r.URL.Path == "/graphql"
		if mcp {
			ws = cfg.InstallationOwnerWorkspace
		}
		if ws == "" {
			markRequestFailure(r, "invalid_token")
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/healthz" {
			if r.Method != http.MethodGet {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			var exists bool
			if err := db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT FROM projects WHERE workspace=$1)", ws).Scan(&exists); err != nil {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if mcp {
			r = r.WithContext(projectaccess.WithPrincipal(r.Context(), projectaccess.Principal{Login: "@mcp", SystemAdmin: true, Admins: cfg.ProjectAccess.Admins}))
		} else {
			identified, e := identify(r, db, ws, cfg.ProjectAccess)
			if e != nil {
				if errors.Is(e, projectaccess.ErrForbidden) {
					http.Error(w, "Unauthorized", http.StatusUnauthorized)
				} else {
					http.Error(w, "Unavailable", http.StatusServiceUnavailable)
				}
				return
			}
			r = identified
		}
		if r.URL.Path == "/events" {
			if r.Method != http.MethodGet {
				markRequestFailure(r, "method_not_allowed")
				w.Header().Set("Allow", "GET")
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			serveEvents(db, ws, w, r, backgroundRuns, generatorProfile, embeddingProfile)
			return
		}
		r.Body = http.MaxBytesReader(requestBodyWriter(r, w), r.Body, 1<<20)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			markRequestFailure(r, "invalid_request_body")
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		var request struct {
			Query         string         `json:"query"`
			OperationName string         `json:"operationName"`
			Variables     map[string]any `json:"variables"`
		}
		if err = json.Unmarshal(body, &request); err != nil {
			markRequestFailure(r, "invalid_json")
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		doc, err := parseBoundedQuery(request.Query)
		if err != nil {
			markRequestFailure(r, "invalid_query_budget")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"errors":[{"message":"invalid or oversized query"}]}`))
			return
		}
		if cfg.ProjectAccess.Gateway() && len(schema.ValidateWithVariables(request.Query, request.Variables)) > 0 {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		ctx, stop, allowed := authorizeOperation(r.Context(), db, ws, doc, request.OperationName, request.Variables)
		if !allowed {
			w.Header().Set("X-Project-Creator-Access-Denied", "project")
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		if stop != nil {
			defer stop()
		}
		r = r.WithContext(ctx)
		r.Body = io.NopCloser(bytes.NewReader(body))
		// Read the replay point before resolving the snapshot. An event committed
		// during resolution may cause a refresh, but cannot be missed at hydration.
		if r.Header.Get("X-Project-Creator-Snapshot") == "1" {
			var cursor string
			err := db.QueryRowContext(r.Context(), "SELECT id FROM cache_events WHERE workspace=$1 ORDER BY seq DESC LIMIT 1", ws).Scan(&cursor)
			if err == nil {
				w.Header().Set("X-Project-Creator-Event-ID", eventScope(r.Context(), ws)+cursor)
			} else if err != sql.ErrNoRows {
				markRequestFailure(r, "event_store_unavailable")
				http.Error(w, "event stream unavailable", http.StatusServiceUnavailable)
				return
			}
		}
		serveTaggedGraphQL(h, w, r.WithContext(graph.WithBudget(graph.WithWorkspace(r.Context(), ws))))
	})}, nil
}
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.h.ServeHTTP(w, r) }
func (s *Server) Close() error {
	s.stopHistoryCleanup()
	s.gitLab.Close()
	s.backgroundRuns.Close()
	s.explanations.Close()
	s.classifications.Close()
	s.summaries.Close()
	s.analysis.Close()
	s.indexing.Close()
	return s.db.Close()
}
