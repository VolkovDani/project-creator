package api

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestRequirementIdentifiers(t *testing.T) {
	s, err := New(testDatabase(t), map[string]string{"token-a": "a", "token-b": "b"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.db.Exec("INSERT INTO projects VALUES('p','a','P','G','','now','now'),('q','a','Q','G','','now','now')"); err != nil {
		t.Fatal(err)
	}
	field := func(token, query, name string) any {
		t.Helper()
		response := summaryRequest(t, s, token, query)
		if response["errors"] != nil {
			t.Fatal(response)
		}
		return response["data"].(map[string]any)[name]
	}
	tooMany := strings.Repeat(`"missing",`, 100) + `"missing"`
	if result := summaryRequest(t, s, "token-a", `{requirementIdentifiers(projectId:"p", ids:[`+tooMany+`]){id}}`); result["errors"] == nil {
		t.Fatal("unbounded identifier lookup", result)
	}
	const selection = "{requirement{id identifier version} fieldErrors{path code messageKey}}"
	create := func(project, identifier string) map[string]any {
		t.Helper()
		return field("token-a", fmt.Sprintf("mutation{createRequirement(input:{projectId:%q text:\"One\" identifier:%q})%s}", project, identifier, selection), "createRequirement").(map[string]any)
	}
	update := func(id string, version int, identifier string) map[string]any {
		t.Helper()
		return field("token-a", fmt.Sprintf("mutation{updateRequirement(input:{projectId:\"p\" id:%q version:%d text:\"One\" changeReason:\"Review\" %s})%s}", id, version, identifier, selection), "updateRequirement").(map[string]any)
	}
	rename := func(token, id string, version int, expected, value string) map[string]any {
		t.Helper()
		return field(token, fmt.Sprintf(`mutation{setRequirementIdentifier(input:{projectId:"p" id:%q version:%d expectedIdentifier:%s identifier:%q})%s}`, id, version, expected, value, selection), "setRequirementIdentifier").(map[string]any)
	}
	duplicate := func(payload map[string]any) {
		t.Helper()
		want := []any{map[string]any{"path": []any{"input", "identifier"}, "code": "DUPLICATE", "messageKey": "validation.requirementIdentifierTaken"}}
		if payload["requirement"] != nil || !reflect.DeepEqual(payload["fieldErrors"], want) {
			t.Fatal(payload)
		}
	}
	row := create("p", "  REQ-01  ")["requirement"].(map[string]any)
	id := row["id"].(string)
	if row["identifier"] != "REQ-01" {
		t.Fatal(row)
	}
	if create("q", "REQ-01")["requirement"] == nil {
		t.Fatal("identifier unavailable in other project")
	}
	long := create("p", strings.Repeat("x", 129))
	if long["requirement"] != nil || long["fieldErrors"].([]any)[0].(map[string]any)["code"] != "MAX_LENGTH" {
		t.Fatal(long)
	}
	blank := create("p", "  ")["requirement"].(map[string]any)
	if blank["identifier"] != nil {
		t.Fatal(blank)
	}
	duplicate(create("p", "REQ-01"))
	duplicate(update(blank["id"].(string), 1, `identifier:"REQ-01"`))
	if update(id, 1, "")["requirement"].(map[string]any)["identifier"] != "REQ-01" {
		t.Fatal("legacy update changed identifier")
	}
	if update(id, 2, `identifier:" " expectedIdentifier:"REQ-01"`)["requirement"].(map[string]any)["identifier"] != nil {
		t.Fatal("identifier not cleared")
	}
	row = create("p", "REQ-01")["requirement"].(map[string]any)
	id = row["id"].(string)
	if renamed := rename("token-a", id, 1, `"REQ-01"`, " C-10 ")["requirement"].(map[string]any); renamed["identifier"] != "C-10" || renamed["version"] != float64(1) {
		t.Fatal("rename failed")
	}
	if renamed := rename("token-a", id, 1, `"REQ-01"`, "stale"); renamed["requirement"] != nil {
		t.Fatal(renamed)
	}
	if renamed := rename("token-b", id, 1, `"C-10"`, "cross"); renamed["requirement"] != nil {
		t.Fatal(renamed)
	}
	if edited := update(id, 1, `identifier:"stale" expectedIdentifier:"REQ-01"`); edited["requirement"] != nil {
		t.Fatal(edited)
	}
	var revisionCount int
	if err := s.db.QueryRow("SELECT count(*) FROM requirement_text_revisions WHERE requirement_id=$1", id).Scan(&revisionCount); err != nil || revisionCount != 1 {
		t.Fatalf("revision count %d, err %v", revisionCount, err)
	}
	if field("token-a", fmt.Sprintf(`mutation{archiveRequirement(projectId:"p",id:%q,version:1)}`, id), "archiveRequirement") != true {
		t.Fatal("archive failed")
	}
	duplicate(create("p", "C-10"))
	for _, test := range []struct {
		token, project string
		want           int
	}{{"token-a", "p", 1}, {"token-b", "p", 0}, {"token-a", "q", 0}} {
		values := field(test.token, fmt.Sprintf(`{requirementIdentifiers(projectId:%q,ids:[%q,"missing"]){id identifier}}`, test.project, id), "requirementIdentifiers").([]any)
		if len(values) != test.want || len(values) > 0 && values[0].(map[string]any)["identifier"] != "C-10" {
			t.Fatal(test, values)
		}
	}
	conn := field("token-a", `{requirementsConnection(projectId:"p",match:"c-1"){edges{node{id identifier}}}}`, "requirementsConnection").(map[string]any)
	edges := conn["edges"].([]any)
	if len(edges) != 1 || edges[0].(map[string]any)["node"].(map[string]any)["id"] != id {
		t.Fatal(conn)
	}
}
