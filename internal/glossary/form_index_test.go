package glossary

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
)

func TestFormIndexVocabularyChanges(t *testing.T) {
	db, _ := glossaryTestDB(t)
	ctx := context.Background()
	if _, err := db.Exec(`
		INSERT INTO projects VALUES ('p','w','P','G','','now','now'),('q','w','Q','G','','now','now'),('x','other','X','G','','now','now');
		INSERT INTO requirements VALUES ('a','w','p','😀 Заявки и заявки.',1,'now','now'),
		 ('b','w','p','Проверка договора.',2,'now','now'), ('c','w','q','Заявки.',1,'now','now'), ('d','other','x','Заявки.',1,'now','now');
		INSERT INTO requirements(id,workspace,project_id,text,version,created_at,updated_at)
		SELECT 'extra-'||n,'w','p','Заявки.',1,'now','now' FROM generate_series(1,70) n;
		UPDATE requirements SET archived_at='later' WHERE id='b';`); err != nil {
		t.Fatal(err)
	}
	change := func(term Term, remove bool) Term {
		t.Helper()
		got, errs, err := Change(ctx, db, "w", "p", term, remove)
		if err != nil || len(errs) != 0 {
			t.Fatal(errs, err)
		}
		return got
	}
	term := change(Term{Name: "Заявка"}, false)
	got := indexedForms(t, db, "a", 1)
	if len(got) != 2 || got[0].TermID != term.ID || got[0].Start != 2 || got[1].Text != "заявки" {
		t.Fatal(got)
	}
	if got = indexedForms(t, db, "b", 2); len(got) != 0 {
		t.Fatal(got)
	}
	var indexed int
	if err := db.QueryRow("SELECT count(*) FROM glossary_form_sources WHERE workspace='w' AND project_id='p'").Scan(&indexed); err != nil || indexed != 72 {
		t.Fatalf("indexed %d sources across batches: %v", indexed, err)
	}
	indexedForms(t, db, "c", 0)
	indexedForms(t, db, "d", 0)
	term.Variants = []Variant{{Text: "Договор", Kind: "synonym"}}
	term = change(term, false)
	if got = indexedForms(t, db, "b", 2); len(got) != 1 || got[0].Base != "Договор" || got[0].Text != "договора" {
		t.Fatal(got)
	}
	term.Name = "Клиент"
	term = change(term, false)
	if got = indexedForms(t, db, "a", 1); len(got) != 0 {
		t.Fatal(got)
	}
	change(term, true)
	indexedForms(t, db, "a", 0)
	indexedForms(t, db, "b", 0)
}

func indexedForms(t *testing.T, db *sql.DB, id string, version int) []FormMatch {
	t.Helper()
	var raw []byte
	var v int
	err := db.QueryRow(`SELECT source_version,matches FROM glossary_form_sources WHERE source_id=$1`, id).Scan(&v, &raw)
	if version == 0 && err == sql.ErrNoRows {
		return nil
	}
	if err != nil || v != version {
		t.Fatalf("%s: got version %d, want %d: %v", id, v, version, err)
	}
	var forms []FormMatch
	if err = json.Unmarshal(raw, &forms); err != nil || forms == nil {
		t.Fatalf("%s: invalid array %s: %v", id, raw, err)
	}
	return forms
}
