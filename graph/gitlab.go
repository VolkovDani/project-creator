package graph

import (
	"context"
	"errors"
	"time"

	"github.com/VolkovDani/project-creator/internal/gitlabreview"
	graphql "github.com/graph-gophers/graphql-go"
)

func (r *Resolver) GitLabReviews(ctx context.Context, args GitLabReviewsArgs) (*GitLabReviewPage, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	first, err := connectionSize(args.First)
	if err != nil {
		return nil, err
	}
	p := string(args.ProjectId)
	scope := workspace(ctx) + "\x00" + p
	var before *time.Time
	var id string
	if args.After != nil {
		c, err := decodeConnectionCursor(*args.After, "gitlab", scope)
		if err != nil {
			return nil, err
		}
		t, err := time.Parse(time.RFC3339Nano, c.Key)
		if err != nil {
			return nil, errors.New("invalid pagination cursor")
		}
		before, id = &t, c.ID
	}
	page, err := r.GitLab.List(ctx, workspace(ctx), p, first, before, id)
	if err != nil {
		return nil, errors.New("GitLab reviews unavailable")
	}
	out := &GitLabReviewPage{Warning: page.Warning, Configured: page.Configured, Sources: page.Sources, Schedule: page.Schedule, Status: page.Status,
		Checked: page.Checked, Failed: page.Failed, Created: page.Created, Items: []*GitLabReview{}, PageInfo: &PageInfo{HasNextPage: page.More}}
	if !page.LastRun.IsZero() {
		out.LastRun = page.LastRun.UTC().Format(time.RFC3339Nano)
	}
	if page.CursorID != "" {
		cursor := encodeConnectionCursor("gitlab", scope, page.CursorTime.UTC().Format(time.RFC3339Nano), page.CursorID)
		out.PageInfo.EndCursor = &cursor
	}
	for _, item := range page.Items {
		view := &GitLabReview{ID: graphql.ID(item.ID), Issue: item.Issue, Title: item.Title, Url: item.URL, CheckedAt: item.CheckedAt.UTC().Format(time.RFC3339Nano), UpdatedAt: item.UpdatedAt, Verdict: item.Verdict, Question: item.Question, Conflicts: []*GitLabConflict{}, Proposals: []*GitLabProposal{}}
		for _, c := range item.Conflicts {
			view.Conflicts = append(view.Conflicts, &GitLabConflict{RequirementId: graphql.ID(c.RequirementID), Identifier: c.Identifier, Version: int32(c.Version), RequirementQuote: c.RequirementQuote, Explanation: c.Explanation, Quote: c.Quote, Url: c.URL})
		}
		for _, d := range item.Proposals {
			draft := &GitLabProposal{ID: graphql.ID(d.ID), Status: d.Status, Text: d.Text, Quote: d.Quote, Url: d.URL, Question: d.Question}
			if d.RequirementID != "" {
				target := graphql.ID(d.RequirementID)
				draft.RequirementId = &target
			}
			view.Proposals = append(view.Proposals, draft)
		}
		out.Items = append(out.Items, view)
	}
	if page.Configured {
		addCacheDependency(ctx, "project:"+p+":gitlab")
	}
	return out, nil
}

func (r *Resolver) StartGitLabReview(ctx context.Context, args StartGitLabReviewArgs) (*GitLabAction, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	var issue string
	if args.Issue != nil {
		issue = *args.Issue
		if issue == "" {
			return &GitLabAction{Status: "invalid", FieldErrors: []*FieldError{}}, nil
		}
	}
	status := r.GitLab.Run(ctx, workspace(ctx), string(args.ProjectId), issue)
	return &GitLabAction{Status: status, FieldErrors: []*FieldError{}}, nil
}

func (r *Resolver) DecideGitLabProposal(ctx context.Context, args DecideGitLabProposalArgs) (*GitLabAction, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	in := args.Input
	decision := gitlabreview.Decision{ReviewID: string(in.ReviewId), ProposalID: string(in.ProposalId), Action: in.Decision}
	if in.Text != nil {
		decision.Text = *in.Text
	}
	if in.RequirementId != nil {
		decision.RequirementID = string(*in.RequirementId)
	}
	status, fields, err := r.GitLab.Decide(ctx, workspace(ctx), string(in.ProjectId), decision)
	if err != nil {
		return nil, errors.New("GitLab decision unavailable")
	}
	return &GitLabAction{Status: status, FieldErrors: fieldErrors(fields)}, nil
}
