package gitlabreview

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/VolkovDani/project-creator/internal/gitlabreader"
	"github.com/VolkovDani/project-creator/internal/projectaccess"
)

type directoryFixture struct {
	fake
	paths  []string
	onRead func()
}

func (f *directoryFixture) Resolve(_ context.Context, ref string) (gitlabreader.Source, error) {
	if ref != "12" && ref != "epic:1:2" && ref != "13" {
		return gitlabreader.Source{}, errors.New("blocked")
	}
	return gitlabreader.Source{ID: ref, Name: "test " + ref, URL: "https://example.test/shop/checkout"}, nil
}
func (f *directoryFixture) Browse(ctx context.Context, s string, visit func(gitlabreader.Issue) error) error {
	if f.onRead != nil {
		f.onRead()
	}
	f.paths = append(f.paths, s)
	n := int64(12)
	if s == "13" {
		n = 13
	}
	return visit(gitlabreader.Issue{ProjectID: n, IID: 1, Title: "Grant access"})
}
func (f *directoryFixture) Get(ctx context.Context, s string, p, iid int64) (gitlabreader.Issue, error) {
	if (s == "13") != (p == 13) || iid != 1 {
		return gitlabreader.Issue{}, errors.New("no issue")
	}
	if f.onRead != nil {
		f.onRead()
	}
	return f.fake.Get(ctx, s, p, iid)
}
func (f *directoryFixture) List(ctx context.Context, s string, visit func(gitlabreader.Issue) error) error {
	return f.Browse(ctx, s, visit)
}

func TestSourcePermissions(t *testing.T) {
	db := reviewDB(t)
	f := &directoryFixture{}
	cfg := Config{Origin: "https://example.test", Reader: f, Model: f, At: "00:00"}
	s := New(db, "ws", &cfg, 0)
	ctx := t.Context()
	registerMembers(t, db)
	admin := memberContext(ctx, "root")
	bob := memberContext(ctx, "bob")
	if s.ChangeSource(memberContext(ctx, "outsider"), "ws", "p", "12", "add", "", "") != "unavailable" || s.ChangeSource(bob, "ws", "p", "12", "add", "", "") != "unavailable" {
		t.Fatal("missing or unprivileged user can change sources")
	}
	for _, ref := range []string{"12", "epic:1:2", "13"} {
		if status := s.ChangeSource(admin, "ws", "p", ref, "add", "", ""); status != "ok" {
			t.Fatalf("attach %s: %s", ref, status)
		}
	}
	if s.ChangeSource(admin, "ws", "p", "12", "grant", "bob", "read") != "ok" {
		t.Fatal("grant")
	}
	s.Close()
	s = New(db, "ws", &cfg, 0)
	defer s.Close()
	pg, err := s.Browse(admin, "ws", "p", "", "", 1, "")
	if err != nil || len(pg.Items) != 1 || !pg.More {
		t.Fatal(pg, err)
	}
	next, err := s.Browse(admin, "ws", "p", "", "", 1, pg.Items[0].Key)
	if err != nil || len(next.Items) != 1 || pg.Items[0].Key == next.Items[0].Key || next.More {
		t.Fatal("deduplication", next, err)
	}
	f.paths = nil
	pg, err = s.Browse(bob, "ws", "p", "", "grant", 10, "")
	if err != nil || len(pg.Items) != 1 || len(f.paths) != 1 || f.paths[0] != "12" {
		t.Fatal("unauthorized browse", pg, f.paths, err)
	}
	if s.Run(bob, "ws", "p", "") != "unavailable" {
		t.Fatal("member scan")
	}
	s.tick(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	s.wg.Wait()
	page, err := s.List(bob, "ws", "p", 10, nil, "")
	if err != nil || len(page.Items) != 1 || page.Items[0].CanDecide || len(page.Sources) != 1 || page.Checked != 0 || page.More || page.Warning != "" {
		t.Fatal(page, err)
	}
	d := Decision{ReviewID: page.Items[0].ID, ProposalID: page.Items[0].Proposals[0].ID, Action: "reject"}
	if status, _, _ := s.Decide(bob, "ws", "p", d); status != "unavailable" {
		t.Fatal(status)
	}
	if s.ChangeSource(admin, "ws", "p", "12", "grant", "bob", "review") != "ok" {
		t.Fatal("update grant")
	}
	if status, _, _ := s.Decide(bob, "ws", "p", d); status != "ok" {
		t.Fatal(status)
	}
	if s.ChangeSource(admin, "ws", "p", "12", "remove", "", "") != "ok" {
		t.Fatal("remove")
	}
	page, err = s.List(bob, "ws", "p", 10, nil, "")
	if err != nil || page.Configured || len(page.Items) != 0 {
		t.Fatal("leaked old report", page, err)
	}
	if s.ChangeSource(admin, "ws", "p", "12", "add", "", "") != "ok" {
		t.Fatal("re-add")
	}
	page, err = s.List(bob, "ws", "p", 10, nil, "")
	if err != nil || page.Configured {
		t.Fatal("restored old grants", page, err)
	}
}

func registerMembers(t *testing.T, db *sql.DB) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO access_users(workspace,login) VALUES ('ws','root'),('ws','bob'),('ws','alice'),('ws','lead');
 INSERT INTO project_members VALUES ('ws','p','bob','editor'),('ws','p','alice','viewer'),('ws','p','lead','admin')`); err != nil {
		t.Fatal(err)
	}
}

func memberContext(ctx context.Context, login string) context.Context {
	return projectaccess.WithPrincipal(ctx, projectaccess.Principal{Login: login, Admins: []string{"root"}})
}

func TestOnlySystemAdministratorCanExpandTokenScope(t *testing.T) {
	db := reviewDB(t)
	registerMembers(t, db)
	f := &directoryFixture{}
	s := New(db, "ws", &Config{Reader: f, Model: f, Origin: "https://example.test", Projects: map[string][]string{"p": {"12"}}}, 0)
	defer s.Close()
	lead := memberContext(t.Context(), "lead")
	if got := s.ChangeSource(lead, "ws", "p", "13", "add", "", ""); got != "unavailable" {
		t.Fatal("project admin granted new source", got)
	}
	if got := s.ChangeSource(lead, "ws", "p", "12", "grant", "alice", "review"); got != "invalid" {
		t.Fatal("viewer upgraded to reviewer", got)
	}
	if got := s.ChangeSource(lead, "ws", "p", "12", "grant", "alice", "read"); got != "ok" {
		t.Fatal(got)
	}
	if _, err := db.Exec(`DELETE FROM project_members WHERE login='alice'; INSERT INTO project_members VALUES('ws','p','alice','viewer')`); err != nil {
		t.Fatal(err)
	}
	page, err := s.List(memberContext(t.Context(), "alice"), "ws", "p", 1, nil, "")
	if err != nil || page.Configured {
		t.Fatal("old grant survived removal", page, err)
	}
}

func TestRevokedDuringRead(t *testing.T) {
	db := reviewDB(t)
	registerMembers(t, db)
	f := &directoryFixture{}
	s := New(db, "ws", &Config{Reader: f, Model: f, Origin: "https://example.test", Projects: map[string][]string{"p": {"12"}}}, 0)
	defer s.Close()
	ctx := t.Context()
	lead := memberContext(ctx, "lead")
	bob := memberContext(ctx, "bob")
	grant := func(level string) {
		t.Helper()
		if got := s.ChangeSource(lead, "ws", "p", "12", "grant", "bob", level); got != "ok" {
			t.Fatalf("grant %q: %s", level, got)
		}
	}
	grant("review")
	if got := s.RunSelected(lead, "ws", "p", []string{"12#1", "12#1"}); got != "started" {
		t.Fatal(got)
	}
	s.wg.Wait()
	page, err := s.Search(lead, "ws", "p", 10, nil, "", "Grant", "proposal")
	if err != nil || len(page.Items) != 1 || page.Checked != 1 || page.Created != 1 {
		t.Fatal(page, err)
	}
	item := page.Items[0]
	if _, e := db.Exec(`UPDATE project_members SET role='viewer' WHERE login='bob'`); e != nil {
		t.Fatal(e)
	}
	page, err = s.List(lead, "ws", "p", 10, nil, "")
	if err != nil || len(page.Bindings) != 1 || page.Bindings[0].Grants["bob"] != "read" {
		t.Fatal("effective viewer grant", page.Bindings, err)
	}
	if _, e := db.Exec(`UPDATE project_members SET role='editor' WHERE login='bob'`); e != nil {
		t.Fatal(e)
	}
	grant("review")
	f.onRead = func() {
		if s.ChangeSource(lead, "ws", "p", "12", "grant", "bob", "none") != "ok" {
			t.Error("could not revoke")
		}
	}
	page, err = s.List(bob, "ws", "p", 10, nil, "")
	if len(page.Items) != 0 {
		t.Fatal("source revoked during report verification", err)
	}
	grant("review")
	if status, _, _ := s.Decide(bob, "ws", "p", Decision{ReviewID: item.ID, ProposalID: item.Proposals[0].ID, Action: "reject"}); status != "unavailable" {
		t.Fatal("decision with revoked source", status)
	}
	grant("read")
	pg, err := s.Browse(bob, "ws", "p", "", "", 10, "")
	if len(pg.Items) > 0 {
		t.Fatal("revoked search", pg, err)
	}
}

func TestCanRevokeAccessDuringNightlyScan(t *testing.T) {
	db := reviewDB(t)
	registerMembers(t, db)
	f := &directoryFixture{}
	s := New(db, "ws", &Config{Reader: f, Model: f, At: "00:00", Origin: "https://example.test", Projects: map[string][]string{"p": {"12"}}}, 0)
	defer s.Close()
	lead := memberContext(t.Context(), "lead")
	if got := s.ChangeSource(lead, "ws", "p", "12", "grant", "bob", "review"); got != "ok" {
		t.Fatal(got)
	}
	f.onRead = func() {
		if got := s.ChangeSource(lead, "ws", "p", "12", "grant", "bob", "none"); got != "ok" {
			t.Errorf("revocation blocked during scan: %s", got)
		}
	}
	s.tick(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	s.wg.Wait()
	f.onRead = nil
	page, err := s.List(memberContext(t.Context(), "bob"), "ws", "p", 10, nil, "")
	if err != nil || len(f.paths) != 1 || page.Configured || len(page.Items) != 0 {
		t.Fatal("revoked source still available", err)
	}
}
