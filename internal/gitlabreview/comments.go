package gitlabreview

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/VolkovDani/project-creator/contracts"
	"github.com/VolkovDani/project-creator/internal/gitlabreader"
	"github.com/jackc/pgx/v5/pgconn"
)

type Writer interface {
	Publish(ctx context.Context, projectID, iid, noteID int64, body string) (int64, error)
	FindPublished(ctx context.Context, projectID, iid int64, marker string) (int64, error)
}

const commentMarker = "project-creator-gitlab:"

func validComment(body string) bool {
	return utf8.RuneCountInString(body) <= contracts.GitLabCommentMaxLength() &&
		gitlabreader.ValidNoteBody(body) && !strings.Contains(strings.ToLower(body), commentMarker)
}

func (s *Service) loadComment(ctx context.Context, p string, r *Report) error {
	var note int64
	r.CommentURL, r.CommentText = "", ""
	err := s.db.QueryRowContext(ctx, `SELECT note_id,CASE WHEN $5 THEN body ELSE '' END FROM gitlab_comments
 WHERE workspace=$1 AND project_id=$2 AND origin=$3 AND issue=$4 AND note_id IS NOT NULL`,
		s.owner, p, s.cfg.Origin, r.Issue, s.admin).Scan(&note, &r.CommentText)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err == nil {
		r.CommentURL = fmt.Sprintf("%s#note_%d", r.URL, note)
	}
	return err
}

// Never feed our own output back into analysis, even if several local projects
// share this issue. A pending creation has no note ID yet, so match its entire
// payload including the opaque marker. A copied marker alone is insufficient.
func (s *Service) filterComments(ctx context.Context, issue gitlabreader.Issue) (gitlabreader.Issue, error) {
	if len(issue.Notes) == 0 {
		return issue, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT coalesce(note_id,0),pending_hash
 FROM gitlab_comments WHERE origin=$1 AND issue=$2`, s.cfg.Origin, fmt.Sprintf("%d#%d", issue.ProjectID, issue.IID))
	if err != nil {
		return gitlabreader.Issue{}, err
	}
	defer rows.Close()
	ids := map[int64]bool{}
	pending := map[string]bool{}
	for rows.Next() {
		var note int64
		var digest string
		if err := rows.Scan(&note, &digest); err != nil {
			return gitlabreader.Issue{}, err
		}
		if note > 0 {
			ids[note] = true
		} else {
			pending[digest] = true
		}
	}
	if err := rows.Err(); err != nil {
		return gitlabreader.Issue{}, err
	}
	if len(ids)+len(pending) > 0 {
		// The reader may reuse the same backing array on a later check.
		notes := issue.Notes
		issue.Notes = nil
		for _, n := range notes {
			if !ids[n.ID] && !(len(pending) > 0 && pending[hash(n.Body)]) {
				issue.Notes = append(issue.Notes, n)
			}
		}
	}
	return issue, nil
}

func (s *Service) Publish(ctx context.Context, ws, p, reviewID, text string, confirmed bool) string {
	s, err := s.authorized(ctx, ws, p)
	if err != nil || !s.admin || s.cfg.Writer == nil {
		return "unavailable"
	}
	if !confirmed || !validComment(text) {
		return "invalid"
	}
	// The writer protects its own credential. Also protect the read-only token
	// when the two clients use different accounts.
	if reader, ok := s.cfg.Reader.(interface{ SafeNoteBody(string) bool }); ok && !reader.SafeNoteBody(text) {
		return "invalid"
	}
	var r Report
	var raw []byte
	var key string
	err = s.db.QueryRowContext(ctx, `SELECT issue,report FROM gitlab_reviews
 WHERE workspace=$1 AND project_id=$2 AND scope=$3 AND id=$4 AND current`, ws, p, s.scope(p), reviewID).Scan(&key, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "conflict"
	}
	if err != nil || json.Unmarshal(raw, &r) != nil || r.ID != reviewID || r.Issue != key {
		return "unavailable"
	}
	if r.Verdict != "collision" || len(r.Conflicts) == 0 {
		return "invalid"
	}
	project, iid, ok := parseIssue(key)
	if !ok {
		return "invalid"
	}
	issue, err := s.get(ctx, p, key)
	if err != nil || issue.ProjectID != project || issue.IID != iid {
		return "unavailable"
	}
	rules, err := s.baseline(ctx, p)
	if err != nil {
		return "unavailable"
	}
	if hash(rules) != r.BaselineHash || hash(input(issue)) != r.SourceHash {
		return "conflict"
	}
	// A source may have been removed during the GitLab read. Serialize this
	// final access check with ChangeSource, without holding the mutex over HTTP.
	s.mu.Lock()
	if s.running[p] {
		s.mu.Unlock()
		return "busy"
	}
	current, err := s.authorized(ctx, ws, p)
	if err != nil || !current.admin || !slices.Equal(s.sources, current.sources) {
		s.mu.Unlock()
		return "unavailable"
	}
	s.publishing[p]++
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.publishing[p]--; s.mu.Unlock() }()
	return s.publishComment(ctx, p, r, text, project, iid)
}

func (s *Service) publishComment(ctx context.Context, p string, r Report, text string, project, iid int64) string {
	// Only the request that durably reserved the marker may POST. After a
	// process crash or an ambiguous transport failure, retries must locate it
	// using the writer's identity or fail closed, even on a different server.
	marker := "<!-- " + commentMarker + rand.Text() + " -->"
	result, err := s.db.ExecContext(ctx, `INSERT INTO gitlab_comments(workspace,project_id,origin,issue,marker,pending_hash)
 VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(workspace,project_id,origin,issue) DO NOTHING`,
		s.owner, p, s.cfg.Origin, r.Issue, marker, hash(text+"\n\n"+marker))
	if err != nil {
		return "unavailable"
	}
	n, err := result.RowsAffected()
	if err != nil {
		return "unavailable"
	}
	created := n == 1
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "unavailable"
	}
	defer tx.Rollback()
	// Pin the latest review during publication. A retry should return promptly
	// while the first write is still in flight.
	lock := " FOR UPDATE"
	if !created {
		lock += " NOWAIT"
	}
	var note int64
	var previous, pending string
	err = tx.QueryRowContext(ctx, `SELECT coalesce(c.note_id,0),c.marker,c.body,c.pending_hash
 FROM gitlab_comments c JOIN gitlab_reviews r USING(workspace,project_id,issue)
 WHERE c.workspace=$1 AND c.project_id=$2 AND c.origin=$3 AND r.scope=$4 AND r.id=$5 AND r.current`+lock,
		s.owner, p, s.cfg.Origin, s.scope(p), r.ID).Scan(&note, &marker, &previous, &pending)
	if errors.Is(err, sql.ErrNoRows) {
		if created {
			_, _ = tx.ExecContext(ctx, `DELETE FROM gitlab_comments WHERE marker=$1`, marker)
			_ = tx.Commit()
		}
		return "conflict"
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "55P03" {
		return "busy"
	}
	if err != nil {
		return "unavailable"
	}
	if note != 0 && previous == text {
		return "ok"
	}
	body := text + "\n\n" + marker
	if !created && note == 0 {
		note, err = s.cfg.Writer.FindPublished(ctx, project, iid, marker)
		if err != nil || note <= 0 {
			return "unavailable"
		}
		if hash(body) == pending {
			previous = text
		}
	}
	if previous != text {
		saved, err := s.cfg.Writer.Publish(ctx, project, iid, note, body)
		if err != nil || saved <= 0 || (note != 0 && saved != note) {
			if created && errors.Is(err, gitlabreader.ErrPublishRejected) {
				_, _ = tx.ExecContext(ctx, `DELETE FROM gitlab_comments WHERE marker=$1`, marker)
				_ = tx.Commit()
			}
			return "unavailable"
		}
		note = saved
	}
	if _, err = tx.ExecContext(ctx, `UPDATE gitlab_comments SET note_id=$1,body=$2,pending_hash='' WHERE marker=$3`, note, text, marker); err != nil || tx.Commit() != nil {
		return "unavailable"
	}
	return "ok"
}
