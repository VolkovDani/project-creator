package graph

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/VolkovDani/project-creator/internal/projectaccess"
	"github.com/VolkovDani/project-creator/internal/storage"
	graphql "github.com/graph-gophers/graphql-go"
)

func TestCurrentAccessLocal(t *testing.T) {
	schema, err := graphql.ParseSchema(Schema, &Resolver{}, graphql.UseFieldResolvers())
	if err != nil {
		t.Fatal(err)
	}
	result := schema.Exec(WithBudget(context.Background()), "{currentAccess{gateway canCreateProjects}}", "", nil)
	if len(result.Errors) > 0 || string(result.Data) != `{"currentAccess":{"gateway":false,"canCreateProjects":true}}` {
		t.Fatalf("currentAccess: %s %v", result.Data, result.Errors)
	}
}

func TestProjectMutationsRequireAccess(t *testing.T) {
	r := &Resolver{}
	ctx := WithBudget(projectaccess.WithPrincipal(t.Context(), projectaccess.Principal{Login: "viewer", Roles: map[string]string{"p": "viewer"}}))
	if _, err := r.CreateProject(ctx, CreateProjectArgs{}); !errors.Is(err, projectaccess.ErrForbidden) {
		t.Fatalf("missing create grant: %v", err)
	}
	if _, err := r.UpdateProject(ctx, UpdateProjectArgs{ProjectId: "p"}); !errors.Is(err, projectaccess.ErrForbidden) {
		t.Fatalf("viewer update: %v", err)
	}
	if item, err := r.Project(ctx, ProjectArgs{ID: "q"}); item != nil || err != nil {
		t.Fatalf("leaked project detail: %v %v", item, err)
	}
}

func TestGatewayProjectGraph(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	namespace := "project_access_" + rand.Text()
	if _, err = admin.Exec("CREATE SCHEMA " + namespace); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec("DROP SCHEMA " + namespace + " CASCADE")
	target, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	params := target.Query()
	params.Set("search_path", namespace)
	target.RawQuery = params.Encode()
	db, err := storage.Open(target.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	r := &Resolver{DB: db}
	schema, err := graphql.ParseSchema(Schema, r, graphql.UseFieldResolvers())
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithBudget(WithWorkspace(t.Context(), "w"))
	as := func(login string) context.Context {
		t.Helper()
		actor, err := projectaccess.Register(ctx, db, "w", login, []string{"root"})
		if err != nil {
			t.Fatal(err)
		}
		return projectaccess.WithPrincipal(ctx, actor)
	}
	check := func(actor context.Context, query, want string) {
		t.Helper()
		result := schema.Exec(actor, query, "", nil)
		if len(result.Errors) > 0 || !strings.Contains(string(result.Data), want) {
			t.Fatalf("%s: %s %v", query, result.Data, result.Errors)
		}
	}
	as("alice")
	check(as("root"), `mutation{setProjectCreation(login:"alice", allowed:true, revision:"0"){status}}`, `"status":"ok"`)
	in := ProjectInput{Name: "Created", Goal: "Product"}
	result, err := r.CreateProject(as("alice"), CreateProjectArgs{Input: in})
	if err != nil || result.Project == nil || result.Project.Role != "admin" {
		t.Fatalf("creator %+v %v", result, err)
	}
	id := string(result.Project.ID)
	alice := as("alice")
	check(alice, fmt.Sprintf(`mutation{updateProject(projectId:%q,input:{name:" Edited ",goal:"Product",description:""}){project{name role}}}`, id), `"name":"Edited","role":"admin"`)
	check(alice, fmt.Sprintf(`{accessMatrix(projectId:%q){projects{name members{login role}}}}`, id), `"name":"Edited","members":[{"login":"alice","role":"admin"}]`)
	check(alice, fmt.Sprintf(`{accessAudit(projectId:%q,first:1){items{action projectName}}}`, id), `"action":"creator","projectName":"Edited"`)
	actor, _ := projectaccess.FromContext(alice)
	check(alice, fmt.Sprintf(`mutation{changeProjectRoles(changes:[{projectId:%q,login:"alice",previousRole:"admin",role:""}],revision:"%d"){status}}`, id, actor.Revision), `"status":"lastAdmin"`)
	if _, err = db.Exec("INSERT INTO project_archives(workspace,project_id) VALUES('w',$1)", id); err != nil {
		t.Fatal(err)
	}
	tagged, tags := WithCacheDependencies(alice)
	check(tagged, `{currentAccess{login} projectsConnection{totalCount}}`, `"totalCount":0`)
	if !slices.Contains(tags(), "access") || !slices.Contains(tags(), "projects") {
		t.Fatalf("missing dependencies for empty project list: %v", tags())
	}
	check(alice, `{projectsConnection{totalCount} projects(limit:10,offset:0){id}}`, `"totalCount":0},"projects":[]`)
	check(alice, `{projectsConnection(archived:true){totalCount edges{node{role archived}}}}`, `"totalCount":1,"edges":[{"node":{"role":"admin","archived":true}}`)
	if _, err = r.UpdateProject(alice, UpdateProjectArgs{ProjectId: result.Project.ID, Input: in}); !errors.Is(err, projectaccess.ErrForbidden) {
		t.Fatalf("archived update: %v", err)
	}
}
