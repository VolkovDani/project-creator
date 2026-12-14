package testcaseimpact

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/VolkovDani/project-creator/internal/infermeta"
)

const ImpactPromptVersion = "test-case-impact-v1"

var ErrStale = errors.New("test case impact basis changed")
var ErrInvalidProposal = errors.New("invalid test case impact proposal")

type ScanCase struct {
	ID, Title, Role, State, Preconditions string
	Revision                              int
	Linked                                bool
	Fields                                map[string]string
}

type ScanBasis struct {
	Activation          Activation
	Previous, Effective string
	Cases               []ScanCase
	Incomplete          bool
}

type CaseScanInput struct {
	Locale              string
	Activation          Activation
	Previous, Effective string
	Case                ScanCase
}

type ModelEdit struct {
	FieldID   string     `json:"fieldId"`
	Before    string     `json:"before"`
	After     string     `json:"after"`
	Reason    string     `json:"reason"`
	Citations []Citation `json:"citations"`
}

type ScanReader interface {
	Load(context.Context, Scope, string) (ScanBasis, error)
}

type ImpactGenerator interface {
	TestCaseImpactProfile() string
	ReviewTestCaseImpact(context.Context, CaseScanInput) ([]ModelEdit, error)
}

type Scanner struct {
	reader ScanReader
	store  *Store
	search *EmbeddingSearch
	model  ImpactGenerator
	ttl    time.Duration
}

func NewScanner(reader ScanReader, store *Store, search *EmbeddingSearch, model ImpactGenerator, ttl time.Duration) *Scanner {
	return &Scanner{reader: reader, store: store, search: search, model: model, ttl: ttl}
}

func impactKey(scope Scope, basis ScanBasis, profile, embedding, locale string) string {
	data, _ := json.Marshal(struct {
		Scope                                     Scope
		Basis                                     ScanBasis
		Profile, Embedding, Locale, PromptVersion string
	}{scope, basis, profile, embedding, locale, ImpactPromptVersion})
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func validatedEdit(input CaseScanInput, item ModelEdit) (Edit, error) {
	original, found := input.Case.Fields[item.FieldID]
	if !found || item.Before != original || strings.TrimSpace(item.After) == "" ||
		item.After == item.Before || strings.TrimSpace(item.Reason) == "" {
		return Edit{}, ErrInvalidProposal
	}
	var old, new bool
	for _, c := range item.Citations {
		if c.RequirementID != input.Activation.RequirementID {
			return Edit{}, ErrInvalidProposal
		}
		switch c.Version {
		case input.Activation.PreviousVersion:
			if !quotedRange(input.Previous, c) {
				return Edit{}, ErrInvalidProposal
			}
			old = old || !strings.Contains(input.Effective, c.Quote)
		case input.Activation.EffectiveVersion:
			if !quotedRange(input.Effective, c) {
				return Edit{}, ErrInvalidProposal
			}
			new = new || !strings.Contains(input.Previous, c.Quote)
		default:
			return Edit{}, ErrInvalidProposal
		}
	}
	if !old || !new {
		return Edit{}, ErrInvalidProposal
	}
	return Edit{
		Proposal: Proposal{
			CaseID: input.Case.ID, CaseRevision: input.Case.Revision, FieldID: item.FieldID,
			Before: item.Before, After: item.After, Activation: input.Activation, Citations: item.Citations,
		},
		CaseTitle: input.Case.Title, Role: input.Case.Role, State: input.Case.State,
		Preconditions: input.Case.Preconditions, Reason: item.Reason,
	}, nil
}

func quotedRange(text string, cite Citation) bool {
	points := []rune(text)
	return cite.Start >= 0 && cite.End > cite.Start && cite.End <= len(points) &&
		strings.TrimSpace(cite.Quote) != "" && string(points[cite.Start:cite.End]) == cite.Quote
}

func (s *Scanner) Run(ctx context.Context, scope Scope, requirementID, locale string) (*Report, error) {
	if s == nil || s.model == nil || (locale != "en" && locale != "ru") {
		return nil, ErrUnavailable
	}
	basis, err := s.reader.Load(ctx, scope, requirementID)
	if err != nil {
		return nil, err
	}
	modelProfile := s.model.TestCaseImpactProfile()
	var embeddingProfile string
	if s.search != nil {
		embeddingProfile, _ = s.search.Profile(ctx, scope)
	}
	key := impactKey(scope, basis, modelProfile, embeddingProfile, locale)
	ensureCurrent := func() error {
		current, err := s.reader.Load(ctx, scope, requirementID)
		if err != nil {
			return err
		}
		if impactKey(scope, current, modelProfile, embeddingProfile, locale) != key {
			return ErrStale
		}
		return nil
	}
	if cached, err := s.store.LookupReport(ctx, scope, key, s.ttl); err != nil {
		return nil, err
	} else if cached != nil {
		return cached, ensureCurrent()
	}

	report := Report{Activation: basis.Activation, Incomplete: basis.Incomplete,
		GeneratorProfile: modelProfile, EmbeddingProfile: embeddingProfile, PromptVersion: ImpactPromptVersion}
	ids, incomplete, err := s.findCandidates(ctx, scope, basis)
	if err != nil {
		return nil, err
	}
	report.Incomplete = report.Incomplete || incomplete
	cases := make(map[string]ScanCase, len(basis.Cases))
	for _, item := range basis.Cases {
		cases[item.ID] = item
	}

	ctx = infermeta.With(ctx, infermeta.TestCaseImpact)
	const maxReviewed = 12
	for i, id := range ids {
		item := cases[id]
		summary := CaseSummary{ID: id, Title: item.Title}
		report.Candidates = append(report.Candidates, summary)
		if i >= maxReviewed {
			report.Incomplete = true
			continue
		}
		if err := ensureCurrent(); err != nil {
			return nil, err
		}
		input := CaseScanInput{Locale: locale, Activation: basis.Activation, Previous: basis.Previous, Effective: basis.Effective, Case: item}
		output, err := s.model.ReviewTestCaseImpact(ctx, input)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			report.Incomplete = true
			continue
		}
		edits, valid := scanEdits(input, output)
		if !valid {
			report.Incomplete = true
			continue
		}
		report.Examined = append(report.Examined, summary)
		report.Edits = append(report.Edits, edits...)
	}
	if err := ensureCurrent(); err != nil {
		return nil, err
	}
	if !report.Incomplete {
		report.CacheKey = key
	}
	return s.store.SaveReport(ctx, scope, report)
}

func scanEdits(input CaseScanInput, items []ModelEdit) ([]Edit, bool) {
	seen := make(map[string]bool, len(items))
	out := make([]Edit, 0, len(items))
	for _, item := range items {
		edit, err := validatedEdit(input, item)
		if err != nil || seen[item.FieldID] {
			return nil, false
		}
		seen[item.FieldID] = true
		out = append(out, edit)
	}
	return out, true
}

func (s *Scanner) findCandidates(ctx context.Context, scope Scope, basis ScanBasis) ([]string, bool, error) {
	if s.search == nil {
		var linked []string
		for _, c := range basis.Cases {
			if c.Linked {
				linked = append(linked, c.ID)
			}
		}
		return linked, len(linked) < len(basis.Cases), nil
	}
	items := make([]CaseForEmbedding, 0, len(basis.Cases))
	for _, c := range basis.Cases {
		fields := make([]string, 0, len(c.Fields))
		keys := make([]string, 0, len(c.Fields))
		for key := range c.Fields {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		for _, key := range keys {
			fields = append(fields, c.Fields[key])
		}
		items = append(items, CaseForEmbedding{CaseID: c.ID, Linked: c.Linked, Fields: fields})
	}
	return s.search.Rank(ctx, scope, basis.Previous, basis.Effective, items, 0.56, 12)
}
