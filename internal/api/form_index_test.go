package api

import (
	"fmt"
	"testing"
)

func TestRequirementWritesPersistGlossaryFormsAtomically(t *testing.T) {
	s, err := New(testDatabase(t), map[string]string{"token-a": "a"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err = s.db.Exec(`
		INSERT INTO projects VALUES('p','a','P','G','','now','now');
		INSERT INTO glossary_terms(id,workspace,project_id,name,definition,meaning_context,variants,version,source_id,source_version)
		VALUES('term','a','p','Договор','','','[]',1,'',0)`); err != nil {
		t.Fatal(err)
	}
	create := summaryRequest(t, s, "token-a", `mutation{createRequirement(input:{projectId:"p",text:"Нет договоров."}){requirement{id}}}`)
	if create["errors"] != nil {
		t.Fatal(create)
	}
	id := create["data"].(map[string]any)["createRequirement"].(map[string]any)["requirement"].(map[string]any)["id"].(string)
	check := func(version int, want string) {
		t.Helper()
		var v int
		var text string
		err := s.db.QueryRow(`
			SELECT r.version,coalesce(f.matches->0->>'Text','') FROM requirements r
			JOIN glossary_form_sources f ON r.id=f.source_id AND r.version=f.source_version
			WHERE r.workspace='a' AND r.project_id='p' AND r.id=$1`, id).Scan(&v, &text)
		if err != nil || v != version || text != want {
			t.Fatalf("indexed version %d text %q, want %d %q: %v", v, text, version, want, err)
		}
	}
	check(1, "договоров")
	update := func(version int, text string) map[string]any {
		return summaryRequest(t, s, "token-a", fmt.Sprintf(`mutation{updateRequirement(input:{id:%q,projectId:"p",version:%d,changeReason:"Clarify",text:%q}){requirement{version}}}`, id, version, text))
	}
	if result := update(1, "Нет документов."); result["errors"] != nil {
		t.Fatal(result)
	}
	check(2, "")
	if _, err = s.db.Exec("ALTER TABLE glossary_form_sources ADD CONSTRAINT reject_version_three CHECK(source_version < 3)"); err != nil {
		t.Fatal(err)
	}
	if result := update(2, "Нет договора."); result["errors"] == nil {
		t.Fatalf("index error did not fail the write: %v", result)
	}
	check(2, "")
}
