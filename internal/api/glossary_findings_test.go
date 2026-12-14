package api

import (
	"fmt"
	"strings"
	"testing"
)

func TestGlossaryFindingsPageDistinctExpansionsAndAllSources(t *testing.T) {
	s, err := New(testDatabase(t), map[string]string{"token-a": "a", "token-b": "b"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, err = s.db.Exec(`INSERT INTO projects VALUES('p','a','P','G','','now','now'),('q','a','Q','G','','now','now');
 INSERT INTO requirements VALUES
 ('a','a','p','😀 Генеральный подрядчик (ГП). ГП, ГП.',1,'now','now'),
 ('b','a','p','Генеральный план (ГП). Генеральный подрядчик (ГП).',1,'now','now'),
 ('c','a','p','😀 '||repeat('ГП ',21),3,'now','now'),
 ('d','a','q','ГП',1,'now','now'),('e','a','p','ГП',1,'now','now');
 UPDATE requirements SET archived_at='later' WHERE id='e'`)
	if err != nil {
		t.Fatal(err)
	}
	request := func(token, query, key string) map[string]any {
		t.Helper()
		res := summaryRequest(t, s, token, query)
		if res["errors"] != nil {
			t.Fatal(res)
		}
		return res["data"].(map[string]any)[key].(map[string]any)
	}
	const lookup = `{glossaryCandidatesConnection(projectId:"p",first:1%s){items{id kind name abbreviation occurrenceCount occurrences{id text sourceId sourceVersion start end} pageInfo{endCursor hasNextPage}} pageInfo{endCursor hasNextPage}}}`
	seen := map[string]bool{}
	names := map[string]int{}
	var bare map[string]any
	after := ""
	for range 3 {
		page := request("token-a", fmt.Sprintf(lookup, after), "glossaryCandidatesConnection")
		rows := page["items"].([]any)
		if len(rows) != 1 {
			t.Fatal(page)
		}
		item := rows[0].(map[string]any)
		id := item["id"].(string)
		if seen[id] || item["abbreviation"] != "ГП" {
			t.Fatal(item)
		}
		seen[id] = true
		names[item["name"].(string)] = int(item["occurrenceCount"].(float64))
		if item["kind"] == "abbreviation" {
			bare = item
		}
		info := page["pageInfo"].(map[string]any)
		if info["hasNextPage"] != (len(seen) < 3) {
			t.Fatal(info)
		}
		after = fmt.Sprintf(",after:%q", info["endCursor"])
	}
	if names["Генеральный план"] != 1 || names["Генеральный подрядчик"] != 2 || names[""] != 23 || bare == nil {
		t.Fatal(names)
	}
	first := bare["occurrences"].([]any)
	if len(first) != 20 || bare["pageInfo"].(map[string]any)["hasNextPage"] != true {
		t.Fatal(bare)
	}
	query := fmt.Sprintf(`{glossaryOccurrences(projectId:"p",findingId:%q,after:%q){items{id text sourceId sourceVersion start end} pageInfo{hasNextPage}}}`, bare["id"], bare["pageInfo"].(map[string]any)["endCursor"])
	more := request("token-a", query, "glossaryOccurrences")
	last := more["items"].([]any)
	if len(last) != 3 || more["pageInfo"].(map[string]any)["hasNextPage"] != false {
		t.Fatal(more)
	}
	ids := map[string]bool{}
	for i, row := range append(first, last...) {
		o := row.(map[string]any)
		id := o["id"].(string)
		if ids[id] || o["text"] != "ГП" || o["end"].(float64)-o["start"].(float64) != 2 {
			t.Fatal(o)
		}
		if i >= 2 && (o["sourceId"] != "c" || o["sourceVersion"] != float64(3) || o["start"] != float64(2+3*(i-2))) {
			t.Fatal(o)
		}
		ids[id] = true
	}
	foreign := fmt.Sprintf(`{glossaryOccurrences(projectId:"p",findingId:%q){items{id}}}`, bare["id"])
	if len(request("token-b", foreign, "glossaryOccurrences")["items"].([]any)) != 0 {
		t.Fatal("foreign links exposed")
	}
	single := request("token-a", `{requirementGlossary(projectId:"p",requirementId:"c",version:3){candidates{occurrences{id} pageInfo{hasNextPage}}}}`, "requirementGlossary")
	item := single["candidates"].([]any)[0].(map[string]any)
	if len(item["occurrences"].([]any)) != 21 || item["pageInfo"].(map[string]any)["hasNextPage"] != false {
		t.Error("one-source candidate must not continue through the project cursor")
	}
}

func TestGlossaryFormDecisionScopeSearchAndMentions(t *testing.T) {
	s, err := New(testDatabase(t), map[string]string{"token-a": "a", "token-b": "b"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, err = s.db.Exec(`INSERT INTO projects VALUES('p','a','P','G','','now','now');
 INSERT INTO requirements VALUES ('a','a','p','😀 По заявке. По заявке.',1,'now','now')`)
	if err != nil {
		t.Fatal(err)
	}
	request := func(token, query string) map[string]any {
		t.Helper()
		res := summaryRequest(t, s, token, query)
		if res["errors"] != nil {
			t.Fatal(res)
		}
		return res["data"].(map[string]any)
	}
	id := request("token-a", `mutation{saveGlossaryTerm(input:{projectId:"p",name:"Заявка",definition:"",context:"",variants:[]}){term{id}}}`)["saveGlossaryTerm"].(map[string]any)["term"].(map[string]any)["id"].(string)
	query := fmt.Sprintf(`{
		glossaryCandidatesConnection(projectId:"p",termId:%q){items{id spelling status occurrenceCount}}
		glossaryTermsConnection(projectId:"p",search:"ЗАЯВКЕ"){items{id}}
		glossaryTerms(projectId:"p",search:"заявке",limit:20,offset:0){id}
		glossaryMentions(projectId:"p",termId:%q){items{id}}
	}`, id, id)
	check := func(status string, want int) string {
		t.Helper()
		data := request("token-a", query)
		if len(data["glossaryTerms"].([]any)) != want {
			t.Errorf("editor lookup: %v", data["glossaryTerms"])
		}
		for _, k := range []string{"glossaryTermsConnection", "glossaryMentions"} {
			if len(data[k].(map[string]any)["items"].([]any)) != want {
				t.Errorf("%s: %v", k, data[k])
			}
		}
		rows := data["glossaryCandidatesConnection"].(map[string]any)["items"].([]any)
		if len(rows) != 1 {
			t.Fatal(data)
		}
		row := rows[0].(map[string]any)
		if row["spelling"] != "заявке" || row["status"] != status || row["occurrenceCount"] != float64(2) {
			t.Fatal(row)
		}
		return row["id"].(string)
	}
	f := check("automatic", 1)
	exclude := fmt.Sprintf(`mutation{reviewGlossaryForm(input:{projectId:"p",termId:%q,termVersion:1,findingId:%q,action:"exclude"}){saved fieldErrors{code}}}`, id, f)
	for _, tc := range []struct {
		token, q string
		want     bool
	}{
		{"token-b", exclude, false}, {"token-a", strings.Replace(exclude, "termVersion:1", "termVersion:2", 1), false},
		{"token-a", exclude, true}, {"token-a", exclude, false},
	} {
		got := request(tc.token, tc.q)["reviewGlossaryForm"].(map[string]any)
		if got["saved"] != tc.want {
			t.Fatal(got)
		}
	}
	check("excluded", 0)
}
