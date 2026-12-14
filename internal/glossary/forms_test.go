package glossary

import (
	"slices"
	"strings"
	"testing"
)

func TestFindFormsInflection(t *testing.T) {
	for _, tc := range []struct {
		base, rule string
		forms      []string
		rejected   string
	}{
		{"Договор", "declension", []string{"договора", "договору", "договором", "договоре", "договоры", "договоров", "договорам", "договорами", "договорах"}, "договорённость договорной"},
		{"заявка", "declension", []string{"Заявки", "заявке", "заявку", "заявкой", "заявок", "заявкам", "заявками", "заявках"}, "заяв заявление заявк заявков"},
		{"Гражданин", "declension", []string{"гражданином", "гражданине", "граждане", "граждан", "гражданам", "гражданами", "гражданах"}, "гражданинуни гражданины гражданинов гражданство"},
		{"пользователь", "declension", []string{"Пользователя", "пользователю", "пользователем", "пользователе", "пользователи", "пользователей", "пользователям", "пользователями", "пользователях"}, "пользу пользовательский"},
		{"заказ", "declension", []string{"заказы", "Заказом"}, "заказчик заказчика заказанный заказывать"},
		{"Генеральный подрядчик", "agreement", []string{"генерального подрядчика", "Генеральному подрядчику", "генеральным подрядчиком", "генеральном подрядчике", "генеральные подрядчики", "генеральных подрядчиков", "генеральным подрядчикам", "генеральными подрядчиками", "генеральных подрядчиках"}, "подряд, подрядчик, подрядчику, субподрядчик, генеральному субподрядчику, генеральным подрядчиков, генерального подрядчику, генеральному подрядчик, генеральный подрядчика, генеральному. Подрядчику"},
		{"входящая заявка", "agreement", []string{"входящей заявке", "входящую заявку", "входящих заявок"}, "входящее заявке, входящую заявки"},
		{"техническая заявка", "agreement", []string{"технической заявке", "технических заявок"}, "техническых заявок"},
		{"платёжное поручение", "agreement", []string{"платёжным поручением", "платёжных поручений"}, "платёжное поручений"},
		{"акт приёмки", "declension", []string{"акта приёмки", "актам приёмки"}, "актам сдачи, актами приёмками, акта"},
	} {
		t.Run(tc.base, func(t *testing.T) {
			find := FindForms([]Term{{ID: "t", Name: tc.base}})
			source := "📝 " + tc.base + ", " + strings.Join(tc.forms, ", ") + ". " + tc.rejected
			got := find(source)
			if len(got) != len(tc.forms) {
				t.Fatalf("got %+v, want %v", got, tc.forms)
			}
			for i, m := range got {
				if m.Text != tc.forms[i] || m.Base != tc.base || m.TermID != "t" || m.Rule != tc.rule || m.Review || string([]rune(source)[m.Start:m.End]) != m.Text {
					t.Errorf("form %q: %+v", tc.forms[i], m)
				}
			}
		})
	}
}

func TestFindFormsPreservesEachOccurrenceAndWordBoundaries(t *testing.T) {
	find := FindForms([]Term{{ID: "t", Name: "заказ"}})
	want := []FormMatch{
		{Start: 2, End: 8, Text: "Заказу", TermID: "t", Base: "заказ", Rule: "declension"},
		{Start: 10, End: 16, Text: "заказу", TermID: "t", Base: "заказ", Rule: "declension"},
	}
	got := find("😀 Заказу, заказу! предзаказу xзаказу _заказу заказу2 заказу\u0301 веб-заказу заказу-коду веб‑заказу")
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestFindFormsOnlyUsesConfirmedBases(t *testing.T) {
	terms := []Term{
		{ID: "p", Name: "Генеральный подрядчик", Variants: []Variant{
			{"Генподрядчик", "synonym"}, {"Исполнитель", "spelling"}, {"План", "abbreviation"},
			{"Генподрядчика", "spelling"}, {"Исполнительница", "spelling"}, {"Генподрядчикам", "synonym"},
		}},
		{ID: "u", Name: "ГИС"},
		{ID: "e", Name: "Email"},
		{ID: "k", Name: "Код", Variants: []Variant{{"Генподрядчиков", "synonym"}}},
	}
	find := FindForms(terms)
	got := find("Генподрядчику, исполнителю, ГЕНПОДРЯДЧИКА, генподрядчиков, плану, ГИСа, Emailа, генподрядчикой, исполнительнице, генподрядчикамам.")
	if len(got) != 3 || got[0].Base != "Генподрядчик" || got[1].Base != "Исполнитель" || got[2].Base != "Исполнитель" || !got[2].Review || got[2].Rule != "suffix" {
		t.Fatalf("unexpected bases: %+v", got)
	}
	if matches := Matches("Генподрядчику", terms); len(matches) != 0 {
		t.Fatalf("form detection should not mutate the glossary: %+v", matches)
	}
}

func TestFindFormsLeavesUncertainSpellingForReview(t *testing.T) {
	find := FindForms([]Term{{ID: "u", Name: "Пользователь"}, {ID: "s", Name: "сталь"}})
	got := find("Пользовательница и пользовательнице стали известны условия.")
	if len(got) != 3 {
		t.Fatal(got)
	}
	for i, rule := range []string{"suffix", "suffix", "ambiguous"} {
		if !got[i].Review || got[i].Rule != rule {
			t.Errorf("expected review for %q, got %+v", rule, got[i])
		}
	}
}

func TestFindFormsKeepsAllAmbiguousTargets(t *testing.T) {
	terms := []Term{
		{ID: "b", Name: "Исполнитель", Variants: []Variant{{"Подрядчик", "synonym"}}},
		{ID: "a", Name: "Подрядчик"},
	}
	got := FindForms(terms)("подрядчиком и подрядчиком")
	if len(got) != 4 {
		t.Fatal(got)
	}
	for i, id := range []string{"a", "b", "a", "b"} {
		if m := got[i]; m.TermID != id || m.Rule != "ambiguous" || !m.Review || m.Text != "подрядчиком" {
			t.Errorf("expected ambiguous target %q, got %+v", id, m)
		}
	}
	slices.Reverse(terms)
	if reversed := FindForms(terms)("подрядчиком и подрядчиком"); !slices.Equal(got, reversed) {
		t.Fatalf("order affected results: %+v", reversed)
	}
}

func TestSuffixBase(t *testing.T) {
	for base, want := range map[string]string{
		"Пользователь":     "Пользовательница",
		"исполнитель":      "исполнительница",
		"Пользовательнице": "", "Отель": "", "УЧИТЕЛЬ": "",
		"Договор": "", "Иностранный пользователь": "", "abcтель": "",
	} {
		if got := SuffixBase(base); got != want {
			t.Errorf("%q: got %q, want %q", base, got, want)
		}
	}
}

func TestFindFormsExplicitSynonymIsIndependentBase(t *testing.T) {
	male := Term{ID: "u", Name: "Пользователь", Variants: []Variant{{"Пользовательница", "synonym"}}}
	got := FindForms([]Term{male})("Для пользовательницы и пользовательниц")
	if len(got) != 2 || got[0].Base != "Пользовательница" || got[0].Rule != "declension" || got[0].Review || got[1].Review {
		t.Fatal(got)
	}
	other := Term{ID: "v", Name: "Клиент", Variants: []Variant{{"пользовательница", "synonym"}}}
	if got = FindForms([]Term{male, other})("пользовательницы"); len(got) != 2 || !got[0].Review || !got[1].Review {
		t.Fatal(got)
	}
}

func TestFindFormsPreferCompletePhraseAndPreserveHorizontalSpace(t *testing.T) {
	find := FindForms([]Term{
		{ID: "a", Name: "Генеральный подрядчик"},
		{ID: "b", Name: "Подрядчик"},
		{ID: "c", Name: "Роль подрядчика"},
		{ID: "d", Name: "Оплата услуг подрядчика"},
	})
	text := "😀 Генеральному\t  подрядчику, генеральным\u00a0подрядчиком. Роль подрядчика. Оплата услуг подрядчика. Подрядчику."
	got := find(text)
	if len(got) != 3 || got[0].Text != "Генеральному\t  подрядчику" || got[1].Text != "генеральным\u00a0подрядчиком" || got[2].Text != "Подрядчику" {
		t.Fatal(got)
	}
	for _, m := range got {
		if string([]rune(text)[m.Start:m.End]) != m.Text {
			t.Error(m)
		}
	}
}

func TestFindFormsIgnoresUnsupportedBases(t *testing.T) {
	find := FindForms([]Term{
		{ID: "s", Name: "снт"},
		{ID: "r", Name: "РосРеестр"},
		{ID: "l", Name: "eдокумент"},
		{ID: "n", Name: "Пользователь", Variants: []Variant{{"договор", "guess"}}},
	})
	if got := find("снтам, РосРеестру, eдокументу, договора, пользовательский"); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestKnownPhraseProtectsPunctuationInsideLabel(t *testing.T) {
	find := FindForms([]Term{{ID: "a", Name: "Роль (подрядчика)"}, {ID: "b", Name: "Подрядчик"}})
	got := find("Роль (подрядчика) и адрес подрядчика")
	if len(got) != 1 || got[0].Start != 26 {
		t.Fatal(got)
	}
}

func TestFindFormsRespectsLiteralAliasDelimiters(t *testing.T) {
	find := FindForms([]Term{
		{ID: "a", Name: "Документ", Variants: []Variant{{"№ договора", "spelling"}, {"«договора»", "spelling"}}},
		{ID: "b", Name: "Договор"},
	})
	text := "😀 № договора, «договора», (Договора), №договора, №\nдоговора."
	got := find(text)
	if len(got) != 3 || got[0].Text != "Договора" || got[1].Start != 39 || got[2].Start != 51 {
		t.Fatal(got)
	}
}
