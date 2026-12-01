package testcaseassistant

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestReleaseRuleFixturePassages(t *testing.T) {
	raw, err := os.ReadFile("testdata/release-rules.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Sources []struct {
			ID       string
			Version  int
			Text     string
			Passages []struct {
				ID         string
				Start, End int
				Quote      string
			}
		}
		Scenarios []struct {
			ID        string
			Effective map[string]int
			Findings  []struct{ Citations []string }
		}
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	evidence := make(map[string]Citation)
	for _, source := range fixture.Sources {
		for _, passage := range source.Passages {
			citation := Citation{source.ID, source.Version, passage.Start, passage.End, passage.Quote}
			if !citation.matches(Snapshot{source.ID, source.Version, source.Text}) {
				t.Fatalf("invalid fixture passage %s", passage.ID)
			}
			evidence[passage.ID] = citation
		}
	}
	for _, scenario := range fixture.Scenarios {
		for _, finding := range scenario.Findings {
			for _, id := range finding.Citations {
				citation, ok := evidence[id]
				if !ok || scenario.Effective[citation.RequirementID] != citation.Version {
					t.Fatalf("%s cites %s outside its effective corpus", scenario.ID, id)
				}
			}
		}
	}
}

func TestReportRejectsFabricatedEvidenceAndFieldReferences(t *testing.T) {
	source := Snapshot{"rule", 2, "📋 Два дня"}
	valid := Citation{"rule", 2, 2, 9, "Два дня"}
	basis := Basis{Sources: []Snapshot{source}, Fields: map[string]string{"step": "Submit request", "criterion": "Release immediately"}}
	report := Report{Findings: []Finding{{
		Status: Discrepancy, FieldID: "criterion", FieldQuote: "Release immediately",
		OtherFieldID: "step", OtherFieldQuote: "Submit request", Proposal: "Submit request",
		Citations: []Citation{valid},
	}}}
	if err := Validate(report, basis); err != nil {
		t.Fatal(err)
	}
	for _, modify := range []func(*Finding){
		func(f *Finding) { f.Citations[0].Version = 1 },
		func(f *Finding) { f.Citations[0].Start = 3 },
		func(f *Finding) { f.Citations[0].Quote = strings.ToLower(valid.Quote) },
		func(f *Finding) { f.FieldID = "unrelated" },
		func(f *Finding) { f.OtherFieldQuote = "fabricated text" },
		func(f *Finding) { f.Citations = nil },
		func(f *Finding) { f.Status = MissingEvidence; f.Proposal = ""; f.Question = "Which rule applies?" },
	} {
		finding := report.Findings[0]
		finding.Citations = []Citation{valid}
		modify(&finding)
		if Validate(Report{Findings: []Finding{finding}}, basis) == nil {
			t.Fatalf("accepted invalid finding %+v", finding)
		}
	}
}
