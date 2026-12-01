package testcaseassistant

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

type Mode string

const (
	DraftMode     Mode = "draft"
	ReviewMode    Mode = "review"
	PromptVersion      = "test-case-assistant-v1"
)

var (
	ErrBasisChanged = errors.New("test case or effective source changed")
	ErrUnavailable  = errors.New("test case assistant unavailable")
)

type Request struct {
	Workspace, ProjectID  string
	CaseID, RequirementID string
	Behavior, Locale      string
	Mode                  Mode
}

type ModelInput struct {
	Mode     Mode   `json:"mode"`
	Locale   string `json:"locale"`
	Behavior string `json:"behavior"`
	Basis    Basis  `json:"basis"`
}

type Result struct {
	Draft      *Draft  `json:"draft"`
	Review     *Report `json:"review"`
	Provenance string  `json:"-"`
}

// BasisReader loads authoritative source and case snapshots after resolving
// the workspace/project scope. Only effective source text may be returned.
type BasisReader interface {
	Load(context.Context, Request) (Basis, error)
}

type Generator interface {
	TestCaseAssistantProfile() string
	GenerateTestCaseAssistance(context.Context, ModelInput) (Result, error)
}

type Scope struct{ Workspace, ProjectID string }

type Cache interface {
	Get(context.Context, Scope, string) (Result, bool, error)
	Save(context.Context, Scope, string, Result) error
}

type Service struct {
	reader BasisReader
	model  Generator
	cache  Cache
}

func New(reader BasisReader, model Generator, cache Cache) *Service {
	return &Service{reader: reader, model: model, cache: cache}
}

func (s *Service) Run(ctx context.Context, request Request) (Result, error) {
	if s == nil || s.model == nil || s.cache == nil || !validRequest(request) {
		return Result{}, ErrUnavailable
	}
	basis, err := s.reader.Load(ctx, request)
	if err != nil {
		return Result{}, err
	}
	if request.Mode == ReviewMode && len(basis.Sources) == 0 {
		return reviewWithoutEffectiveSources(basis), nil
	}
	profile := s.model.TestCaseAssistantProfile()
	key := cacheKey(request, basis, profile)
	scope := Scope{request.Workspace, request.ProjectID}
	result, reused, err := s.cache.Get(ctx, scope, key)
	if err != nil {
		return Result{}, err
	}
	if !reused {
		result, err = s.model.GenerateTestCaseAssistance(ctx, ModelInput{
			Mode: request.Mode, Locale: request.Locale, Behavior: request.Behavior, Basis: basis,
		})
		if err != nil {
			return Result{}, err
		}
	}
	if err := validateResult(request.Mode, result, basis); err != nil {
		return Result{}, err
	}
	current, err := s.reader.Load(ctx, request)
	if err != nil {
		return Result{}, err
	}
	if cacheKey(request, current, profile) != key {
		return Result{}, ErrBasisChanged
	}
	if !reused {
		if err := s.cache.Save(ctx, scope, key, result); err != nil {
			return Result{}, err
		}
	}
	result.Provenance = PromptVersion + ":" + profile
	return result, nil
}

func validRequest(r Request) bool {
	if r.Workspace == "" || r.ProjectID == "" || (r.Locale != "en" && r.Locale != "ru") {
		return false
	}
	switch r.Mode {
	case DraftMode:
		return r.RequirementID != "" || strings.TrimSpace(r.Behavior) != ""
	case ReviewMode:
		return r.CaseID != ""
	}
	return false
}

func validateResult(mode Mode, result Result, basis Basis) error {
	if mode == DraftMode && result.Draft != nil && result.Review == nil {
		return ValidateDraft(*result.Draft, basis.Sources)
	}
	if mode == ReviewMode && result.Review != nil && result.Draft == nil {
		return Validate(*result.Review, basis)
	}
	return ErrInvalidReport
}

func cacheKey(request Request, basis Basis, profile string) string {
	data, _ := json.Marshal(struct {
		Request         Request
		Basis           Basis
		Profile         string
		PromptVersion   string
		EffectiveEpochs map[string]int
	}{request, basis, profile, PromptVersion, basis.EffectiveEpochs})
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}
