package api

import (
	"fmt"
	"testing"
)

func TestManualCasesAndEffectiveEvidence(t *testing.T) {
	s, err := New(testDatabase(t), map[string]string{"token-a": "a", "token-b": "b"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, err = s.db.Exec(`
		INSERT INTO projects VALUES('p','a','P','G','','now','now'),('q','a','Q','G','','now','now'),('z','b','Z','G','','now','now');
		INSERT INTO requirements VALUES
			('goal','a','p','😀е́ § Согласование',8,'then','now'),
			('rule','a','p','Применяется правило',1,'then','now'),
			('foreign','a','q','Private',1,'then','now'),
			('unconfirmed','a','p','Unknown intent',1,'then','now');
		INSERT INTO requirement_classifications(requirement_id,workspace,project_id,revision,text_version,semantic_type,representation_type,status,source,rules_version)
		VALUES ('goal','a','p',1,8,'business_requirement','statement','confirmed','user','2'),
		       ('rule','a','p',1,1,'other','acceptance_criterion','confirmed','user','2'),
		       ('foreign','a','q',1,1,'business_rule','statement','confirmed','user','2');`)
	if err != nil {
		t.Fatal(err)
	}
	request := func(token, query, name string) any {
		t.Helper()
		response := summaryRequest(t, s, token, query)
		if response["errors"] != nil {
			t.Fatal(response)
		}
		return response["data"].(map[string]any)[name]
	}
	source := func(token, project string, version int) any {
		t.Helper()
		return request(token, fmt.Sprintf(`{testCaseSource(projectId:%q,requirementId:"goal",version:%d){
			requirementId currentVersion activationRevision effective{version classificationRevision semanticType text} revision{version text classificationRevision}
		}}`, project, version), "testCaseSource")
	}
	if before := source("token-a", "p", 8).(map[string]any); before["effective"] != nil || before["revision"] == nil {
		t.Fatal(before)
	}
	if absent := source("token-a", "p", 7).(map[string]any); absent["revision"] != nil {
		t.Fatal(absent)
	}
	if source("token-b", "p", 8) != nil || source("token-a", "q", 8) != nil {
		t.Fatal("source scope leaked")
	}
	activate := func(version, classification, expected, activation int) map[string]any {
		t.Helper()
		return request("token-a", fmt.Sprintf(`mutation{setEffectiveRequirementRevision(input:{
			projectId:"p",requirementId:"goal",version:%d,classificationRevision:%d,expectedClassificationRevision:%d,expectedActivationRevision:%d
		}){source{effective{version classificationRevision semanticType}} fieldErrors{path code}}}`, version, classification, expected, activation), "setEffectiveRequirementRevision").(map[string]any)
	}
	if result := activate(8, 1, 0, 0); result["source"] == nil {
		t.Fatal(result)
	}
	if result := activate(7, 1, 1, 1); result["source"] != nil || len(result["fieldErrors"].([]any)) == 0 {
		t.Fatal(result)
	}
	request("token-a", `mutation{updateRequirement(input:{id:"goal",projectId:"p",version:8,text:"Новый черновик",changeReason:"Новый текст"}){requirement{version}}}`, "updateRequirement")
	if newer := source("token-a", "p", 9).(map[string]any); newer["currentVersion"] != float64(9) ||
		newer["effective"].(map[string]any)["version"] != float64(8) ||
		newer["effective"].(map[string]any)["semanticType"] != "business_requirement" {
		t.Fatal(newer)
	}
	save := func(token, project, identity, evidence string) map[string]any {
		t.Helper()
		return request(token, fmt.Sprintf(`mutation{saveTestCase(input:{
			projectId:%q %s title:"Operator" productRole:"Operator" initialState:"Draft" preconditions:"Assigned"
			steps:[{id:"s1",action:"Submit",expectedOutcome:"Approval requested",evidence:%s}]
			passCriteria:[{id:"c1",text:"A reviewer can approve"}] coverage:[{requirementId:"goal",version:8,start:3,end:6}]
		}){testCase{id revision steps{id evidence{requirementId version start end}} coverage{requirementId version start end}} fieldErrors{path code}}}`, project, identity, evidence), "saveTestCase").(map[string]any)
	}
	goodEvidence := `[{requirementId:"goal",version:8,start:0,end:3},{requirementId:"rule",version:1,start:0,end:11}]`
	created := save("token-a", "p", "", goodEvidence)
	if created["testCase"] == nil {
		t.Fatal(created)
	}
	testCase := created["testCase"].(map[string]any)
	id := testCase["id"].(string)
	list := func(token, project, requirement string) []any {
		t.Helper()
		return request(token, fmt.Sprintf(`{testCases(projectId:%q,requirementId:%q,first:1){items{id title revision} pageInfo{hasNextPage endCursor}}}`, project, requirement), "testCases").(map[string]any)["items"].([]any)
	}
	if items := list("token-a", "p", "goal"); len(items) != 1 || items[0].(map[string]any)["id"] != id {
		t.Fatal(items)
	}
	if len(list("token-b", "p", "goal")) != 0 || len(list("token-a", "q", "goal")) != 0 || len(list("token-a", "p", "rule")) != 0 {
		t.Fatal("scope or expectation-only evidence surfaced as coverage")
	}
	for _, evidence := range []string{
		`[{requirementId:"goal",version:8,start:0,end:20}]`,
		`[{requirementId:"goal",version:9,start:0,end:3}]`,
		`[{requirementId:"foreign",version:1,start:0,end:3}]`,
		`[{requirementId:"unconfirmed",version:1,start:0,end:3}]`,
	} {
		result := save("token-a", "p", fmt.Sprintf("id:%q revision:1", id), evidence)
		if result["testCase"] != nil || len(result["fieldErrors"].([]any)) == 0 {
			t.Fatalf("bad evidence %s accepted: %v", evidence, result)
		}
	}
	identity := fmt.Sprintf("id:%q revision:1", id)
	if edited := save("token-a", "p", identity, goodEvidence); edited["testCase"].(map[string]any)["revision"] != float64(2) {
		t.Fatal(edited)
	}
	if stale := save("token-a", "p", identity, goodEvidence); stale["testCase"] != nil || stale["fieldErrors"].([]any)[0].(map[string]any)["code"] != "CONFLICT" {
		t.Fatal(stale)
	}
	if leaked := save("token-b", "p", identity, goodEvidence); leaked["testCase"] != nil {
		t.Fatal(leaked)
	}
	old := source("token-a", "p", 8).(map[string]any)["revision"].(map[string]any)
	if old["text"] != "😀е́ § Согласование" {
		t.Fatal(old)
	}
	if _, err := s.db.Exec(`INSERT INTO requirement_classifications
		(requirement_id,workspace,project_id,revision,text_version,semantic_type,representation_type,status,source,rules_version)
		VALUES('goal','a','p',2,9,'business_rule','statement','confirmed','user','2')`); err != nil {
		t.Fatal(err)
	}
	for _, attempt := range []struct {
		version, classification, expected, activation int
		saved                                         bool
	}{
		{9, 2, 1, 1, true},
		{8, 1, 2, 2, true},
		{9, 2, 1, 1, false},
		{8, 1, 1, 3, true},
	} {
		result := activate(attempt.version, attempt.classification, attempt.expected, attempt.activation)
		if (result["source"] != nil) != attempt.saved {
			t.Fatalf("activation %+v: %v", attempt, result)
		}
	}
	var total, matching int
	err = s.db.QueryRow(`SELECT count(*), count(*) FILTER(WHERE activation_revision=2 AND previous_version=8 AND version=9)
		FROM requirement_effective_revision_history WHERE workspace='a' AND project_id='p' AND requirement_id='goal'`).
		Scan(&total, &matching)
	if err != nil || total != 3 || matching != 1 {
		t.Fatalf("activation history: total=%d matching=%d err=%v", total, matching, err)
	}
}

func TestCaseAttachPaginationAndCommitEvents(t *testing.T) {
	s, err := New(testDatabase(t), map[string]string{"token-a": "a", "token-b": "b"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, err = s.db.Exec(`
		INSERT INTO projects VALUES('p','a','P','G','','now','now'),('q','a','Q','G','','now','now');
		INSERT INTO requirements VALUES
			('goal-a','a','p','Check **😀е́**',1,'then','now'),('goal-b','a','p','Review',1,'then','now'),
			('other','a','q','Private',1,'then','now');
		INSERT INTO requirement_classifications(requirement_id,workspace,project_id,revision,text_version,semantic_type,representation_type,status,source,rules_version)
		SELECT id, workspace, project_id, 1, version, 'business_requirement', 'statement', 'confirmed', 'user', '2'
		FROM requirements;`)
	if err != nil {
		t.Fatal(err)
	}
	request := func(token, query, name string) any {
		t.Helper()
		response := summaryRequest(t, s, token, query)
		if response["errors"] != nil {
			t.Fatal(response)
		}
		return response["data"].(map[string]any)[name]
	}
	events := func() int {
		t.Helper()
		var count int
		err := s.db.QueryRow(`SELECT count(*) FROM cache_events WHERE workspace='a' AND keys=ARRAY['project:p:test-cases']`).Scan(&count)
		if err != nil {
			t.Fatal(err)
		}
		return count
	}
	sources := func(cursor string) map[string]any {
		t.Helper()
		return request("token-a", `query{testCaseSources(projectId:"p",purpose:COVERAGE,first:1 `+cursor+`){
			items{requirementId revision{version classificationRevision text}} pageInfo{hasNextPage endCursor}
		}}`, "testCaseSources").(map[string]any)
	}
	response := summaryRequest(t, s, "token-a", `{testCaseSources(projectId:"p",purpose:COVERAGE){items{requirementId}}}`)
	tags := response["extensions"].(map[string]any)["cacheTags"].([]any)
	hasClassificationTag := false
	for _, tag := range tags {
		hasClassificationTag = hasClassificationTag || tag == "project:p:classifications"
	}
	if !hasClassificationTag {
		t.Fatalf("source picker would miss classification updates: %v", tags)
	}
	first := sources("")
	page := first["pageInfo"].(map[string]any)
	if first["items"].([]any)[0].(map[string]any)["requirementId"] != "goal-a" || page["hasNextPage"] != true {
		t.Fatal(first)
	}
	second := sources(fmt.Sprintf("after:%q", page["endCursor"]))
	if second["items"].([]any)[0].(map[string]any)["requirementId"] != "goal-b" || second["pageInfo"].(map[string]any)["hasNextPage"] != false {
		t.Fatal(second)
	}
	baseline := events()
	create := func(coverage string) string {
		t.Helper()
		result := request("token-a", `mutation{saveTestCase(input:{
			projectId:"p",title:"Operator",productRole:"Operator",initialState:"Draft",preconditions:"",
			steps:[{id:"s1",action:"Submit",expectedOutcome:"Approval requested",evidence:[]}],
			passCriteria:[{id:"c1",text:"A reviewer can approve"}],coverage:`+coverage+`
		}){testCase{id} fieldErrors{path code}}}`, "saveTestCase").(map[string]any)
		if result["testCase"] == nil {
			t.Fatal(result)
		}
		return result["testCase"].(map[string]any)["id"].(string)
	}
	id := create("[]")
	otherID := create(`[{requirementId:"goal-a"}]`)
	attach := func(token, ref string, revision int) map[string]any {
		t.Helper()
		return request(token, fmt.Sprintf(`mutation{attachTestCase(input:{projectId:"p",id:%q,revision:%d,coverage:%s}){
			testCase{id revision coverage{requirementId version start end}} fieldErrors{path code}
		}}`, id, revision, ref), "attachTestCase").(map[string]any)
	}
	for _, request := range []struct{ token, reference string }{
		{"token-b", `{requirementId:"goal-a"}`},
		{"token-a", `{requirementId:"other"}`},
		{"token-a", `{requirementId:"goal-a",version:1,start:8,end:14}`},
	} {
		if result := attach(request.token, request.reference, 1); result["testCase"] != nil || len(result["fieldErrors"].([]any)) == 0 {
			t.Fatal(result)
		}
	}
	if events() != baseline+2 {
		t.Fatal("invalid attachments emitted an event")
	}
	ref := `{requirementId:"goal-a",version:1,start:8,end:11}`
	for _, revision := range []int{1, 2} {
		if result := attach("token-a", ref, revision); result["testCase"].(map[string]any)["revision"] != float64(2) {
			t.Fatal(result)
		}
	}
	if result := attach("token-a", `{requirementId:"goal-b"}`, 2); result["testCase"].(map[string]any)["revision"] != float64(3) {
		t.Fatal(result)
	}
	if events() != baseline+4 {
		t.Fatal("effective attachment must emit one event, duplicate attachment must emit none")
	}
	list := request("token-a", `{testCases(projectId:"p",requirementId:"goal-a"){items{id}}}`, "testCases").(map[string]any)["items"].([]any)
	got := map[string]bool{}
	for _, item := range list {
		got[item.(map[string]any)["id"].(string)] = true
	}
	if len(got) != 2 || !got[id] || !got[otherID] {
		t.Fatal(list)
	}
	read := fmt.Sprintf(`{testCase(projectId:"p",id:%q){id coverage{requirementId version start end} steps{id} passCriteria{id}}}`, id)
	if result := request("token-a", read, "testCase").(map[string]any); len(result["coverage"].([]any)) != 2 ||
		result["steps"].([]any)[0].(map[string]any)["id"] != "s1" ||
		result["passCriteria"].([]any)[0].(map[string]any)["id"] != "c1" {
		t.Fatal(result)
	}
	if request("token-b", read, "testCase") != nil {
		t.Fatal("case detail leaked to a different workspace")
	}
}
