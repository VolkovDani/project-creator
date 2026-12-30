package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/VolkovDani/project-creator/internal/storage"
)

type aiCacheScope struct {
	projectChatActions bool
	gitLab             bool
	classification     bool
	axis               string
	definitions        bool
	processGraphs      bool
	syncGraphs         bool
	searchEmbeddings   bool
	testCaseAssistant  bool
	impactReports      bool
	impactEmbeddings   bool
}

func runClearAICache(ctx context.Context, args []string, getenv func(string) string, output io.Writer) error {
	flags := flag.NewFlagSet("clear-ai-cache", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	confirmed := flags.Bool("yes", false, "delete the cached results")
	var scope aiCacheScope
	selectScope := func(value aiCacheScope) error {
		if scope != (aiCacheScope{}) || value == (aiCacheScope{}) {
			return errors.New("select exactly one valid cache section, group or --all")
		}
		scope = value
		return nil
	}
	flags.Func("section", "select one cache section", func(value string) error {
		return selectScope(map[string]aiCacheScope{
			"project-chat-actions":        {projectChatActions: true},
			"gitlab-issues":               {gitLab: true},
			"classification-meaning":      {classification: true, axis: "meaning"},
			"classification-form":         {classification: true, axis: "form"},
			"glossary-definitions":        {definitions: true},
			"process-graphs":              {processGraphs: true},
			"sync-process-graphs":         {syncGraphs: true},
			"search-embeddings":           {searchEmbeddings: true},
			"test-case-assistant":         {testCaseAssistant: true},
			"test-case-impact":            {impactReports: true},
			"test-case-impact-embeddings": {impactEmbeddings: true},
		}[value])
	})
	flags.Func("group", "select one cache group", func(value string) error {
		return selectScope(map[string]aiCacheScope{
			"project-chat":   {projectChatActions: true},
			"gitlab":         {gitLab: true},
			"classification": {classification: true},
			"diagrams":       {processGraphs: true, syncGraphs: true},
			"search":         {searchEmbeddings: true},
			"glossary":       {definitions: true},
			"test-cases":     {testCaseAssistant: true, impactReports: true, impactEmbeddings: true},
		}[value])
	})
	flags.BoolFunc("all", "select every cache section", func(value string) error {
		if value != "true" {
			return errors.New("--all requires an affirmative selection")
		}
		return selectScope(aiCacheScope{projectChatActions: true, gitLab: true, classification: true, definitions: true, processGraphs: true, syncGraphs: true, searchEmbeddings: true, testCaseAssistant: true, impactReports: true, impactEmbeddings: true})
	})
	var projectID string
	flags.Func("project-id", "limit the operation to this project ID", func(value string) error {
		if strings.TrimSpace(value) == "" {
			return errors.New("project ID must not be empty")
		}
		projectID = value
		return nil
	})
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || scope == (aiCacheScope{}) {
		return errors.New("usage: clear-ai-cache (--section project-chat-actions|gitlab-issues|classification-meaning|classification-form|glossary-definitions|process-graphs|sync-process-graphs|search-embeddings|test-case-assistant|test-case-impact|test-case-impact-embeddings | --group project-chat|gitlab|classification|diagrams|search|glossary|test-cases | --all) [--project-id ID] [--yes]")
	}

	db, err := storage.Open(getenv("PROJECT_CREATOR_DATABASE_URL"))
	if err != nil {
		return errors.New("cannot open the configured PostgreSQL database")
	}
	defer db.Close()
	count, err := operateAICaches(ctx, db, scope, projectID, *confirmed)
	if err != nil {
		return errors.New("AI cache database operation failed")
	}
	_, err = fmt.Fprintln(output, count)
	return err
}

func operateAICaches(ctx context.Context, db *sql.DB, scope aiCacheScope, projectID string, confirmed bool) (int64, error) {
	options := &sql.TxOptions{}
	if !confirmed {
		options.ReadOnly = true
		options.Isolation = sql.LevelRepeatableRead
	}
	tx, err := db.BeginTx(ctx, options)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var count int64
	if scope.projectChatActions {
		rows, err := operateAICache(ctx, tx, confirmed,
			`SELECT count(*) FROM project_chat_action_cache WHERE $1='' OR project_id=$1`,
			`DELETE FROM project_chat_action_cache WHERE $1='' OR project_id=$1`, projectID)
		if err != nil {
			return 0, err
		}
		count += rows
	}
	if scope.gitLab {
		rows, err := operateAICache(ctx, tx, confirmed,
			`SELECT count(*) FROM gitlab_review_cache WHERE $1='' OR project_id=$1`,
			`DELETE FROM gitlab_review_cache WHERE $1='' OR project_id=$1`, projectID)
		if err != nil {
			return 0, err
		}
		count += rows
	}
	if scope.classification {
		rows, err := operateAICache(ctx, tx, confirmed,
			`SELECT count(*) FROM classification_explanation_cache WHERE ($1='' OR project_id=$1) AND ($2='' OR axis=$2)`,
			`DELETE FROM classification_explanation_cache WHERE ($1='' OR project_id=$1) AND ($2='' OR axis=$2)`,
			projectID, scope.axis)
		if err != nil {
			return 0, err
		}
		count += rows
	}
	if scope.definitions {
		rows, err := operateAICache(ctx, tx, confirmed,
			`SELECT count(*) FROM glossary_definition_cache WHERE $1='' OR project_id=$1`,
			`DELETE FROM glossary_definition_cache WHERE $1='' OR project_id=$1`, projectID)
		if err != nil {
			return 0, err
		}
		count += rows
	}
	if scope.syncGraphs {
		rows, err := operateAICache(ctx, tx, confirmed,
			`SELECT count(*) FROM sync_process_graph_cache WHERE $1='' OR project_id=$1`,
			`DELETE FROM sync_process_graph_cache WHERE $1='' OR project_id=$1`, projectID)
		if err != nil {
			return 0, err
		}
		count += rows
	}
	if scope.searchEmbeddings {
		rows, err := operateAICache(ctx, tx, confirmed,
			`SELECT count(*) FROM search_embedding_cache WHERE $1='' OR project_id=$1`,
			`DELETE FROM search_embedding_cache WHERE $1='' OR project_id=$1`, projectID)
		if err != nil {
			return 0, err
		}
		count += rows
	}
	if scope.processGraphs {
		rows, err := operateAICache(ctx, tx, confirmed,
			`SELECT count(*) FROM process_graph_cache WHERE $1='' OR project_id=$1`,
			`DELETE FROM process_graph_cache WHERE $1='' OR project_id=$1`, projectID)
		if err != nil {
			return 0, err
		}
		count += rows
	}
	if scope.testCaseAssistant {
		rows, err := operateAICache(ctx, tx, confirmed,
			`SELECT count(*) FROM test_case_assistant_cache WHERE ($1='' OR project_id=$1)`,
			`DELETE FROM test_case_assistant_cache WHERE ($1='' OR project_id=$1)`,
			projectID)
		if err != nil {
			return 0, err
		}
		count += rows
	}
	if scope.impactReports {
		rows, err := operateAICache(ctx, tx, confirmed,
			`SELECT count(*) FROM test_case_impact_reports WHERE cache_key IS NOT NULL AND ($1='' OR project_id=$1)`,
			`UPDATE test_case_impact_reports SET cache_key=NULL WHERE cache_key IS NOT NULL AND ($1='' OR project_id=$1)`,
			projectID)
		if err != nil {
			return 0, err
		}
		count += rows
	}
	if scope.impactEmbeddings {
		rows, err := operateAICache(ctx, tx, confirmed,
			`SELECT count(*) FROM test_case_impact_embeddings WHERE ($1='' OR project_id=$1)`,
			`DELETE FROM test_case_impact_embeddings WHERE ($1='' OR project_id=$1)`,
			projectID)
		if err != nil {
			return 0, err
		}
		count += rows
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return count, nil
}

func operateAICache(ctx context.Context, tx *sql.Tx, confirmed bool, previewSQL, deleteSQL string, args ...any) (int64, error) {
	if confirmed {
		result, err := tx.ExecContext(ctx, deleteSQL, args...)
		if err != nil {
			return 0, err
		}
		return result.RowsAffected()
	}
	var count int64
	err := tx.QueryRowContext(ctx, previewSQL, args...).Scan(&count)
	return count, err
}
