package gitlabreview

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/VolkovDani/project-creator/internal/analysis"
	"github.com/VolkovDani/project-creator/internal/gitlabreader"
)

var errAnalysis = errors.New("GitLab issue analysis failed")

type baseline struct {
	Sources     []analysis.Source
	Identifiers map[string]string
}

func (s *Service) baseline(ctx context.Context, p string) (baseline, error) {
	b := baseline{Identifiers: map[string]string{}}
	rows, err := s.db.QueryContext(ctx, `SELECT r.id,coalesce(r.identifier,''),v.version,v.text
 FROM active_requirements r
 JOIN requirement_effective_revisions e ON (e.workspace,e.project_id,e.requirement_id)=(r.workspace,r.project_id,r.id)
 JOIN requirement_text_revisions v ON v.requirement_id=r.id AND v.version=e.version
 JOIN requirement_classifications c ON c.requirement_id=r.id AND c.revision=e.classification_revision AND c.text_version=v.version
 WHERE r.workspace=$1 AND r.project_id=$2 AND c.status='confirmed'
 AND c.semantic_type IN ('business_requirement','business_rule') ORDER BY r.id`, s.owner, p)
	if err != nil {
		return b, err
	}
	defer rows.Close()
	for rows.Next() {
		var src analysis.Source
		var label string
		if err := rows.Scan(&src.ID, &label, &src.Version, &src.Text); err != nil {
			return b, err
		}
		b.Sources = append(b.Sources, src)
		b.Identifiers[src.ID] = label
	}
	return b, rows.Err()
}

func input(issue gitlabreader.Issue) analysis.GitLabInput {
	in := analysis.GitLabInput{Title: issue.Title, Description: issue.Description, Labels: issue.Labels}
	for _, note := range issue.Notes {
		in.Notes = append(in.Notes, analysis.GitLabNote{ID: note.ID, Body: note.Body})
	}
	return in
}

func (s *Service) infer(ctx context.Context, p, key string, in analysis.GitLabInput) (analysis.GitLabResult, error) {
	var result analysis.GitLabResult
	digest := hash(s.scope(p), s.sources, key, s.cfg.Model.GitLabProfile(), in)
	var raw []byte
	var created time.Time
	err := s.db.QueryRowContext(ctx, `SELECT result,created_at FROM gitlab_review_cache
 WHERE workspace=$1 AND project_id=$2 AND cache_key=$3`, s.owner, p, digest).Scan(&raw, &created)
	if err == nil && (s.ttl == 0 || time.Since(created) < s.ttl) {
		err = json.Unmarshal(raw, &result)
		return result, err
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return result, err
	}
	result, err = s.cfg.Model.AnalyzeGitLab(ctx, in)
	if err != nil {
		return result, errors.Join(errAnalysis, err)
	}
	raw, err = json.Marshal(result)
	if err != nil {
		return result, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO gitlab_review_cache(workspace,project_id,cache_key,result)
 VALUES($1,$2,$3,$4) ON CONFLICT(workspace,project_id,cache_key)
 DO UPDATE SET result=excluded.result,created_at=clock_timestamp()`, s.owner, p, digest, raw)
	return result, err
}

type inference func(analysis.GitLabInput) (analysis.GitLabResult, error)

// Extract once for large projects. Each comparison can rule out proposals
// already covered elsewhere, even if the same issue also has conflicts.
func compare(in analysis.GitLabInput, call inference) (analysis.GitLabResult, error) {
	const size = 4
	if len(in.Requirements) <= size {
		result, err := call(in)
		if len(in.Requirements) == 0 || !errors.Is(err, analysis.ErrGitLabBatchTooLarge) {
			return result, err
		}
	}
	rules := in.Requirements
	in.Requirements = nil
	result, err := call(in)
	if err != nil {
		return result, err
	}
	in.CompareOnly = true
	in.Candidates = result.Proposals
	covered := map[int]bool{}
	questions := []string{}
	if result.Question != "" {
		questions = append(questions, result.Question)
	}
	var batch func([]analysis.Source) error
	batch = func(part []analysis.Source) error {
		in.Requirements = part
		r, err := call(in)
		if errors.Is(err, analysis.ErrGitLabBatchTooLarge) && len(part) > 1 {
			mid := len(part) / 2
			if err := batch(part[:mid]); err != nil {
				return err
			}
			return batch(part[mid:])
		}
		if err != nil {
			return err
		}
		result.Conflicts = append(result.Conflicts, r.Conflicts...)
		if r.Question != "" && !slices.Contains(questions, r.Question) {
			questions = append(questions, r.Question)
		}
		for _, index := range r.Covered {
			covered[index] = true
		}
		return nil
	}
	for part := range slices.Chunk(rules, size) {
		if err := batch(part); err != nil {
			return analysis.GitLabResult{}, err
		}
	}
	result.Question = strings.Join(questions, "\n")
	result.Proposals = nil
	for i, candidate := range in.Candidates {
		if !covered[i] {
			result.Proposals = append(result.Proposals, candidate)
		}
	}
	return result, nil
}

type Conflict struct {
	analysis.GitLabConflict
	Identifier, URL string
	Version         int
}
type Proposal struct {
	analysis.GitLabProposal
	ID, Status, URL string
}
type Report struct {
	CanDecide                                           bool   `json:"-"`
	CommentURL                                          string `json:"-"`
	CommentText                                         string `json:"-"`
	ID, Issue, Title, URL, UpdatedAt, Verdict, Question string
	CheckedAt                                           time.Time
	SourceHash, Profile, BaselineHash                   string
	Conflicts                                           []Conflict
	Proposals                                           []Proposal
}

func (s *Service) analyze(ctx context.Context, p, key string, issue gitlabreader.Issue, b baseline, started time.Time) (int32, error) {
	in := input(issue)
	report := Report{Issue: key, Title: issue.Title, URL: issue.URL, UpdatedAt: issue.UpdatedAt,
		SourceHash: hash(in), Profile: s.cfg.Model.GitLabProfile(), BaselineHash: hash(b), Verdict: "compatible"}
	in.Requirements = b.Sources
	result, err := compare(in, func(in analysis.GitLabInput) (analysis.GitLabResult, error) {
		in.Identifiers = map[string]string{}
		for _, src := range in.Requirements {
			if label := b.Identifiers[src.ID]; label != "" {
				in.Identifiers[src.ID] = label
			}
		}
		return s.infer(ctx, p, key, in)
	})
	if err != nil {
		return 0, err
	}
	report.Question = result.Question
	switch {
	case len(b.Sources) == 0:
		report.Verdict = "no_baseline"
	case len(result.Conflicts) > 0:
		report.Verdict = "collision"
	case result.Question != "":
		report.Verdict = "insufficient"
	}
	urls := map[int64]string{0: issue.URL}
	for _, n := range issue.Notes {
		urls[n.ID] = n.URL
	}
	versions := map[string]int{}
	for _, src := range b.Sources {
		versions[src.ID] = src.Version
	}
	for _, c := range result.Conflicts {
		report.Conflicts = append(report.Conflicts, Conflict{GitLabConflict: c, Identifier: b.Identifiers[c.RequirementID], Version: versions[c.RequirementID], URL: urls[c.NoteID]})
	}
	seen := map[string]bool{}
	for _, draft := range result.Proposals {
		id := hash(s.owner, p, s.cfg.Origin, key, draft.NoteID, draft.Quote, strings.TrimSpace(draft.Text))
		if seen[id] {
			continue
		}
		seen[id] = true
		report.Proposals = append(report.Proposals, Proposal{GitLabProposal: draft, ID: id, Status: "pending_review", URL: urls[draft.NoteID]})
	}
	return s.save(ctx, p, report, started)
}
