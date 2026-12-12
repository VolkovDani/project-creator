package graph

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/VolkovDani/project-creator/internal/glossary"
	graphql "github.com/graph-gophers/graphql-go"
)

func glossaryTerm(t glossary.Term) *GlossaryTerm {
	v := &GlossaryTerm{ID: graphql.ID(t.ID), Name: t.Name, Definition: t.Definition, Context: t.Context, Version: int32(t.Version), SourceId: graphql.ID(t.SourceID), SourceVersion: int32(t.SourceVersion), UpdatedAt: t.UpdatedAt, CreatedAt: t.CreatedAt}
	for _, a := range t.Variants {
		v.Variants = append(v.Variants, &GlossaryVariant{Text: a.Text, Kind: a.Kind})
	}
	return v
}
func (r *Resolver) GlossaryTermsByIds(ctx context.Context, args GlossaryTermsByIdsArgs) ([]*GlossaryTerm, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	if len(args.Ids) < 1 || len(args.Ids) > 100 {
		return nil, errors.New("invalid glossary term IDs")
	}
	ids := make([]string, len(args.Ids))
	for i, id := range args.Ids {
		ids[i] = string(id)
		if strings.TrimSpace(ids[i]) == "" {
			return nil, errors.New("invalid glossary term IDs")
		}
	}
	terms, err := glossary.TermsByIDs(ctx, r.DB, workspace(ctx), string(args.ProjectId), ids)
	if err != nil {
		return nil, errors.New("glossary unavailable")
	}
	out := make([]*GlossaryTerm, 0, len(terms))
	for _, term := range terms {
		out = append(out, glossaryTerm(term))
	}
	return out, nil
}

func (r *Resolver) GlossaryTerms(ctx context.Context, a GlossaryTermsArgs) ([]*GlossaryTerm, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	if a.Limit < 1 || a.Limit > 100 || a.Offset < 0 {
		return nil, errors.New("invalid pagination")
	}
	terms, err := r.termPage(ctx, string(a.ProjectId), a.Search, connectionCursor{}, int(a.Limit), int(a.Offset))
	if err != nil {
		return nil, err
	}
	out := make([]*GlossaryTerm, 0, len(terms))
	for _, term := range terms {
		out = append(out, glossaryTerm(term))
	}
	return out, nil
}

func (r *Resolver) termPage(ctx context.Context, project, search string, after connectionCursor, limit, offset int) ([]glossary.Term, error) {
	tx, err := r.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, errors.New("glossary unavailable")
	}
	defer tx.Rollback()
	terms, err := glossary.TermPage(ctx, tx, workspace(ctx), project, search, after.Key, after.ID, limit, offset)
	if err != nil {
		return nil, errors.New("glossary unavailable")
	}
	addCacheDependency(ctx, "project:"+project+":glossary")
	if search != "" {
		addCacheDependency(ctx, "project:"+project+":requirements")
	}
	return terms, nil
}

func (r *Resolver) SaveGlossaryTerm(ctx context.Context, a SaveGlossaryTermArgs) (*GlossaryPayload, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	in := a.Input
	t := glossary.Term{Name: in.Name, Definition: in.Definition, Context: in.Context, Variants: []glossary.Variant{}}
	if in.ID != nil {
		t.ID = string(*in.ID)
	}
	if in.Version != nil {
		t.Version = int(*in.Version)
	}
	if in.SourceId != nil {
		t.SourceID = string(*in.SourceId)
	}
	if in.SourceVersion != nil {
		t.SourceVersion = int(*in.SourceVersion)
	}
	for _, v := range in.Variants {
		t.Variants = append(t.Variants, glossary.Variant{Text: v.Text, Kind: v.Kind})
	}
	saved, errs, e := glossary.Change(ctx, r.DB, workspace(ctx), string(in.ProjectId), t, false)
	if e != nil {
		return nil, errors.New("glossary unavailable")
	}
	out := &GlossaryPayload{FieldErrors: fieldErrors(errs)}
	if len(errs) == 0 {
		out.Term = glossaryTerm(saved)
	}
	return out, nil
}
func (r *Resolver) DeleteGlossaryTerm(ctx context.Context, a DeleteGlossaryTermArgs) (*DeleteGlossaryPayload, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	_, errs, e := glossary.Change(ctx, r.DB, workspace(ctx), string(a.ProjectId), glossary.Term{ID: string(a.ID), Version: int(a.Version)}, true)
	if e != nil {
		return nil, errors.New("glossary unavailable")
	}
	return &DeleteGlossaryPayload{Deleted: len(errs) == 0}, nil
}
func (r *Resolver) RequirementGlossary(ctx context.Context, a RequirementGlossaryArgs) (*RequirementGlossary, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	w, p := workspace(ctx), string(a.ProjectId)
	tx, e := r.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if e != nil {
		return nil, errors.New("glossary unavailable")
	}
	defer tx.Rollback()
	var source string
	if a.AnalysisId == nil {
		e = tx.QueryRowContext(ctx, `SELECT text FROM active_requirements WHERE workspace=$1 AND project_id=$2 AND id=$3 AND version=$4`, w, p, a.RequirementId, a.Version).Scan(&source)
	} else {
		e = tx.QueryRowContext(ctx, `SELECT s.source->>'text' FROM analysis_sources s JOIN analysis_runs r ON r.id=s.run_id
WHERE r.workspace=$1 AND r.project_id=$2 AND r.id=$3 AND s.requirement_id=$4 AND (s.source->>'version')::int=$5`, w, p, *a.AnalysisId, a.RequirementId, a.Version).Scan(&source)
	}
	if e == sql.ErrNoRows {
		return nil, nil
	}
	if e != nil {
		return nil, errors.New("glossary unavailable")
	}
	terms, e := glossary.List(ctx, tx, w, p)
	if e != nil {
		return nil, errors.New("glossary unavailable")
	}
	out := &RequirementGlossary{Version: a.Version}
	out.Matches = glossaryMatches(glossary.Matches(source, terms))
	for _, finding := range glossary.SourceFindings(source, string(a.RequirementId), int(a.Version), terms) {
		// A historical source must never continue through a live project cursor.
		out.Candidates = append(out.Candidates, candidateResult(finding, ""))
	}
	return out, nil
}
func glossaryMatches(matches []glossary.Match) []*GlossaryMatch {
	var out []*GlossaryMatch
	for _, m := range matches {
		v := &GlossaryMatch{Start: int32(m.Start), End: int32(m.End), Text: m.Text}
		for _, t := range m.Terms {
			v.Terms = append(v.Terms, glossaryTerm(t))
		}
		out = append(out, v)
	}
	return out
}

func glossaryPageArgs(kind, scope string, first *int32, after *string) (int, connectionCursor, error) {
	size, err := connectionSize(first)
	var cursor connectionCursor
	if err == nil && after != nil {
		cursor, err = decodeConnectionCursor(*after, kind, scope)
	}
	return size, cursor, err
}

func (r *Resolver) GlossaryTermsConnection(ctx context.Context, a GlossaryTermsConnectionArgs) (*GlossaryTermsPage, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	w, p := workspace(ctx), string(a.ProjectId)
	scope := w + "\x00" + p + "\x00" + a.Search
	size, c, err := glossaryPageArgs("terms", scope, a.First, a.After)
	if err != nil {
		return nil, err
	}
	terms, err := r.termPage(ctx, p, a.Search, c, size+1, 0)
	if err != nil {
		return nil, err
	}
	out := &GlossaryTermsPage{PageInfo: &PageInfo{HasNextPage: len(terms) > size}}
	for _, term := range terms[:min(len(terms), size)] {
		cursor := encodeConnectionCursor("terms", scope, term.Name, term.ID)
		out.Items = append(out.Items, glossaryTerm(term))
		out.PageInfo.EndCursor = &cursor
	}
	return out, nil
}

func (r *Resolver) GlossaryMentions(ctx context.Context, a GlossaryMentionsArgs) (*GlossaryMentionPage, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	w, p, id := workspace(ctx), string(a.ProjectId), string(a.TermId)
	scope := w + "\x00" + p + "\x00" + id
	size, c, err := glossaryPageArgs("mentions", scope, a.First, a.After)
	if err != nil {
		return nil, err
	}
	tx, err := r.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, errors.New("glossary unavailable")
	}
	defer tx.Rollback()
	terms, err := glossary.List(ctx, tx, w, p)
	if err != nil {
		return nil, errors.New("glossary unavailable")
	}
	out := &GlossaryMentionPage{PageInfo: &PageInfo{}}
	if !slices.ContainsFunc(terms, func(term glossary.Term) bool { return term.ID == id }) {
		return out, nil
	}
	matches := glossary.MentionsTerm(terms, id)
	linked, err := glossary.LinkedSources(ctx, tx, w, p, id)
	if err != nil {
		return nil, errors.New("glossary unavailable")
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,project_id,text,version,created_at,updated_at,identifier FROM active_requirements WHERE workspace=$1 AND project_id=$2 AND id>$3 ORDER BY id`, w, p, c.ID)
	if err != nil {
		return nil, errors.New("glossary unavailable")
	}
	defer rows.Close()
	for rows.Next() {
		row := &Requirement{}
		if err := rows.Scan(&row.ID, &row.ProjectId, &row.Text, &row.Version, &row.CreatedAt, &row.UpdatedAt, &row.Identifier); err != nil {
			return nil, err
		}
		if !linked[string(row.ID)] && !matches(row.Text) {
			continue
		}
		if len(out.Items) == size {
			out.PageInfo.HasNextPage = true
			break
		}
		r.setSummaryVisibility(row)
		out.Items = append(out.Items, row)
		cursor := encodeConnectionCursor("mentions", scope, id, string(row.ID))
		out.PageInfo.EndCursor = &cursor
	}
	return out, rows.Err()
}
