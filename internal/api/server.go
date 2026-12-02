package api

import (
	"bytes"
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
	"github.com/graph-gophers/graphql-go/relay"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

type Server struct {
	stopHistoryCleanup func()
	backgroundRuns     *processgraph.BackgroundRuns
	classifications    *classification.Service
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
	ProjectAccess                *projectaccess.Policy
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
	retriever := rag.New(db, cfg.Embedder)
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
	if explainer == nil {
		explainer, _ = cfg.Generator.(explanation.Generator)
	}
	definitions, _ := cfg.Summarizer.(glossary.DefinitionGenerator)
	processGraphs, _ := cfg.Summarizer.(processgraph.Generator)
	graphProfile := ""
	if cfg.Summarizer != nil {
		graphProfile = cfg.Summarizer.Profile()
	}
	backgroundRuns := processgraph.NewCachedBackgroundRuns(processGraphs, processgraphcache.NewWithTTL(db, graphProfile, cfg.AICacheTTL))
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
		ImpactReports: impactReports, ImpactScanner: impactScanner,
		TestCaseAssistant: testcaseassistant.New(testcaseassistant.NewSQLBasisReader(db), assistantModel, testcaseassistant.NewSQLCache(db, cfg.AICacheTTL)),
		DB:                db, Proposals: proposal.New(db), Classifications: classifications, Explanations: explanation.NewWithCacheTTL(db, explainer, cfg.AICacheTTL),
		RAG: retriever, Analysis: analyzer, Summaries: summaries, ChatLimits: chatLimits, Definitions: definitions,
		ProcessGraphs: processGraphs, ProcessGraphRuns: processgraph.NewRunStore(processGraphs), BackgroundGraphs: backgroundRuns,
	}
	schema, err := graphql.ParseSchema(graph.Schema, resolver, graphql.UseFieldResolvers(), graphql.MaxDepth(8), graphql.MaxParallelism(10))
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
	h := &relay.Handler{Schema: schema}
	return &Server{stopHistoryCleanup: startAnalysisHistoryCleanup(analyzer.PurgeExpired), db: db, classifications: classifications, analysis: analyzer, indexing: retriever, summaries: summaries, backgroundRuns: backgroundRuns, h: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/graphql" && r.URL.Path != "/events" && r.URL.Path != "/healthz" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "Bearer ") {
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
		if ws == "" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/healthz" {
			serveReadiness(db, w, r)
			return
		}
		identities := r.Header.Values(projectaccess.UserIDHeader)
		if cfg.ProjectAccess == nil {
			if len(identities) != 0 {
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
		} else {
			if len(identities) != 1 {
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
			principal, ok := cfg.ProjectAccess.Lookup(ws, identities[0])
			if !ok {
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
			r = r.WithContext(projectaccess.WithPrincipal(r.Context(), principal))
		}
		if r.URL.Path == "/events" {
			if r.Method != http.MethodGet {
				w.Header().Set("Allow", "GET")
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			serveEvents(db, ws, w, r, backgroundRuns, generatorProfile, embeddingProfile)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		var request struct {
			Query         string         `json:"query"`
			OperationName string         `json:"operationName"`
			Variables     map[string]any `json:"variables"`
		}
		if err = json.Unmarshal(body, &request); err != nil {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		doc, err := parseBoundedQuery(request.Query)
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"errors":[{"message":"invalid or oversized query"}]}`))
			return
		}
		principal, _ := projectaccess.FromContext(r.Context())
		if principal.Restricted() && (len(schema.ValidateWithVariables(request.Query, request.Variables)) != 0 ||
			!authorizeViewer(doc, request.OperationName, request.Variables, principal)) {
			w.Header().Set("X-Project-Creator-Access-Denied", "project")
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		serveTaggedGraphQL(h, w, r.WithContext(graph.WithBudget(graph.WithWorkspace(r.Context(), ws))))
	})}, nil
}

func serveReadiness(db *sql.DB, w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var exists int
	err := db.QueryRowContext(r.Context(), "SELECT 1 FROM projects LIMIT 1").Scan(&exists)
	if err != nil && err != sql.ErrNoRows {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.h.ServeHTTP(w, r) }
func (s *Server) Close() error {
	s.stopHistoryCleanup()
	s.backgroundRuns.Close()
	s.classifications.Close()
	s.summaries.Close()
	s.analysis.Close()
	s.indexing.Close()
	return s.db.Close()
}
