package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/VolkovDani/project-creator/contracts"
	"github.com/VolkovDani/project-creator/internal/projectaccess"
)

func TestTrustedUserProjectAccess(t *testing.T) {
	policy, err := projectaccess.ParseConfig("gateway", "operator,second", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewConfigured(testDatabase(t), map[string]string{"token-a": "a", "token-b": "b"}, Config{
		ProjectAccess: policy, InstallationOwnerWorkspace: "a",
		DefaultAnalysisThreshold: contracts.AnalysisConstraints().DefaultThreshold,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.db.Exec(`
		INSERT INTO projects VALUES
		('p1','a','private one','G','','2026-01-01','2026-01-01'),
		('p2','a','visible two','G','','2026-01-02','2026-01-02'),
		('p3','a','private three','G','','2026-01-03','2026-01-03'),
		('p4','a','visible four','G','','2026-01-04','2026-01-04'),
		('foreign','b','foreign project','G','','2026-01-05','2026-01-05');
		INSERT INTO access_users(workspace,login) VALUES ('a','alice'),('a','bob');
 INSERT INTO project_members VALUES ('a','p2','alice','viewer'),('a','p4','alice','viewer'),('a','p1','bob','editor');
 INSERT INTO requirements VALUES ('r1','a','p1','private source',1,'now','now');`); err != nil {
		t.Fatal(err)
	}
	request := func(token, query string, variables map[string]any, ids ...string) *httptest.ResponseRecorder {
		t.Helper()
		return projectAccessRequest(s, token, query, variables, ids...)
	}
	for _, check := range []struct {
		name   string
		token  string
		ids    []string
		status int
	}{
		{"missing", "token-a", nil, http.StatusUnauthorized},
		{"new", "token-a", []string{"unknown"}, http.StatusOK},
		{"ambiguous", "token-a", []string{"alice", "operator"}, http.StatusUnauthorized},
		{"other workspace", "token-b", []string{"alice"}, http.StatusOK},
		{"header alone", "", []string{"operator"}, http.StatusUnauthorized},
	} {
		t.Run(check.name, func(t *testing.T) {
			got := request(check.token, "{projects(limit:1,offset:0){id}}", nil, check.ids...)
			if got.Code != check.status {
				t.Fatalf("got %d %s", got.Code, got.Body)
			}
		})
	}
	list := request("token-a", "{projects(limit:1,offset:1){id}}", nil, "alice")
	if list.Code != 200 || !strings.Contains(list.Body.String(), `"id":"p4"`) {
		t.Fatalf("authorized offset: %d %s", list.Code, list.Body)
	}
	first := request("token-a", "{projectsConnection(first:1){totalCount edges{node{id}} pageInfo{endCursor hasNextPage}}}", nil, "alice")
	var page struct {
		Data struct {
			ProjectsConnection struct {
				TotalCount int
				PageInfo   struct {
					EndCursor   string
					HasNextPage bool
				}
				Edges []struct{ Node struct{ ID string } }
			}
		}
	}
	if err := json.Unmarshal(first.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode first page: %v: %s", err, first.Body)
	}
	connection := page.Data.ProjectsConnection
	if connection.TotalCount != 2 || !connection.PageInfo.HasNextPage || len(connection.Edges) != 1 || connection.Edges[0].Node.ID != "p2" {
		t.Fatalf("authorized first page: %s", first.Body)
	}
	nextQuery := "query($after: String!) {projectsConnection(first:1,after:$after){totalCount edges{node{id}} pageInfo{hasNextPage}}}"
	cursor := map[string]any{"after": connection.PageInfo.EndCursor}
	next := request("token-a", nextQuery, cursor, "alice")
	if !strings.Contains(next.Body.String(), `"id":"p4"`) || !strings.Contains(next.Body.String(), `"hasNextPage":false`) {
		t.Fatalf("authorized next page: %s", next.Body)
	}
	reuse := request("token-a", nextQuery, cursor, "bob")
	if !strings.Contains(reuse.Body.String(), "invalid pagination cursor") {
		t.Fatalf("accepted another user's cursor: %s", reuse.Body)
	}
	empty := request("token-a", "{projectsConnection{totalCount edges{node{id}}}}", nil, "empty")
	if !strings.Contains(empty.Body.String(), `"totalCount":0`) {
		t.Fatalf("user without grants: %s", empty.Body)
	}
	deny := []struct {
		query string
		vars  map[string]any
	}{
		{`{ private:project(id:"p1"){name} }`, nil},
		{`query($id:ID!){ ...Fields } fragment Fields on Query { requirements(projectId:$id,limit:10,offset:0){text} }`, map[string]any{"id": "p1"}},
		{`query($id:ID = "p1"){ ... on Query { requirementsConnection(projectId:$id){totalCount} } }`, nil},
		{`{ searchRequirements(projectId:"p1",text:"private",limit:1){sourceText} }`, nil},
		{`mutation {createProject(input:{name:"forbidden",goal:"G",description:""}){project{id}}}`, nil},
		{`mutation {createRequirement(input:{projectId:"p2",text:"forbidden"}){requirement{id}}}`, nil},
	}
	for _, check := range deny {
		got := request("token-a", check.query, check.vars, "alice")
		if got.Code != http.StatusForbidden || got.Header().Get("X-Project-Creator-Access-Denied") != "project" {
			t.Errorf("expected 403 for %s: %d %s", check.query, got.Code, got.Body)
		}
	}
	allowedQuery := `query($id:ID="p2"){ ... on Query {project(id:$id){name} chatModelLimits(projectId:$id){canEdit} } }`
	allowed := request("token-a", allowedQuery, nil, "alice")
	if !strings.Contains(allowed.Body.String(), "visible two") || !strings.Contains(allowed.Body.String(), `"canEdit":false`) {
		t.Fatalf("reader details: %d %s", allowed.Code, allowed.Body)
	}
	override := request("token-a", allowedQuery, map[string]any{"id": "p1"}, "alice")
	if override.Code != http.StatusForbidden {
		t.Fatalf("variable override bypassed access: %d %s", override.Code, override.Body)
	}
	crossWorkspace := request("token-a", `{project(id:"foreign"){name}}`, nil, "alice")
	if crossWorkspace.Code != 403 {
		t.Fatalf("cross-workspace project: %d %s", crossWorkspace.Code, crossWorkspace.Body)
	}
	edit := `mutation($i: CreateRequirementInput!) {createRequirement(input:$i){requirement{id}}}`
	vars := map[string]any{"i": map[string]any{"projectId": "p1", "text": "A valid requirement"}}
	if got := request("token-a", edit, vars, "ALICE"); got.Code != 403 {
		t.Fatalf("cross-project edit %d %s", got.Code, got.Body)
	}
	if got := request("token-a", edit, vars, "BOB"); got.Code != 200 || !strings.Contains(got.Body.String(), `"id":`) {
		t.Fatalf("editor %d %s", got.Code, got.Body)
	}
	if got := request("token-a", `mutation{archiveProject(projectId:"p1"){archived}}`, nil, "bob"); got.Code != 403 {
		t.Fatal(got.Code)
	}
	if got := request("token-a", `mutation{archiveProject(projectId:"p1"){archived}}`, nil, "second"); !strings.Contains(got.Body.String(), `"archived":true`) {
		t.Fatal(got.Body)
	}
	if got := request("token-a", edit, vars, "operator"); got.Code != 403 {
		t.Fatal("archived write", got.Code)
	}
	admin := request("token-a", `mutation {createProject(input:{name:"admin created",goal:"G",description:""}){project{name}}}`, nil, "operator")
	if !strings.Contains(admin.Body.String(), "admin created") {
		t.Fatalf("admin permissions: %d %s", admin.Code, admin.Body)
	}
}

func TestProjectAccessReadinessAndLegacyRequests(t *testing.T) {
	s, err := New(testDatabase(t), map[string]string{"token-a": "a"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	legacy := projectAccessRequest(s, "token-a", "{projects(limit:1,offset:0){id}}", nil)
	if legacy.Code != http.StatusOK {
		t.Fatalf("legacy request: %d %s", legacy.Code, legacy.Body)
	}
	legacyWithIdentity := projectAccessRequest(s, "token-a", "{projects(limit:1,offset:0){id}}", nil, "alice")
	if legacyWithIdentity.Code != http.StatusUnauthorized {
		t.Fatalf("unexpected identity in legacy mode: %d %s", legacyWithIdentity.Code, legacyWithIdentity.Body)
	}
	for _, token := range []string{"invalid", "token-a"} {
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		want := http.StatusNoContent
		if token == "invalid" {
			want = http.StatusUnauthorized
		}
		if w.Code != want {
			t.Errorf("readiness: %d %s", w.Code, w.Body)
		}
	}
}

func projectAccessRequest(s *Server, token, query string, variables map[string]any, ids ...string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]any{"query": query, "variables": variables})
	req := httptest.NewRequest(http.MethodPost, "/graphql", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	for _, id := range ids {
		req.Header.Add("X-User-ID", id)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	return w
}

func TestTrustedMCPScopeAndGatewayCutover(t *testing.T) {
	path := testDatabase(t)
	policy, err := projectaccess.ParseConfig("gateway", "operator", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	token := strings.Repeat("x", 32)
	tokens := map[string]string{token: "a"}
	cfg := Config{ProjectAccess: policy, InstallationOwnerWorkspace: "a", DefaultAnalysisThreshold: contracts.AnalysisConstraints().DefaultThreshold, MCPToken: token}
	if s, err := NewConfigured(path, tokens, cfg); err == nil {
		s.Close()
		t.Fatal("MCP reused workspace credential")
	}
	cfg.MCPToken = strings.Repeat("y", 32)
	s, err := NewConfigured(path, tokens, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		query  string
		status int
	}{
		{`{project(id:"a"){id} requirementsConnection(projectId:"a",first:1){totalCount}}`, 200},
		{`{currentAccess{login}}`, 403},
		{`mutation{archiveProject(projectId:"a"){archived}}`, 403},
	} {
		got := projectAccessRequest(s, cfg.MCPToken, test.query, nil)
		if got.Code != test.status {
			t.Errorf("%s: %d %s", test.query, got.Code, got.Body)
		}
	}
	got := projectAccessRequest(s, token, "{currentAccess{login}}", nil, "AlIce")
	if got.Code != 200 || !strings.Contains(got.Body.String(), `"login":"alice"`) {
		t.Error(got.Body)
	}
	s.Close()
	if s, err := New(path, tokens); err == nil {
		s.Close()
		t.Fatal("gateway users accessible in local mode")
	}
}
