// Package requirementsearch provides the shared literal requirement connection.
package requirementsearch

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"strings"

	"github.com/VolkovDani/project-creator/internal/connectioncursor"
)

type Options struct {
	Workspace, Project, Match string
	Archived                  *bool
	First                     int
	After                     *string
	// ScopeSuffix binds additional trusted caller context to a cursor.
	ScopeSuffix                     string
	ValidateAnchor, RefsOnly, Count bool
}

type Record struct {
	ID, ProjectID, Text, CreatedAt, UpdatedAt string
	Version                                   int32
	ArchivedAt, Identifier                    *string
	Cursor                                    string
}

type Page struct {
	Items   []Record
	Total   int32
	HasNext bool
}

func selection(o Options) (kind, scope, predicate string, values []any) {
	match := strings.TrimSpace(o.Match)
	kind, archived := "requirements", " AND archived_at IS NULL"
	switch {
	case o.Archived != nil && *o.Archived:
		kind, archived = "archived-requirements", " AND archived_at IS NOT NULL"
	case o.Archived == nil && match != "":
		kind, archived = "all-requirements", ""
	}
	scope = o.Workspace + "\x00" + o.Project
	if match != "" {
		scope += fmt.Sprintf("\x00%x", sha256.Sum256([]byte(match)))
	}
	scope += o.ScopeSuffix
	predicate = " FROM requirements WHERE workspace=$1 AND project_id=$2" + archived
	values = []any{o.Workspace, o.Project}
	if match != "" {
		predicate += ` AND (strpos(lower(text), lower($3)) > 0 OR strpos(lower(id), lower($3)) > 0 OR strpos(lower(identifier), lower($3)) > 0)`
		values = append(values, match)
	}
	return
}

// Read uses the caller's consistent snapshot. GraphQL can request full records
// and a count; chat requests only IDs and versions.
func Read(ctx context.Context, tx *sql.Tx, o Options) (Page, error) {
	var page Page
	kind, scope, predicate, values := selection(o)
	var cursor connectioncursor.Cursor
	if o.After != nil {
		var err error
		cursor, err = connectioncursor.Decode(*o.After, kind, scope)
		if err != nil {
			return page, err
		}
		if o.ValidateAnchor {
			args := append(append([]any{}, values...), cursor.Key, cursor.ID)
			var exists bool
			// The anchor must still belong to this exact filtered collection.
			err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM (SELECT id,created_at`+predicate+
				fmt.Sprintf(`) r WHERE r.created_at=$%d AND r.id=$%d)`, len(values)+1, len(values)+2), args...).Scan(&exists)
			if err != nil {
				return page, err
			}
			if !exists {
				return page, connectioncursor.ErrInvalid
			}
		}
	}
	if o.Count {
		if err := tx.QueryRowContext(ctx, "SELECT count(*)"+predicate, values...).Scan(&page.Total); err != nil {
			return page, err
		}
	}
	columns := "id,project_id,text,version,created_at,updated_at,archived_at,identifier"
	if o.RefsOnly {
		columns = "id,project_id,version,created_at"
	}
	query := "SELECT " + columns + predicate
	if o.After != nil {
		query += fmt.Sprintf(" AND (created_at,id)>($%d,$%d)", len(values)+1, len(values)+2)
		values = append(values, cursor.Key, cursor.ID)
	}
	query += fmt.Sprintf(" ORDER BY created_at,id LIMIT $%d", len(values)+1)
	rows, err := tx.QueryContext(ctx, query, append(values, o.First+1)...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	page.Items = []Record{}
	for rows.Next() {
		var r Record
		if o.RefsOnly {
			err = rows.Scan(&r.ID, &r.ProjectID, &r.Version, &r.CreatedAt)
		} else {
			err = rows.Scan(&r.ID, &r.ProjectID, &r.Text, &r.Version, &r.CreatedAt, &r.UpdatedAt, &r.ArchivedAt, &r.Identifier)
		}
		if err != nil {
			return Page{}, err
		}
		r.Cursor = connectioncursor.Encode(kind, scope, r.CreatedAt, r.ID)
		page.Items = append(page.Items, r)
	}
	if err = rows.Err(); err != nil {
		return Page{}, err
	}
	if len(page.Items) > o.First {
		page.HasNext = true
		page.Items = page.Items[:o.First]
	}
	return page, nil
}
