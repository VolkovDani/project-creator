package main

import (
	"context"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/VolkovDani/project-creator/internal/api"
	"github.com/VolkovDani/project-creator/internal/projectaccess"
)

func main() {
	if len(os.Args) >= 2 && os.Args[1] == "mcp" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := runMCP(ctx, os.Args[2:], os.Getenv); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) >= 2 && os.Args[1] == "clear-process-graph-cache" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := runClearProcessGraphCache(ctx, os.Args[2:], os.Getenv, os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) >= 2 && os.Args[1] == "clear-ai-cache" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := runClearAICache(ctx, os.Args[2:], os.Getenv, os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "healthcheck" {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		probe := healthcheck
		endpoint := "http://127.0.0.1:8080/graphql"
		if os.Getenv("PROJECT_CREATOR_AUTH_MODE") == "gateway" {
			probe = gatewayHealthcheck
			endpoint = "http://127.0.0.1:8080/healthz"
		}
		if err := probe(ctx, endpoint, os.Getenv("PROJECT_CREATOR_TOKEN")); err != nil {
			log.Fatal(err)
		}
		return
	}
	token := os.Getenv("PROJECT_CREATOR_TOKEN")
	if len(token) < 32 {
		log.Fatal("PROJECT_CREATOR_TOKEN must have at least 32 characters")
	}
	path := os.Getenv("PROJECT_CREATOR_DATABASE_URL")
	if path == "" {
		log.Fatal("PROJECT_CREATOR_DATABASE_URL is required")
	}
	addr := os.Getenv("PROJECT_CREATOR_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	if strings.TrimSpace(token) != token {
		log.Fatal("token must not contain edge whitespace")
	}
	access, err := projectaccess.ParseConfig(os.Getenv("PROJECT_CREATOR_AUTH_MODE"), os.Getenv("PROJECT_CREATOR_ADMIN_USER_IDS"), os.Getenv("PROJECT_CREATOR_USER_ID_HEADER"), os.Getenv("PROJECT_CREATOR_GATEWAY_SECRET_HEADER"), os.Getenv("PROJECT_CREATOR_GATEWAY_SECRET"))
	if err != nil {
		log.Fatal(err)
	}
	embedder, err := configuredEmbedder(os.Getenv)
	if err != nil {
		log.Fatal("invalid embedding configuration: ", err)
	}
	generator, err := configuredGenerator(os.Getenv)
	if err != nil {
		log.Fatal("invalid analysis configuration: ", err)
	}
	summarizer, err := configuredSummarizer(os.Getenv)
	if err != nil {
		log.Fatal("invalid summary configuration: ", err)
	}
	minSourceChars, err := configuredSummaryMinSourceChars(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	classifier, err := configuredRecordClassifier(os.Getenv)
	if err != nil {
		log.Fatal("invalid record classification configuration: ", err)
	}
	threshold, err := configuredAnalysisDefaultThreshold(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	retentionDays, err := configuredAnalysisHistoryRetentionDays(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	cacheTTL, err := configuredAICacheTTL(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	gitLab, err := configuredGitLab(os.Getenv, generator)
	if err != nil {
		log.Fatal(err)
	}
	s, err := api.NewConfigured(path, map[string]string{token: "default"}, api.Config{
		ProjectAccess: access, MCPToken: os.Getenv("PROJECT_CREATOR_MCP_TOKEN"),
		GitLab:   gitLab,
		Embedder: embedder, Generator: generator, Summarizer: summarizer, Classifier: classifier,
		InstallationOwnerWorkspace: "default", SummaryMinSourceChars: minSourceChars, DefaultAnalysisThreshold: threshold, AnalysisHistoryRetentionDays: retentionDays, AICacheTTL: cacheTTL,
	})
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	err = serveHTTP(ctx, &http.Server{Addr: addr, Handler: api.LogRequests(logger, s), BaseContext: func(net.Listener) context.Context { return ctx }})
	closeErr := s.Close()
	if err != nil {
		log.Fatal(err)
	}
	if closeErr != nil {
		log.Fatal(closeErr)
	}
}
