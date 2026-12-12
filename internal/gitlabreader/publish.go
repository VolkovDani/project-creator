package gitlabreader

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"
)

// ErrPublishRejected means the note was not written. Other publication errors
// may represent a lost response, so callers must reconcile before retrying.
var ErrPublishRejected = errors.New("GitLab note rejected")

type noteTarget struct {
	issue  apiIssue
	author int64
	path   string
}

// Verify the write credential's identity and the issue's global ID and visibility
// independently of the read credential used to browse a source.
func (c *Client) noteTarget(ctx context.Context, projectID, iid int64) (noteTarget, error) {
	if projectID <= 0 || iid <= 0 {
		return noteTarget{}, errSource
	}
	var user struct{ ID int64 }
	if _, err := c.get(ctx, "/user", &user); err != nil {
		return noteTarget{}, err
	}
	if user.ID <= 0 {
		return noteTarget{}, errInvalid
	}
	path := fmt.Sprintf("/projects/%d/issues/%d", projectID, iid)
	var issue apiIssue
	if _, err := c.get(ctx, path, &issue); err != nil {
		return noteTarget{}, err
	}
	if issue.ProjectID != projectID || issue.IID != iid {
		return noteTarget{}, errInvalid
	}
	if _, err := c.issueHeader(issue); err != nil {
		return noteTarget{}, err
	}
	return noteTarget{issue: issue, author: user.ID, path: path + "/notes"}, nil
}

// SafeNoteBody also rejects text that would expose this client's credential.
func (c *Client) SafeNoteBody(body string) bool {
	return ValidNoteBody(body) && !strings.Contains(body, c.token)
}

// ValidNoteBody accepts nonempty text without NULs or GitLab quick actions.
func ValidNoteBody(body string) bool {
	if !utf8.ValidString(body) || strings.TrimSpace(body) == "" || strings.ContainsRune(body, 0) {
		return false
	}
	// GitLab executes slash-prefixed lines as quick actions, including in
	// comments. Reject them before sending the reviewed text.
	for line := range strings.SplitSeq(strings.ReplaceAll(body, "\r", "\n"), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "/") {
			return false
		}
	}
	return true
}

// Publish creates a note when noteID is zero. Updates are limited to an
// existing public note owned by the authenticated integration account.
func (c *Client) Publish(ctx context.Context, projectID, iid, noteID int64, body string) (int64, error) {
	if noteID < 0 || !c.SafeNoteBody(body) {
		return 0, ErrPublishRejected
	}
	target, err := c.noteTarget(ctx, projectID, iid)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrPublishRejected, err)
	}
	method, path := http.MethodPost, target.path
	if noteID > 0 {
		method, path = http.MethodPut, fmt.Sprintf("%s/%d", path, noteID)
		var prev apiNote
		if _, err := c.get(ctx, path, &prev); err != nil {
			return 0, fmt.Errorf("%w: %w", ErrPublishRejected, err)
		}
		if prev.ID != noteID || prev.Author.ID != target.author || !c.validNote(prev, target.issue) {
			return 0, ErrPublishRejected
		}
	}
	payload, err := json.Marshal(map[string]string{"body": body})
	if err != nil {
		return 0, ErrPublishRejected
	}
	var saved apiNote
	if _, err = c.request(ctx, method, path, bytes.NewReader(payload), &saved); err != nil {
		return 0, err
	}
	if (noteID > 0 && saved.ID != noteID) || saved.Author.ID != target.author || saved.Body != body || !c.validNote(saved, target.issue) {
		return 0, errInvalid
	}
	return saved.ID, nil
}

// FindPublished recovers a note after an uncertain creation. The marker must
// occupy a whole line in a single public note written by this identity.
func (c *Client) FindPublished(ctx context.Context, projectID, iid int64, marker string) (int64, error) {
	if strings.ContainsAny(marker, "\r\n") || !c.SafeNoteBody(marker) {
		return 0, errSource
	}
	target, err := c.noteTarget(ctx, projectID, iid)
	if err != nil {
		return 0, err
	}
	var found int64
	err = pages(ctx, c, target.path, func(note apiNote) error {
		if note.restricted() || note.Author.ID != target.author {
			return nil
		}
		for line := range strings.SplitSeq(note.Body, "\n") {
			if strings.TrimSuffix(line, "\r") != marker {
				continue
			}
			if !c.validNote(note, target.issue) || (found != 0 && found != note.ID) {
				return errInvalid
			}
			found = note.ID
			break
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return found, nil
}
