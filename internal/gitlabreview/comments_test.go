package gitlabreview

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/VolkovDani/project-creator/contracts"
	"github.com/VolkovDani/project-creator/internal/gitlabreader"
)

func TestPublishedCommentInvalidatesReview(t *testing.T) {
	db := reviewDB(t)
	if _, err := db.Exec(`INSERT INTO gitlab_comments(workspace, project_id, origin, issue, marker)
  VALUES('ws','p','https://example.test','12#1','marker')`); err != nil {
		t.Fatal(err)
	}
	count := func() int {
		t.Helper()
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM cache_events WHERE workspace='ws' AND 'project:p:gitlab'=ANY(keys)`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := count()
	if _, err := db.Exec(`UPDATE gitlab_comments SET note_id=22,body='Edited comment'`); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != before+1 {
		t.Fatalf("got %d invalidations, expected %d", n, before+1)
	}
}

func TestCommentValidation(t *testing.T) {
	limit := strings.Repeat("я", contracts.GitLabCommentMaxLength())
	if !validComment(limit) || !validComment("Does A/B apply?\n\nCheck it.") {
		t.Fatal("valid text rejected")
	}
	for _, body := range []string{"", "\r\n\t ", "\x00", "\xff", limit + "я", "/close", "why\n  /assign user", "hmm\r/reopen", "<!-- project-creator-gitlab:fake -->"} {
		if validComment(body) {
			t.Errorf("accepted invalid comment of length %d", len(body))
		}
	}
}

type commentFixture struct {
	fake
	issue           gitlabreader.Issue
	revoked, hidden bool
	failure         error
	beforeWrite     func()
	afterRead       func()
	calls           []int64
	body            string
}

func (f *commentFixture) Get(_ context.Context, source string, project, iid int64) (gitlabreader.Issue, error) {
	if f.revoked || project != 12 || iid != 1 || source != "12" {
		return gitlabreader.Issue{}, errors.New("private source error")
	}
	if f.afterRead != nil {
		f.afterRead()
	}
	return f.issue, nil
}

func (f *commentFixture) Publish(_ context.Context, project, iid, note int64, body string) (int64, error) {
	if project != 12 || iid != 1 || (note != 0 && note != 22) {
		return 0, errors.New("wrong target")
	}
	if f.beforeWrite != nil {
		f.beforeWrite()
	}
	f.calls = append(f.calls, note)
	f.body = body
	if f.failure != nil {
		return 0, f.failure
	}
	return 22, nil
}

func (f *commentFixture) FindPublished(_ context.Context, project, iid int64, marker string) (int64, error) {
	if !f.hidden && project == 12 && iid == 1 && strings.HasSuffix(f.body, "\n"+marker) {
		return 22, nil
	}
	return 0, nil
}

func commentReview(t *testing.T) (*Service, *commentFixture, Report) {
	t.Helper()
	ctx := t.Context()
	db := reviewDB(t)
	f := &commentFixture{issue: gitlabreader.Issue{ProjectID: 12, IID: 1, Title: "Edit", URL: "https://example.test/g/p/-/issues/1"}}
	cfg := Config{Reader: f, Model: f, Writer: f, Origin: "https://example.test", Projects: map[string][]string{"p": {"12"}}}
	s := New(db, "ws", &cfg, 0)
	t.Cleanup(s.Close)
	scoped, err := s.authorized(ctx, "ws", "p")
	if err != nil {
		t.Fatal(err)
	}
	b, err := scoped.baseline(ctx, "p")
	if err != nil {
		t.Fatal(err)
	}
	report := Report{Issue: "12#1", URL: f.issue.URL, Verdict: "collision", Conflicts: []Conflict{{}}, SourceHash: hash(input(f.issue)), BaselineHash: hash(b)}
	return s, f, saveCommentReport(t, scoped, report)
}

func saveCommentReport(t *testing.T, s *Service, r Report) Report {
	t.Helper()
	r.ID = ""
	var started time.Time
	if err := s.db.QueryRow(`INSERT INTO gitlab_runs(workspace,project_id,scope,status)
 VALUES('ws','p',$1,'running') ON CONFLICT(workspace,project_id,scope) DO UPDATE SET status='running' RETURNING started_at`, s.scope("p")).Scan(&started); err != nil {
		t.Fatal(err)
	}
	if _, err := s.save(t.Context(), "p", r, started); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow("SELECT id FROM gitlab_reviews WHERE project_id='p' AND current").Scan(&r.ID); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestCommentRequiresCurrentConfirmedConflict(t *testing.T) {
	s, f, r := commentReview(t)
	ctx := t.Context()
	expect := func(ws, project, review, body string, confirmed bool, want string) {
		t.Helper()
		if got := s.Publish(ctx, ws, project, review, body, confirmed); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	expect("other", "p", r.ID, "Edited", true, "unavailable")
	expect("ws", "p", r.ID, "Edited", false, "invalid")
	expect("ws", "p", r.ID, "/close", true, "invalid")
	expect("ws", "p", "stale", "Edited", true, "conflict")
	f.revoked = true
	expect("ws", "p", r.ID, "Edited", true, "unavailable")
	f.revoked = false
	f.issue.Title = "Changed"
	expect("ws", "p", r.ID, "Edited", true, "conflict")
	f.issue.Title = "Edit"
	scoped, err := s.authorized(ctx, "ws", "p")
	if err != nil {
		t.Fatal(err)
	}
	r.BaselineHash = "outdated"
	next := saveCommentReport(t, scoped, r)
	expect("ws", "p", next.ID, "Edited", true, "conflict")
	expect("ws", "p", r.ID, "Edited", true, "conflict")
	r.Verdict, r.Conflicts = "compatible", nil
	b, err := scoped.baseline(ctx, "p")
	if err != nil {
		t.Fatal(err)
	}
	r.BaselineHash = hash(b)
	next = saveCommentReport(t, scoped, r)
	expect("ws", "p", next.ID, "Edited", true, "invalid")
	if len(f.calls) != 0 {
		t.Fatal("attempted an unauthorized write")
	}
}

func TestCommentUpdatesSameNoteAcrossReviews(t *testing.T) {
	s, f, r := commentReview(t)
	ctx := t.Context()
	if len(f.calls) != 0 {
		t.Fatal("automatic publish")
	}
	for range 2 {
		if got := s.Publish(ctx, "ws", "p", r.ID, "Edited", true); got != "ok" {
			t.Fatal(got)
		}
	}
	if len(f.calls) != 1 || f.calls[0] != 0 || !strings.HasPrefix(f.body, "Edited\n\n<!-- project-creator-gitlab:") {
		t.Fatal(f.calls, f.body)
	}
	f.issue.Notes = []gitlabreader.Note{{ID: 22, Body: f.body}}
	scoped, err := s.authorized(ctx, "ws", "p")
	if err != nil {
		t.Fatal(err)
	}
	r.Question = "Please advise"
	next := saveCommentReport(t, scoped, r)
	if err := scoped.loadComment(ctx, "p", &next); err != nil || next.CommentURL != r.URL+"#note_22" || next.CommentText != "Edited" {
		t.Fatal(next, err)
	}
	if got := s.Publish(ctx, "ws", "p", next.ID, "Revised", true); got != "ok" || len(f.calls) != 2 || f.calls[1] != 22 {
		t.Fatal(got, f.calls)
	}
}

func TestCommentLostCreationResponse(t *testing.T) {
	s, f, r := commentReview(t)
	ctx := t.Context()
	publish := func() string { return s.Publish(ctx, "ws", "p", r.ID, "Question", true) }
	f.failure = errors.New("private transport error")
	if got := publish(); got != "unavailable" {
		t.Fatal(got)
	}
	f.failure = nil
	f.hidden = true
	if got := publish(); got == "ok" || len(f.calls) != 1 {
		t.Fatal("duplicate after ambiguous response", got, f.calls)
	}
	f.hidden = false
	f.issue.Notes = []gitlabreader.Note{{ID: 22, Body: f.body}}
	if got := publish(); got != "ok" || len(f.calls) != 1 {
		t.Fatal("retry did not reconcile", got, f.calls)
	}
	s, err := s.authorized(ctx, "ws", "p")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.loadComment(ctx, "p", &r); err != nil || r.CommentText != "Question" {
		t.Fatal(r, err)
	}
}

func TestCommentDeniesMemberAndOtherProject(t *testing.T) {
	s, f, r := commentReview(t)
	ctx := t.Context()
	registerMembers(t, s.db)
	if _, err := s.db.Exec(`INSERT INTO projects VALUES('q','ws','Q','G','','now','now');
 INSERT INTO gitlab_sources(workspace,project_id,origin,source,name,url,grants)
 VALUES('ws','p','https://example.test','12','group','https://example.test/g/p','{"bob":"review"}')`); err != nil {
		t.Fatal(err)
	}
	s.cfg.Projects["q"] = []string{"12"}
	if got := s.Publish(memberContext(ctx, "bob"), "ws", "p", r.ID, "Edited", true); got != "unavailable" {
		t.Fatal(got)
	}
	if got := s.Publish(memberContext(ctx, "root"), "ws", "q", r.ID, "Edited", true); got != "conflict" {
		t.Fatal(got)
	}
	s.cfg.Writer = nil
	if got := s.Publish(memberContext(ctx, "root"), "ws", "p", r.ID, "Edited", true); got != "unavailable" {
		t.Fatal(got)
	}
	if len(f.calls) != 0 {
		t.Fatal(f.calls)
	}
}

func TestCommentConcurrentPublish(t *testing.T) {
	s, f, r := commentReview(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	publish := func() string { return s.Publish(ctx, "ws", "p", r.ID, "Question", true) }
	entered, release := make(chan struct{}), make(chan struct{})
	f.beforeWrite = func() {
		close(entered)
		select {
		case <-release:
		case <-ctx.Done():
		}
	}
	first := make(chan string, 1)
	go func() { first <- publish() }()
	select {
	case <-entered:
	case got := <-first:
		t.Fatal("did not reach writer", got)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	second := publish()
	close(release)
	if got := <-first; got != "ok" || second != "busy" || len(f.calls) != 1 {
		t.Fatal(got, second, f.calls)
	}
}

func TestCommentDefinitiveRejectionAllowsRetry(t *testing.T) {
	s, f, r := commentReview(t)
	ctx := t.Context()
	f.failure = gitlabreader.ErrPublishRejected
	if got := s.Publish(ctx, "ws", "p", r.ID, "Edited", true); got != "unavailable" {
		t.Fatal(got)
	}
	f.failure = nil
	if got := s.Publish(ctx, "ws", "p", r.ID, "Edited", true); got != "ok" || len(f.calls) != 2 || f.calls[1] != 0 {
		t.Fatal(got, f.calls)
	}
}

func TestCommentFilteringAcrossProjects(t *testing.T) {
	s, f, r := commentReview(t)
	ctx := t.Context()
	if _, err := s.db.Exec(`INSERT INTO projects VALUES('q','ws','Q','G','','now','now');
 INSERT INTO gitlab_comments(workspace,project_id,origin,issue,marker,note_id)
 VALUES('ws','q','https://example.test','12#1','foreign',33),
 ('ws','q','https://different.test','12#1','other-origin',44),
 ('ws','q','https://example.test','12#2','other-issue',55)`); err != nil {
		t.Fatal(err)
	}
	f.issue.Notes = []gitlabreader.Note{{ID: 33}, {ID: 44}, {ID: 55}}
	got, err := s.filterComments(ctx, f.issue)
	if err != nil || len(got.Notes) != 2 || got.Notes[0].ID != 44 || got.Notes[1].ID != 55 || f.issue.Notes[0].ID != 33 {
		t.Fatal(got, err)
	}
	if err = s.loadComment(ctx, "p", &r); err != nil || r.CommentURL != "" {
		t.Fatal("cross-project comment leak", r, err)
	}
}

func (f *commentFixture) SafeNoteBody(body string) bool {
	return !strings.Contains(body, "secret-fixture")
}

func TestCommentDeniesEchoedCredential(t *testing.T) {
	s, f, r := commentReview(t)
	if got := s.Publish(t.Context(), "ws", "p", r.ID, "Do not share secret-fixture", true); got != "invalid" || len(f.calls) > 0 {
		t.Fatal(got, f.calls)
	}
}

func TestCommentMemberCannotReadStoredBody(t *testing.T) {
	s, _, r := commentReview(t)
	ctx := t.Context()
	if got := s.Publish(ctx, "ws", "p", r.ID, "Edited", true); got != "ok" {
		t.Fatal(got)
	}
	registerMembers(t, s.db)
	if _, err := s.db.Exec(`INSERT INTO gitlab_sources(workspace,project_id,origin,source,name,url,grants)
 VALUES('ws','p','https://example.test','12','group','https://example.test/g/p','{"bob":"read"}')`); err != nil {
		t.Fatal(err)
	}
	page, err := s.List(memberContext(ctx, "bob"), "ws", "p", 10, nil, "")
	if err != nil || len(page.Items) != 1 || page.Items[0].CommentText != "" || page.Items[0].CommentURL != r.URL+"#note_22" {
		t.Fatal(page, err)
	}
}

func TestCommentRechecksSourceAfterNetworkRead(t *testing.T) {
	s, f, r := commentReview(t)
	f.afterRead = func() {
		if _, err := s.db.Exec(`INSERT INTO gitlab_sources(workspace,project_id,origin,source,name,url,enabled)
 VALUES('ws','p','https://example.test','12','group','https://example.test/g/p',false)`); err != nil {
			t.Fatal(err)
		}
	}
	if got := s.Publish(t.Context(), "ws", "p", r.ID, "Edited", true); got != "unavailable" || len(f.calls) > 0 {
		t.Fatal(got, f.calls)
	}
}

func TestPublicationAndScanExcludeEachOther(t *testing.T) {
	s, f, r := commentReview(t)
	ctx := t.Context()
	s.running["p"] = true
	if got := s.Publish(ctx, "ws", "p", r.ID, "Question", true); got != "busy" || len(f.calls) != 0 {
		t.Fatal("publication during scan", got)
	}
	delete(s.running, "p")
	f.beforeWrite = func() {
		if got := s.Run(ctx, "ws", "p", "12#1"); got != "busy" {
			t.Error("scan during publication", got)
		}
	}
	if got := s.Publish(ctx, "ws", "p", r.ID, "Question", true); got != "ok" || len(f.calls) != 1 {
		t.Fatal("publication after scan", got)
	}
}
