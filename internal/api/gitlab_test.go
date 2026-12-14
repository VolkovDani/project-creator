package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/VolkovDani/project-creator/internal/analysis"
	"github.com/VolkovDani/project-creator/internal/gitlabreader"
	"github.com/VolkovDani/project-creator/internal/gitlabreview"
	"github.com/VolkovDani/project-creator/internal/projectaccess"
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

func TestGitLabReviewControlsDisabled(t *testing.T) {
	s, err := New(testDatabase(t), map[string]string{"token-a": "a"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, query := range []string{
		`{gitLabReviews(projectId:"p",search:"xx",filter:"collision"){admin bindings{source grants{user}} items{commentUrl canDecide}}}`,
		`{gitLabIssues(projectId:"p"){warning items{issue}}}`,
		`mutation{changeGitLabSource(projectId:"p",source:"12",action:"add"){status}}`,
		`mutation{publishGitLabComment(projectId:"p",reviewId:"1",text:"test",confirmed:true){status}}`,
		`mutation{startGitLabReview(projectId:"p",selection:{issues:["12#1"]}){status}}`,
	} {
		out := summaryRequest(t, s, "token-a", query)
		if out["errors"] != nil || (strings.HasPrefix(query, "mutation") && !strings.Contains(fmt.Sprint(out), "unavailable")) {
			t.Fatal(out)
		}
	}
}

func TestGitLabVerifiedUser(t *testing.T) {
	g := &gitLabFixture{}
	secret := strings.Repeat("a", 32)
	policy, err := projectaccess.ParseConfig("gateway", "alice", "", "", secret)
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{ProjectAccess: policy, InstallationOwnerWorkspace: "a", DefaultAnalysisThreshold: 0.7, GitLab: &gitlabreview.Config{Origin: "https://git.example", Reader: g, Model: g, Projects: map[string][]string{"p": {"123"}}}}
	s, err := NewConfigured(testDatabase(t), map[string]string{"token-a": "a"}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err = s.db.Exec(`INSERT INTO projects VALUES('p','a','P','G','','now','now');
 INSERT INTO access_users(workspace,login) VALUES ('a','bob');
 INSERT INTO project_members VALUES ('a','p','bob','editor')`); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		login, proof string
		allowed      bool
	}{
		{"alice", secret, true}, {"alice", "fake", false}, {"", "", false}, {"other", secret, false}, {"bob", secret, false}, {"alice,bob", secret, false},
	} {
		req := httptest.NewRequest("POST", "/graphql", strings.NewReader(`{"query":"{ gitLabReviews(projectId: \"p\"){admin sources} }"}`))
		req.Header.Set("Authorization", "Bearer token-a")
		req.Header.Set("X-User-ID", test.login)
		req.Header.Set("X-Gateway-Secret", test.proof)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if strings.Contains(w.Body.String(), `"admin":true`) != test.allowed || strings.Contains(w.Body.String(), "123") != test.allowed {
			t.Fatal("principal", test.login, w.Body.String())
		}
	}
}

type managedGitLab struct {
	gitLabFixture
	writes []int64
}

func (g *managedGitLab) Resolve(_ context.Context, ref string) (gitlabreader.Source, error) {
	if ref != "https://git.example/shop/cart" && ref != "123" {
		return gitlabreader.Source{}, errors.New("bad source")
	}
	return gitlabreader.Source{ID: "123", Name: "shop/cart", URL: "https://git.example/shop/cart"}, nil
}
func (g *managedGitLab) Browse(ctx context.Context, source string, visit func(gitlabreader.Issue) error) error {
	return g.List(ctx, source, visit)
}
func (g *managedGitLab) Publish(_ context.Context, project, iid, note int64, body string) (int64, error) {
	if project != 123 || iid != 5 || (note != 0 && note != 71) {
		return 0, errors.New("wrong note")
	}
	g.writes = append(g.writes, note)
	g.issue.Notes = append(g.issue.Notes[:1], gitlabreader.Note{ID: 71, Body: body, URL: g.issue.URL + "#note_71"})
	return 71, nil
}
func (g *managedGitLab) FindPublished(context.Context, int64, int64, string) (int64, error) {
	return 0, errors.New("unexpected recovery")
}

func TestGitLabManagedWorkflow(t *testing.T) {
	gateway, err := projectaccess.ParseConfig("gateway", "operator", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	g := &managedGitLab{}
	g.issue = gitlabreader.Issue{ProjectID: 123, IID: 5, Title: "Guests edit", URL: "https://git.example/shop/cart/-/issues/5", Notes: []gitlabreader.Note{{ID: 9, Body: "Notify and Log"}}}
	cfg := Config{InstallationOwnerWorkspace: "a", ProjectAccess: gateway, DefaultAnalysisThreshold: 0.7, GitLab: &gitlabreview.Config{Origin: "https://git.example", Reader: g, Model: g, Writer: g}}
	s, err := NewConfigured(testDatabase(t), map[string]string{"token-a": "a"}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err = s.db.Exec(`INSERT INTO projects VALUES('p','a','P','G','','now','now');
 INSERT INTO access_users(workspace,login) VALUES ('a','lead'),('a','editor');
 INSERT INTO project_members VALUES('a','p','lead','admin'),('a','p','editor','editor');
 INSERT INTO requirements VALUES('r','a','p','Guests cannot edit',1,'now','now');
 INSERT INTO requirement_classifications(requirement_id,workspace,project_id,revision,text_version,semantic_type,representation_type,status,source,rules_version)
 VALUES('r','a','p',1,1,'business_rule','statement','confirmed','user','v1');
 INSERT INTO requirement_effective_revisions VALUES('a','p','r',1,1,1);
 UPDATE requirements SET identifier='ACCESS-1' WHERE id='r';`); err != nil {
		t.Fatal(err)
	}
	call := func(who, query string, vars map[string]any) map[string]any {
		t.Helper()
		w := projectAccessRequest(s, "token-a", query, vars, who)
		var response struct {
			Data   map[string]map[string]any
			Errors []any
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || len(response.Errors) > 0 || len(response.Data) != 1 {
			t.Fatalf("%s: %d %s", who, w.Code, w.Body)
		}
		for _, field := range response.Data {
			return field
		}
		return nil
	}
	const add = `mutation {changeGitLabSource(projectId:"p",action:"add",source:"https://git.example/shop/cart"){status}}`
	const grant = `mutation($access:String!){changeGitLabSource(projectId:"p",action:"grant",source:"123",user:"editor",access:$access){status}}`
	const picker = `{gitLabIssues(projectId:"p",search:"#5"){items{issue title url}}}`
	const selected = `mutation StartGitLabReview($projectId:ID!, $issue:String, $issues: [String!]!) {startGitLabReview(projectId:$projectId, issue:$issue, selection:{issues:$issues}){status}}`
	const reports = `{gitLabReviews(projectId:"p",filter:"collision",search:"guests"){admin status checked canPublish bindings{source access} items{id commentUrl commentText canDecide}}}`
	const publish = `mutation($id:ID!,$text:String!,$confirm:Boolean!){publishGitLabComment(projectId:"p",reviewId:$id,text:$text,confirmed:$confirm){status}}`
	if call("lead", add, nil)["status"] != "unavailable" || call("operator", add, nil)["status"] != "ok" {
		t.Fatal("host permission")
	}
	if len(call("editor", picker, nil)["items"].([]any)) != 0 {
		t.Fatal("editor saw a private source")
	}
	if call("lead", grant, map[string]any{"access": "review"})["status"] != "ok" || len(call("editor", picker, nil)["items"].([]any)) != 1 {
		t.Fatal("grant")
	}
	run := func() string {
		t.Helper()
		if got := call("lead", selected, map[string]any{"projectId": "p", "issues": []string{"123#5", "123#5"}}); got["status"] != "started" {
			t.Fatal(got)
		}
		for range 200 {
			page := call("lead", reports, nil)
			if page["status"] == "running" {
				time.Sleep(time.Millisecond * 10)
				continue
			}
			items := page["items"].([]any)
			if page["checked"] != float64(1) || len(items) != 1 || page["canPublish"] != true {
				t.Fatal(page)
			}
			return items[0].(map[string]any)["id"].(string)
		}
		t.Fatal("run timed out")
		return ""
	}
	id := run()
	vars := map[string]any{"id": id, "text": "Confirm change?", "confirm": false}
	if call("lead", publish, vars)["status"] != "invalid" || len(g.writes) != 0 {
		t.Fatal("unconfirmed publication")
	}
	vars["confirm"] = true
	if w := projectAccessRequest(s, "token-a", publish, vars, "editor"); w.Code != 403 {
		t.Fatalf("editor publication status %d: %s", w.Code, w.Body)
	}
	for range 2 {
		if call("lead", publish, vars)["status"] != "ok" {
			t.Fatal("publication")
		}
	}
	if run() != id || g.calls.Load() != 1 || len(g.writes) != 1 {
		t.Fatal("own comment became evidence or duplicate")
	}
	g.issue.Description = "New instructions"
	vars["id"] = run()
	vars["text"] = "Please clarify the new instructions."
	if call("lead", publish, vars)["status"] != "ok" || len(g.writes) != 2 || g.writes[1] != 71 {
		t.Fatal("lost comment association")
	}
	editor := call("editor", reports, nil)
	item := editor["items"].([]any)[0].(map[string]any)
	if editor["admin"] != false || item["canDecide"] != true || item["commentText"] != "" || !strings.HasSuffix(item["commentUrl"].(string), "#note_71") {
		t.Fatal(editor)
	}
	if call("lead", grant, map[string]any{"access": "none"})["status"] != "ok" || len(call("editor", reports, nil)["items"].([]any)) != 0 {
		t.Fatal("revocation")
	}
}
