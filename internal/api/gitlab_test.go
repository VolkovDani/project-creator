package api

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/VolkovDani/project-creator/internal/analysis"
	"github.com/VolkovDani/project-creator/internal/gitlabreader"
	"github.com/VolkovDani/project-creator/internal/gitlabreview"
)

func TestGitLabDisabled(t *testing.T) {
	s, err := New(testDatabase(t), map[string]string{"token-a": "a"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	out := summaryRequest(t, s, "token-a", `{gitLabReviews(projectId:"p"){configured warning items{id}}}`)
	if out["errors"] != nil || out["data"].(map[string]any)["gitLabReviews"].(map[string]any)["configured"] != false {
		t.Fatal(out)
	}
}

type gitLabFixture struct {
	issue   gitlabreader.Issue
	revoked atomic.Bool
	calls   atomic.Int32
}

func (g *gitLabFixture) List(ctx context.Context, source string, visit func(gitlabreader.Issue) error) error {
	if g.revoked.Load() {
		return errors.New("secret")
	}
	return visit(g.issue)
}
func (g *gitLabFixture) Get(ctx context.Context, source string, projectID, iid int64) (gitlabreader.Issue, error) {
	if g.revoked.Load() || projectID != 123 || iid != 5 {
		return gitlabreader.Issue{}, errors.New("secret")
	}
	return g.issue, nil
}
func (*gitLabFixture) GitLabProfile() string { return "local-model" }
func (g *gitLabFixture) AnalyzeGitLab(_ context.Context, in analysis.GitLabInput) (analysis.GitLabResult, error) {
	g.calls.Add(1)
	if len(in.Requirements) != 1 || in.Requirements[0].Text != "Guests cannot edit" || in.Requirements[0].Version != 1 || in.Identifiers["r"] != "ACCESS-1" {
		return analysis.GitLabResult{}, errors.New("wrong scope")
	}
	return analysis.GitLabResult{
		Conflicts: []analysis.GitLabConflict{{RequirementID: "r", RequirementQuote: "cannot edit", Explanation: "Guest rights", Quote: "Guests edit"}},
		Proposals: []analysis.GitLabProposal{{Text: "Notify editors", Quote: "Notify", NoteID: 9}, {Text: "Log changes", Quote: "Log", NoteID: 9}},
	}, nil
}

func TestGitLabNightlyWorkflow(t *testing.T) {
	dsn := testDatabase(t)
	g := &gitLabFixture{issue: gitlabreader.Issue{ProjectID: 123, IID: 5, Title: "Guests edit", URL: "https://git.example/group/app/-/issues/5", Notes: []gitlabreader.Note{{ID: 9, Body: "Notify and Log", URL: "https://git.example/group/app/-/issues/5#note_9"}}}}
	cfg := Config{InstallationOwnerWorkspace: "a", DefaultAnalysisThreshold: 0.7, GitLab: &gitlabreview.Config{Origin: "https://git.example", Reader: g, Model: g, Projects: map[string][]string{"p": {"123", "epic:1:2"}}}}
	s, err := NewConfigured(dsn, map[string]string{"token-a": "a", "token-b": "b"}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, err = s.db.Exec(`INSERT INTO projects VALUES('p','a','P','G','','now','now'),('q','b','B','G','','now','now');
 INSERT INTO requirements VALUES('r','a','p','Guests cannot edit',1,'now','now'),('foreign','b','q','Private',1,'now','now'),('draft','a','p','Draft',1,'now','now');
 INSERT INTO requirement_classifications(requirement_id,workspace,project_id,revision,text_version,semantic_type,representation_type,status,source,rules_version)
 VALUES('r','a','p',1,1,'business_rule','statement','confirmed','user','v1');
 INSERT INTO requirement_effective_revisions VALUES('a','p','r',1,1,1);
 UPDATE requirements SET text='Unconfirmed edit',version=2,identifier='ACCESS-1' WHERE id='r';`)
	if err != nil {
		t.Fatal(err)
	}
	request := func(token, query, key string) map[string]any {
		t.Helper()
		out := summaryRequest(t, s, token, query)
		if out["errors"] != nil {
			t.Fatal(out)
		}
		return out["data"].(map[string]any)[key].(map[string]any)
	}
	const list = `{gitLabReviews(projectId:"p"){configured status warning failed checked created items{id issue verdict conflicts{requirementId version identifier} proposals{id status text url requirementId}}}}`
	const start = `mutation {startGitLabReview(projectId:"p"){status}}`
	if request("token-b", list, "gitLabReviews")["configured"] != false || request("token-b", start, "startGitLabReview")["status"] != "unavailable" {
		t.Fatal("cross-workspace access")
	}
	run := func(created float64) map[string]any {
		t.Helper()
		if request("token-a", start, "startGitLabReview")["status"] != "started" {
			t.Fatal("failed to start")
		}
		for range 200 {
			page := request("token-a", list, "gitLabReviews")
			if page["status"] == "running" {
				time.Sleep(time.Millisecond * 10)
				continue
			}
			if page["status"] != "completed" || page["created"] != created || page["checked"] != float64(1) || len(page["items"].([]any)) != 1 {
				t.Fatal(page)
			}
			return page["items"].([]any)[0].(map[string]any)
		}
		t.Fatal("run timed out")
		return nil
	}
	item := run(2)
	if item["issue"] != "123#5" || item["verdict"] != "collision" || len(item["conflicts"].([]any)) != 1 {
		t.Fatal(item)
	}
	props := item["proposals"].([]any)
	if len(props) != 2 || !strings.HasSuffix(props[0].(map[string]any)["url"].(string), "#note_9") {
		t.Fatal(props)
	}
	decide := func(i int, action, extra string) any {
		return request("token-a", fmt.Sprintf(`mutation {decideGitLabProposal(input:{projectId:"p" reviewId:%q proposalId:%q decision:%q %s}){status}}`, item["id"], props[i].(map[string]any)["id"], action, extra), "decideGitLabProposal")["status"]
	}
	if decide(0, "link", `requirementId:"foreign"`) == "ok" || decide(0, "accept", `text:"Edited"`) != "ok" || decide(0, "accept", `text:"Again"`) != "conflict" || decide(1, "reject", "") != "ok" {
		t.Fatal("decision failure")
	}
	next := run(0)
	if next["id"] != item["id"] || g.calls.Load() != 1 || next["proposals"].([]any)[0].(map[string]any)["text"] != "Edited" {
		t.Fatal(next, g.calls.Load())
	}
	if !regexp.MustCompile(`^[a-f0-9]{32}$`).MatchString(next["proposals"].([]any)[0].(map[string]any)["requirementId"].(string)) {
		t.Error("wrong requirement ID format")
	}
	var count int
	if err = s.db.QueryRow("SELECT count(*) FROM requirements WHERE project_id='p'").Scan(&count); err != nil || count != 3 {
		t.Fatal(err, count)
	}
	g.issue.Notes[0].Body = "Notify and Log changes"
	if got := request("token-a", list, "gitLabReviews"); got["warning"] != "outdated" || len(got["items"].([]any)) != 0 {
		t.Fatal(got)
	}
	changed := run(0)
	if changed["id"] == item["id"] || g.calls.Load() != 2 || changed["proposals"].([]any)[1].(map[string]any)["status"] != "rejected" {
		t.Fatal(changed)
	}
	if _, err = s.db.Exec("UPDATE requirements SET archived_at='later' WHERE id='r'"); err != nil {
		t.Fatal(err)
	}
	if got := request("token-a", list, "gitLabReviews"); got["warning"] != "outdated" || len(got["items"].([]any)) != 0 {
		t.Fatal(got)
	}
	if _, err = s.db.Exec("UPDATE requirements SET archived_at=NULL WHERE id='r'"); err != nil {
		t.Fatal(err)
	}
	g.revoked.Store(true)
	if out := request("token-a", list, "gitLabReviews"); len(out["items"].([]any)) != 0 || out["warning"] != "outdated" {
		t.Fatal("revoked source leaked", out)
	}
}
