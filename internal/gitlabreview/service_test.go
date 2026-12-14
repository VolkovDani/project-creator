package gitlabreview

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/VolkovDani/project-creator/internal/analysis"
	"github.com/VolkovDani/project-creator/internal/gitlabreader"
	"github.com/VolkovDani/project-creator/internal/storage"
)

type fake struct {
	lists, generated int
	partial          bool
}

func (f *fake) List(ctx context.Context, source string, visit func(gitlabreader.Issue) error) error {
	f.lists++
	for _, number := range []int64{1, 2} {
		if number == 2 && f.partial {
			return errors.New("source failure")
		}
		issue, _ := f.Get(ctx, source, 12, number)
		if err := visit(issue); err != nil {
			return err
		}
	}
	return nil
}
func (f *fake) Get(ctx context.Context, source string, p, iid int64) (gitlabreader.Issue, error) {
	return gitlabreader.Issue{ProjectID: p, IID: iid, Title: "Grant access"}, nil
}
func (f *fake) GitLabProfile() string { return "fixture" }
func (f *fake) AnalyzeGitLab(ctx context.Context, in analysis.GitLabInput) (analysis.GitLabResult, error) {
	f.generated++
	return analysis.GitLabResult{Proposals: []analysis.GitLabProposal{{Text: "Grant access", Quote: "Grant access"}}}, nil
}

func reviewDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires PostgreSQL")
	}
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })
	schema := "gitlab_" + strings.ToLower(rand.Text())
	if _, err = admin.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Exec("DROP SCHEMA " + schema + " CASCADE") })
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := storage.Open(u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err = db.Exec(`INSERT INTO projects VALUES ('p','ws','P','G','','now','now')`); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestScheduleClaimAndPartialRetry(t *testing.T) {
	db := reviewDB(t)
	ctx := t.Context()
	f := &fake{partial: true}
	cfg := Config{Reader: f, Model: f, At: "00:00", Origin: "https://example.test", Projects: map[string][]string{"p": {"12"}}}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := New(db, "ws", &cfg, 0)
	s.tick(now)
	s.wg.Wait()
	page, err := s.List(ctx, "ws", "p", 1, nil, "")
	if err != nil || page.Schedule != "00:00 UTC" || page.Status != "partial" || page.Warning != "source" || len(page.Items) != 1 || page.Items[0].Verdict != "no_baseline" {
		t.Fatal(page, err)
	}
	s.Close()
	f.partial = false
	s = New(db, "ws", &cfg, 0)
	defer s.Close()
	s.tick(now.Add(30 * time.Second))
	s.wg.Wait()
	if f.lists != 1 {
		t.Fatal("scheduled twice after restart")
	}
	if s.Run(ctx, "ws", "p", "") != "started" {
		t.Fatal("retry failed")
	}
	s.wg.Wait()
	page, err = s.List(ctx, "ws", "p", 1, nil, "")
	if err != nil || page.Status != "completed" || page.Checked != 2 || page.Created != 1 || f.generated != 2 || !page.More {
		t.Fatal(page, err, f.generated)
	}
	next, err := s.List(ctx, "ws", "p", 1, &page.CursorTime, page.CursorID)
	if err != nil || len(next.Items) != 1 || next.More || next.Items[0].Issue == page.Items[0].Issue {
		t.Fatal(next, err)
	}
	if s.Run(ctx, "ws", "p", "12#2") != "started" {
		t.Fatal("manual run failed")
	}
	s.wg.Wait()
	if f.lists != 2 || f.generated != 2 {
		t.Fatal("unnecessary rescan")
	}
	s.tick(now.AddDate(0, 0, 1))
	s.wg.Wait()
	if f.lists != 3 || f.generated != 2 {
		t.Fatal("daily schedule or cache failed")
	}
}
