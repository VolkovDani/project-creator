package projectchat

import (
	"errors"
	"reflect"
	"testing"
)

func testEvidence() Evidence {
	start, end := 0, 17
	return Evidence{Ref: requirementRef("p", "r", 2, &[2]int{start, end}), Quote: "Approval required", Start: &start, End: &end, Status: EvidenceCurrent}
}

func TestValidateAnswerCitations(t *testing.T) {
	ev := testEvidence()
	input := Answer{Facts: []Fact{{Text: "Approval is required.", EvidenceIDs: []string{"E1"}}}, Conclusions: []string{"Allow more time"}}
	got, err := ValidateAnswer(input, map[string]Evidence{"E1": ev})
	if err != nil || got.Status != ProposalStatus || len(got.Facts) != 1 || !reflect.DeepEqual(got.Facts[0].Evidence, []Evidence{ev}) ||
		!reflect.DeepEqual(got.Conclusions, input.Conclusions) {
		t.Fatalf("answer %+v %v", got, err)
	}
	*got.Facts[0].Evidence[0].Start = 9
	if *ev.Start != 0 {
		t.Fatal("validated copy aliases input")
	}
	for _, ids := range [][]string{{"E1", "E9"}, {""}, {"  "}, {"E1", " E1"}, {"other-run"}} {
		input.Facts[0].EvidenceIDs = ids
		if got, err := ValidateAnswer(input, map[string]Evidence{"E1": ev}); !errors.Is(err, ErrInvalidCitation) || len(got.Facts) != 0 {
			t.Fatalf("ids %v: %+v %v", ids, got, err)
		}
	}
	for _, mutate := range []func(*Evidence){
		func(e *Evidence) { e.Status = EvidenceUnavailable },
		func(e *Evidence) { e.Ref.URL = "https://evil.example/forged" },
		func(e *Evidence) { e.Ref.Version = 0 },
		func(e *Evidence) { e.Quote = " " },
		func(e *Evidence) { e.End = nil },
	} {
		bad := cloneEvidence(ev)
		mutate(&bad)
		input.Facts[0].EvidenceIDs = []string{"E1"}
		if got, err := ValidateAnswer(input, map[string]Evidence{"E1": bad}); !errors.Is(err, ErrInvalidCitation) || len(got.Facts) != 0 {
			t.Fatalf("invalid evidence %+v: %+v %v", bad, got, err)
		}
	}
}

func TestValidateConclusionOnly(t *testing.T) {
	got, err := ValidateAnswer(Answer{Conclusions: []string{"Insufficient evidence"}}, nil)
	if err != nil || len(got.Facts) != 0 || len(got.Conclusions) != 1 || got.Status != ProposalStatus {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err = ValidateAnswer(Answer{}, nil); !errors.Is(err, ErrInvalidAnswer) {
		t.Fatal(err)
	}
	if _, err = ValidateAnswer(Answer{Facts: []Fact{{Text: " ", EvidenceIDs: []string{"E1"}}}}, map[string]Evidence{"E1": testEvidence()}); !errors.Is(err, ErrInvalidAnswer) {
		t.Fatal(err)
	}
}

func TestValidateAnswerIgnoresSuppliedProvenance(t *testing.T) {
	ev := testEvidence()
	forged := cloneEvidence(ev)
	forged.Ref.URL = "https://evil.example"
	got, err := ValidateAnswer(Answer{Facts: []Fact{{Text: "Claim", EvidenceIDs: []string{"E1"}, Evidence: []Evidence{forged}}}}, map[string]Evidence{"E1": ev})
	if err != nil || len(got.Facts[0].Evidence) != 1 || got.Facts[0].Evidence[0].Ref.URL != ev.Ref.URL {
		t.Fatalf("untrusted provenance accepted: %+v %v", got, err)
	}
	ev.Status = EvidenceStale
	if _, err = ValidateAnswer(Answer{Facts: []Fact{{Text: "Claim", EvidenceIDs: []string{"E1"}}}}, map[string]Evidence{"E1": ev}); !errors.Is(err, ErrInvalidCitation) {
		t.Fatal(err)
	}
}
