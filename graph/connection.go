package graph

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"github.com/VolkovDani/project-creator/internal/connectioncursor"
	"github.com/VolkovDani/project-creator/internal/projectaccess"
	"github.com/VolkovDani/project-creator/internal/requirementsearch"
	"github.com/graph-gophers/graphql-go"
)

const defaultConnectionSize = 40
const maxConnectionSize = 100

type connectionCursor = connectioncursor.Cursor

func encodeConnectionCursor(kind, scope, key, id string) string {
	return connectioncursor.Encode(kind, scope, key, id)
}

func decodeConnectionCursor(value, kind, scope string) (connectionCursor, error) {
	return connectioncursor.Decode(value, kind, scope)
}

func connectionSize(first *int32) (int, error) {
	if first == nil {
		return defaultConnectionSize, nil
	}
	if *first < 1 || *first > maxConnectionSize {
		return 0, errors.New("invalid pagination")
	}
	return int(*first), nil
}

func (r *Resolver) ProjectsConnection(ctx context.Context, args ProjectsConnectionArgs) (*ProjectConnection, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	first, err := connectionSize(args.First)
	if err != nil {
		return nil, err
	}
	addCacheDependency(ctx, "projects")
	principal, _ := projectaccess.FromContext(ctx)
	ws := workspace(ctx)
	curScope := principal.CursorScope(ws)
	archived := args.Archived != nil && *args.Archived
	if archived {
		curScope += "\x00archived"
	}
	var key, id string
	if args.After != nil {
		cursor, e := decodeConnectionCursor(*args.After, "projects", curScope)
		if e != nil {
			return nil, e
		}
		key, id = cursor.Key, cursor.ID
	}
	tx, err := r.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, errors.New("storage failure")
	}
	defer tx.Rollback()
	var total int32
	params := []any{ws, principal.Login, principal.Restricted(), archived}
	if err = tx.QueryRowContext(ctx, "SELECT count(*)"+projectList, params...).Scan(&total); err != nil {
		return nil, accessError(err)
	}
	query := projectColumns + projectList
	if args.After != nil {
		query += " AND (p.created_at,p.id)>($6,$7)"
		params = append(params, first+1, key, id)
	} else {
		params = append(params, first+1)
	}
	rows, err := tx.QueryContext(ctx, query+" ORDER BY p.created_at,p.id LIMIT $5", params...)
	if err != nil {
		return nil, accessError(err)
	}
	defer rows.Close()
	items, err := scanProjects(rows)
	if err != nil {
		return nil, err
	}
	hasNext := len(items) > first
	if hasNext {
		items = items[:first]
	}
	conn := &ProjectConnection{Edges: []*ProjectEdge{}, PageInfo: &PageInfo{HasNextPage: hasNext}, TotalCount: total}
	for _, p := range items {
		c := encodeConnectionCursor("projects", curScope, p.CreatedAt, string(p.ID))
		conn.Edges = append(conn.Edges, &ProjectEdge{Cursor: c, Node: p})
		conn.PageInfo.EndCursor = &c
	}
	if err = tx.Commit(); err != nil {
		return nil, errors.New("storage failure")
	}
	return conn, nil
}

func (r *Resolver) RequirementsConnection(ctx context.Context, args RequirementsConnectionArgs) (*RequirementConnection, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	first, err := connectionSize(args.First)
	if err != nil {
		return nil, err
	}
	match := ""
	if args.Match != nil {
		match = *args.Match
	}
	tx, err := r.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, errors.New("storage failure")
	}
	defer tx.Rollback()
	page, err := requirementsearch.Read(ctx, tx, requirementsearch.Options{
		Workspace: workspace(ctx), Project: string(args.ProjectId), Match: match, Archived: args.Archived,
		First: first, After: args.After, Count: true,
	})
	if errors.Is(err, connectioncursor.ErrInvalid) {
		return nil, err
	}
	if err != nil {
		return nil, errors.New("storage failure")
	}
	conn := &RequirementConnection{Edges: []*RequirementEdge{}, PageInfo: &PageInfo{HasNextPage: page.HasNext}, TotalCount: page.Total}
	for _, v := range page.Items {
		p := &Requirement{ID: graphql.ID(v.ID), ProjectId: graphql.ID(v.ProjectID), Text: v.Text, Version: v.Version,
			CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt, ArchivedAt: v.ArchivedAt, Identifier: v.Identifier}
		r.setSummaryVisibility(p)
		conn.Edges = append(conn.Edges, &RequirementEdge{Cursor: v.Cursor, Node: p})
		c := v.Cursor
		conn.PageInfo.EndCursor = &c
	}
	if err = tx.Commit(); err != nil {
		return nil, errors.New("storage failure")
	}
	return conn, nil
}

func (r *Resolver) AnalysisPairsConnection(ctx context.Context, args AnalysisPairsConnectionArgs) (*AnalysisPairConnection, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	first, err := connectionSize(args.First)
	if err != nil {
		return nil, err
	}
	status, verdict := "", ""
	if args.Status != nil {
		status = *args.Status
	}
	if args.Verdict != nil {
		verdict = *args.Verdict
	}
	scope := workspace(ctx) + "\x00" + string(args.ProjectId) + "\x00" + string(args.AnalysisId) + "\x00" + status + "\x00" + verdict
	var pos int64
	var id string
	if args.After != nil {
		c, e := decodeConnectionCursor(*args.After, "analysisPairs", scope)
		if e != nil {
			return nil, e
		}
		if pos, err = strconv.ParseInt(c.Key, 10, 64); err != nil {
			return nil, errors.New("invalid pagination cursor")
		}
		id = c.ID
	}
	pairs, total, hasNext, err := r.Analysis.PairsConnection(ctx, workspace(ctx), string(args.ProjectId), string(args.AnalysisId), first, status, verdict, args.After != nil, pos, id)
	if err != nil {
		return nil, errors.New("analysis unavailable")
	}
	conn := &AnalysisPairConnection{Edges: []*AnalysisPairEdge{}, PageInfo: &PageInfo{HasNextPage: hasNext}, TotalCount: int32(total)}
	nodes := make([]*AnalysisPair, 0, len(pairs))
	for _, pair := range pairs {
		c := encodeConnectionCursor("analysisPairs", scope, strconv.FormatInt(int64(pair.Position), 10), pair.ID)
		node := analysisPair(pair)
		nodes = append(nodes, node)
		conn.Edges = append(conn.Edges, &AnalysisPairEdge{Cursor: c, Node: node})
		conn.PageInfo.EndCursor = &c
	}
	return conn, r.matchPairExplanations(ctx, string(args.ProjectId), "edges.node.explanationMatches", nodes)
}
