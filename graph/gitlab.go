package graph

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/VolkovDani/project-creator/internal/gitlabreview"
	"github.com/VolkovDani/project-creator/internal/projectaccess"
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
	scope := gitLabCursorScope(ctx, p, args.Search, args.Filter)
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
	page, err := r.GitLab.Search(ctx, workspace(ctx), p, first, before, id, gitLabString(args.Search), gitLabString(args.Filter))
	if err != nil {
		return nil, errors.New("GitLab reviews unavailable")
	}
	out := &GitLabReviewPage{Admin: page.Admin, CanPublish: page.CanPublish, Users: page.Users, ReviewUsers: page.ReviewUsers, Bindings: []*GitLabBinding{}, Warning: page.Warning, Configured: page.Configured, Sources: page.Sources, Schedule: page.Schedule, Status: page.Status,
		Checked: page.Checked, Failed: page.Failed, Created: page.Created, Items: []*GitLabReview{}, PageInfo: &PageInfo{HasNextPage: page.More}}
	for _, b := range page.Bindings {
		binding := &GitLabBinding{Source: b.Source, Name: b.Name, Url: b.URL, Access: b.Access, Grants: []*GitLabGrant{}}
		for _, login := range page.Users {
			if access, ok := b.Grants[login]; ok {
				binding.Grants = append(binding.Grants, &GitLabGrant{User: login, Access: access})
			}
		}
		out.Bindings = append(out.Bindings, binding)
	}
	if !page.LastRun.IsZero() {
		out.LastRun = page.LastRun.UTC().Format(time.RFC3339Nano)
	}
	if page.CursorID != "" {
		cursor := encodeConnectionCursor("gitlab", scope, page.CursorTime.UTC().Format(time.RFC3339Nano), page.CursorID)
		out.PageInfo.EndCursor = &cursor
	}
	for _, item := range page.Items {
		view := &GitLabReview{CanDecide: item.CanDecide, CommentUrl: item.CommentURL, CommentText: item.CommentText, ID: graphql.ID(item.ID), Issue: item.Issue, Title: item.Title, Url: item.URL, CheckedAt: item.CheckedAt.UTC().Format(time.RFC3339Nano), UpdatedAt: item.UpdatedAt, Verdict: item.Verdict, Question: item.Question, Conflicts: []*GitLabConflict{}, Proposals: []*GitLabProposal{}}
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
	if page.Configured || page.Admin {
		addCacheDependency(ctx, "project:"+p+":gitlab")
	}
	return out, nil
}

func (r *Resolver) StartGitLabReview(ctx context.Context, args StartGitLabReviewArgs) (*GitLabAction, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	var issues []string
	if args.Selection != nil {
		issues = args.Selection.Issues
	}
	if args.Issue != nil {
		if len(issues) != 0 || *args.Issue == "" {
			return gitLabAction("invalid"), nil
		}
		issues = []string{*args.Issue}
	}
	status := r.GitLab.RunSelected(ctx, workspace(ctx), string(args.ProjectId), issues)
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

func gitLabString(val *string) string {
	if val == nil {
		return ""
	}
	return *val
}

func gitLabCursorScope(ctx context.Context, p string, a, b *string) string {
	principal, _ := projectaccess.FromContext(ctx)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%q", []string{principal.CursorScope(workspace(ctx)), p, gitLabString(a), gitLabString(b)}))))
}

func gitLabAction(status string) *GitLabAction {
	return &GitLabAction{Status: status, FieldErrors: []*FieldError{}}
}

func (r *Resolver) GitLabIssues(ctx context.Context, args GitLabIssuesArgs) (*GitLabIssuePage, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	first, err := connectionSize(args.First)
	if err != nil {
		return nil, err
	}
	p := string(args.ProjectId)
	scope := gitLabCursorScope(ctx, p, args.Search, args.Source)
	var after string
	if args.After != nil {
		cursor, err := decodeConnectionCursor(*args.After, "gitlab-issues", scope)
		if err != nil {
			return nil, err
		}
		after = cursor.Key
	}
	page, err := r.GitLab.Browse(ctx, workspace(ctx), p, gitLabString(args.Source), gitLabString(args.Search), first, after)
	if err != nil {
		return nil, errors.New("GitLab issues unavailable")
	}
	out := &GitLabIssuePage{Warning: page.Warning, Items: []*GitLabIssue{}, PageInfo: &PageInfo{HasNextPage: page.More}}
	for _, item := range page.Items {
		out.Items = append(out.Items, &GitLabIssue{Issue: item.Key, Title: item.Title, Url: item.URL})
	}
	if n := len(out.Items); n > 0 {
		key := out.Items[n-1].Issue
		c := encodeConnectionCursor("gitlab-issues", scope, key, key)
		out.PageInfo.EndCursor = &c
	}
	addCacheDependency(ctx, "project:"+p+":gitlab")
	return out, nil
}

func (r *Resolver) ChangeGitLabSource(ctx context.Context, args ChangeGitLabSourceArgs) (*GitLabAction, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	return gitLabAction(r.GitLab.ChangeSource(ctx, workspace(ctx), string(args.ProjectId), args.Source, args.Action, gitLabString(args.User), gitLabString(args.Access))), nil
}

func (r *Resolver) PublishGitLabComment(ctx context.Context, args PublishGitLabCommentArgs) (*GitLabAction, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	return gitLabAction(r.GitLab.Publish(ctx, workspace(ctx), string(args.ProjectId), string(args.ReviewId), args.Text, args.Confirmed)), nil
}
