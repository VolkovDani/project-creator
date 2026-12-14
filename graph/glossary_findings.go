package graph

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"

	"github.com/VolkovDani/project-creator/internal/glossary"
	"github.com/VolkovDani/project-creator/internal/projectaccess"
	graphql "github.com/graph-gophers/graphql-go"
)

const initialOccurrenceCount = 20

func findingScope(ctx context.Context, p string) string {
	principal, _ := projectaccess.FromContext(ctx)
	return principal.CursorScope(workspace(ctx)) + "\x00" + p
}

func (r *Resolver) findings(ctx context.Context, p string, filter glossary.FindingFilter) ([]glossary.Finding, error) {
	tx, err := r.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, errors.New("glossary unavailable")
	}
	defer tx.Rollback()
	result, err := glossary.Findings(ctx, tx, workspace(ctx), p, filter)
	if err != nil {
		return nil, errors.New("glossary unavailable")
	}
	addCacheDependency(ctx, "project:"+p+":requirements")
	addCacheDependency(ctx, "project:"+p+":glossary")
	return result, nil
}

func occurrencePage(f glossary.Finding, scope string, limit int) *GlossaryOccurrencePage {
	out := &GlossaryOccurrencePage{PageInfo: &PageInfo{HasNextPage: f.Count > limit}}
	for _, o := range f.Occurrences[:min(len(f.Occurrences), limit)] {
		out.Items = append(out.Items, &GlossaryOccurrence{
			ID:       graphql.ID(fmt.Sprintf("%s:%d:%d:%d", o.SourceID, o.SourceVersion, o.Start, o.End)),
			SourceId: graphql.ID(o.SourceID), SourceVersion: int32(o.SourceVersion), Start: int32(o.Start), End: int32(o.End), Text: o.Text,
			Before: o.Before, After: o.After, BeforeTruncated: o.BeforeTruncated, AfterTruncated: o.AfterTruncated,
		})
	}
	if scope != "" && len(out.Items) > 0 {
		last := out.Items[len(out.Items)-1]
		cursor := encodeConnectionCursor("glossary-occurrences", scope+"\x00"+f.ID, strconv.Itoa(int(last.Start)), string(last.SourceId))
		out.PageInfo.EndCursor = &cursor
	}
	return out
}

func candidateResult(f glossary.Finding, scope string) *GlossaryCandidate {
	limit := initialOccurrenceCount
	if scope == "" {
		limit = f.Count
	}
	page := occurrencePage(f, scope, limit)
	first := page.Items[0]
	out := &GlossaryCandidate{ID: graphql.ID(f.ID), Kind: f.Kind, Status: f.Status, TermId: graphql.ID(f.TermID), TermVersion: int32(f.TermVersion),
		Name: f.Name, Spelling: f.Spelling, Base: f.Base, Rule: f.Rule, OccurrenceCount: int32(f.Count), Occurrences: page.Items, PageInfo: page.PageInfo,
		// The first occurrence remains available to older GraphQL clients.
		SourceId: first.SourceId, SourceVersion: first.SourceVersion, Before: first.Before, After: first.After,
		BeforeTruncated: first.BeforeTruncated, AfterTruncated: first.AfterTruncated, Start: first.Start, End: first.End}
	if f.Kind != "form" {
		out.Abbreviation = f.Spelling
	}
	if f.Rule == "suffix" {
		out.RelatedName = glossary.SuffixBase(f.Base)
	}
	return out
}

func (r *Resolver) GlossaryCandidates(ctx context.Context, a GlossaryCandidatesArgs) (*GlossaryCandidatePage, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	if a.Offset < 0 || a.Limit < 1 || a.Limit > 100 {
		return nil, errors.New("invalid pagination")
	}
	p := string(a.ProjectId)
	fs, err := r.findings(ctx, p, glossary.FindingFilter{Limit: initialOccurrenceCount})
	if err != nil {
		return nil, err
	}
	start := min(len(fs), int(a.Offset))
	end := min(len(fs), start+int(a.Limit))
	out := &GlossaryCandidatePage{HasMore: end < len(fs)}
	for _, f := range fs[start:end] {
		out.Items = append(out.Items, candidateResult(f, findingScope(ctx, p)))
	}
	return out, nil
}

func (r *Resolver) GlossaryCandidatesConnection(ctx context.Context, a GlossaryCandidatesConnectionArgs) (*GlossaryMatchesPage, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	p := string(a.ProjectId)
	filter := glossary.FindingFilter{Limit: initialOccurrenceCount}
	if a.TermId != nil {
		if *a.TermId == "" {
			return nil, errors.New("invalid glossary term")
		}
		filter.TermID = string(*a.TermId)
	}
	scope := findingScope(ctx, p)
	listScope := scope + "\x00" + filter.TermID
	size, cursor, err := glossaryPageArgs("findings", listScope, a.First, a.After)
	if err != nil {
		return nil, err
	}
	fs, err := r.findings(ctx, p, filter)
	if err != nil {
		return nil, err
	}
	out := &GlossaryMatchesPage{PageInfo: &PageInfo{}}
	for _, f := range fs {
		if f.Spelling < cursor.Key || f.Spelling == cursor.Key && f.ID <= cursor.ID {
			continue
		}
		if len(out.Items) == size {
			out.PageInfo.HasNextPage = true
			break
		}
		out.Items = append(out.Items, candidateResult(f, scope))
		c := encodeConnectionCursor("findings", listScope, f.Spelling, f.ID)
		out.PageInfo.EndCursor = &c
	}
	return out, nil
}

func (r *Resolver) GlossaryOccurrences(ctx context.Context, a GlossaryOccurrencesArgs) (*GlossaryOccurrencePage, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	p := string(a.ProjectId)
	scope := findingScope(ctx, p)
	if len(a.FindingId) != 64 {
		return nil, errors.New("invalid finding")
	}
	size, c, err := glossaryPageArgs("glossary-occurrences", scope+"\x00"+string(a.FindingId), a.First, a.After)
	if err != nil {
		return nil, err
	}
	filter := glossary.FindingFilter{ID: string(a.FindingId), Limit: size}
	if a.After != nil {
		start, err := strconv.Atoi(c.Key)
		if err != nil || start < 0 {
			return nil, errors.New("invalid pagination cursor")
		}
		filter.After = glossary.Position{SourceID: c.ID, Start: start}
	}
	fs, err := r.findings(ctx, p, filter)
	if err != nil {
		return nil, err
	}
	if len(fs) == 0 {
		return &GlossaryOccurrencePage{PageInfo: &PageInfo{}}, nil
	}
	return occurrencePage(fs[0], scope, size), nil
}

func (r *Resolver) ReviewGlossaryForm(ctx context.Context, a ReviewGlossaryFormArgs) (*ReviewGlossaryFormPayload, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	in := a.Input
	d := glossary.FormDecision{FindingID: string(in.FindingId), TermID: string(in.TermId), TermVersion: int(in.TermVersion), Action: in.Action}
	if in.SourceId != nil || in.SourceVersion != nil || in.Start != nil || in.End != nil {
		if in.SourceId == nil || in.SourceVersion == nil || in.Start == nil || in.End == nil || *in.SourceId == "" || *in.SourceVersion < 1 || *in.Start < 0 || *in.End <= *in.Start {
			return nil, errors.New("invalid occurrence")
		}
		d.Position = glossary.Position{SourceID: string(*in.SourceId), SourceVersion: int(*in.SourceVersion), Start: int(*in.Start), End: int(*in.End)}
	}
	saved, err := glossary.ReviewForm(ctx, r.DB, workspace(ctx), string(in.ProjectId), d)
	if err != nil {
		return nil, errors.New("glossary unavailable")
	}
	out := &ReviewGlossaryFormPayload{Saved: saved}
	if !saved {
		out.FieldErrors = []*FieldError{{Path: []string{"input", "findingId"}, Code: "CONFLICT", MessageKey: "validation.conflict"}}
	} else {
		addCacheDependency(ctx, "project:"+string(in.ProjectId)+":glossary")
	}
	return out, nil
}
