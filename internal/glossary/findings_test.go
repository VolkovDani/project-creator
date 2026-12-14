package glossary

import (
	"context"
	"testing"
)

func TestFormDecisionsAreScopedAndReversible(t *testing.T) {
	db, _ := glossaryTestDB(t)
	ctx := context.Background()
	_, err := db.Exec(`INSERT INTO projects VALUES('p','w','P','G','','now','now'),('q','w','Q','G','','now','now');
 INSERT INTO requirements VALUES ('a','w','p','😀 Стали видны марки стали. Заявки переданы пользовательнице.',1,'now','now'),('b','w','p','Пользовательница проверяет заявки.',1,'now','now'),('x','w','q','Заявки.',1,'now','now')`)
	if err != nil {
		t.Fatal(err)
	}
	terms := map[string]Term{}
	for _, name := range []string{"Сталь", "Заявка", "Пользователь"} {
		term, errs, err := Change(ctx, db, "w", "p", Term{Name: name, Variants: []Variant{}}, false)
		if err != nil || len(errs) != 0 {
			t.Fatal(errs, err)
		}
		terms[name] = term
	}
	read := func(name, spelling, status string, n int) Finding {
		t.Helper()
		fs, err := Findings(ctx, db, "w", "p", FindingFilter{TermID: terms[name].ID, IncludeReview: true})
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range fs {
			if f.Spelling == spelling && f.Status == status && f.Count == n {
				return f
			}
		}
		t.Fatalf("want %s %s ×%d; got %+v", spelling, status, n, fs)
		return Finding{}
	}
	decide := func(f Finding, action string, pos Position, want bool) {
		t.Helper()
		saved, err := ReviewForm(ctx, db, "w", "p", FormDecision{FindingID: f.ID, TermID: f.TermID, TermVersion: f.TermVersion, Action: action, Position: pos})
		if err != nil || saved != want {
			t.Fatalf("%s: saved %v, %v", action, saved, err)
		}
	}
	req := read("Заявка", "заявки", "automatic", 2)
	decide(req, "exclude", Position{}, true)
	decide(read("Заявка", "заявки", "excluded", 2), "reset", Position{}, true)
	read("Заявка", "заявки", "automatic", 2)
	role := read("Пользователь", "пользовательница", "review", 2)
	if role.Occurrences[0].Text != "пользовательнице" || role.Occurrences[1].Text != "Пользовательница" {
		t.Fatal(role)
	}
	decide(role, "accept", Position{}, true)
	read("Пользователь", "пользовательница", "accepted", 1)
	read("Пользователь", "пользовательнице", "accepted", 1)
	steel := read("Сталь", "стали", "review", 2)
	decide(steel, "accept", Position{}, false)
	pos := steel.Occurrences[1].Position
	decide(steel, "accept", pos, true)
	read("Сталь", "стали", "review", 1)
	decided := read("Сталь", "стали", "accepted", 1)
	decide(decided, "reset", pos, true)
	read("Сталь", "стали", "review", 2)
	if _, err = db.Exec(`UPDATE requirements SET version=2 WHERE id='a'`); err != nil {
		t.Fatal(err)
	}
	decide(steel, "accept", pos, false)
	current, err := List(ctx, db, "w", "p")
	if err != nil || len(current) != 3 || len(Matches("Заявки стали доступны пользовательнице", current)) != 0 {
		t.Fatal(current, err)
	}
	for _, term := range current {
		if term.Version != 1 || len(term.Variants) != 0 {
			t.Fatal(term)
		}
	}
}

func TestOccurrenceExclusionSurvivesCompetingAliasRemoval(t *testing.T) {
	db, _ := glossaryTestDB(t)
	ctx := context.Background()
	if _, err := db.Exec(`INSERT INTO projects VALUES('p','w','P','G','','now','now');
 INSERT INTO requirements VALUES ('a','w','p','Подрядчику, подрядчику.',1,'now','now')`); err != nil {
		t.Fatal(err)
	}
	save := func(term Term) Term {
		t.Helper()
		got, errs, err := Change(ctx, db, "w", "p", term, false)
		if err != nil || len(errs) > 0 {
			t.Fatal(errs, err)
		}
		return got
	}
	a := save(Term{Name: "Подрядчик", Variants: []Variant{}})
	b := save(Term{Name: "Исполнитель", Variants: []Variant{{"Подрядчик", "synonym"}}})
	read := func() []Finding {
		t.Helper()
		fs, err := Findings(ctx, db, "w", "p", FindingFilter{TermID: a.ID, IncludeReview: true})
		if err != nil {
			t.Fatal(err)
		}
		return fs
	}
	initial := read()[0]
	d := FormDecision{TermID: a.ID, TermVersion: a.Version, FindingID: initial.ID, Position: initial.Occurrences[0].Position, Action: "exclude"}
	if ok, err := ReviewForm(ctx, db, "w", "p", d); err != nil || !ok {
		t.Fatal(ok, err)
	}
	b.Variants = []Variant{}
	save(b)
	fs := read()
	if len(fs) != 2 {
		t.Fatal(fs)
	}
	for _, f := range fs {
		if f.Status == "excluded" {
			if f.Rule != "ambiguous" || f.Occurrences[0].Position != d.Position {
				t.Fatal(f)
			}
			d.Action, d.FindingID = "reset", f.ID
			if ok, err := ReviewForm(ctx, db, "w", "p", d); err != nil || !ok {
				t.Fatal(ok, err)
			}
		}
	}
	if fs = read(); len(fs) != 1 || fs[0].Status != "automatic" || fs[0].Count != 2 {
		t.Fatal(fs)
	}
}
