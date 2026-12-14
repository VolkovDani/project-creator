package projectaccess

import (
	"context"
	"database/sql"
	"time"
)

type User struct {
	Login     string
	CanCreate bool
}
type Member struct{ Login, Role string }
type Project struct {
	ID, Name string
	Archived bool
	Members  []Member
}
type Snapshot struct {
	Revision     int64
	Users        []User
	SystemAdmins []string
	Projects     []Project
}

type Entry struct {
	ID                                                                    int64
	Actor, Login, ProjectID, ProjectName, Action, PreviousValue, NewValue string
	CreatedAt                                                             time.Time
}

// A project administrator may see the login directory only alongside the
// members of one of their projects. Global creation grants remain private.
func managementView(ctx context.Context, db *sql.DB, ws, id string) (*sql.Tx, Principal, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, Principal{}, err
	}
	p, err := currentActor(ctx, tx, ws)
	if err == nil && !p.SystemAdmin && (id == "" || !p.CanManage(id)) {
		err = ErrForbidden
	}
	if err != nil {
		tx.Rollback()
		return nil, Principal{}, err
	}
	return tx, p, nil
}

func Matrix(ctx context.Context, db *sql.DB, ws, id string, withoutAdmins bool) (Snapshot, error) {
	tx, p, err := managementView(ctx, db, ws, id)
	if err != nil {
		return Snapshot{}, err
	}
	defer tx.Rollback()
	result := Snapshot{Revision: p.Revision, SystemAdmins: p.Admins}
	users, err := tx.QueryContext(ctx, `SELECT login,can_create AND $2 FROM access_users WHERE workspace=$1 ORDER BY login`, ws, p.SystemAdmin)
	if err != nil {
		return Snapshot{}, err
	}
	defer users.Close()
	for users.Next() {
		var user User
		if err = users.Scan(&user.Login, &user.CanCreate); err != nil {
			return Snapshot{}, err
		}
		result.Users = append(result.Users, user)
	}
	if err = users.Err(); err != nil {
		return Snapshot{}, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT p.id,p.name,a.project_id IS NOT NULL,COALESCE(m.login,''),COALESCE(m.role,'')
 FROM projects p
 LEFT JOIN project_members m ON m.workspace=p.workspace AND m.project_id=p.id
 LEFT JOIN project_archives a ON a.workspace=p.workspace AND a.project_id=p.id
 WHERE p.workspace=$1 AND ($2='' OR p.id=$2) AND (NOT $3 OR NOT EXISTS(
 SELECT FROM project_members admin WHERE admin.workspace=p.workspace AND admin.project_id=p.id AND admin.role='admin'))
 ORDER BY p.name,p.id,m.login`, ws, id, withoutAdmins)
	if err != nil {
		return Snapshot{}, err
	}
	defer rows.Close()
	var current *Project
	for rows.Next() {
		var item Project
		var member Member
		if err = rows.Scan(&item.ID, &item.Name, &item.Archived, &member.Login, &member.Role); err != nil {
			return Snapshot{}, err
		}
		if current == nil || current.ID != item.ID {
			result.Projects = append(result.Projects, item)
			current = &result.Projects[len(result.Projects)-1]
		}
		if member.Login != "" {
			current.Members = append(current.Members, member)
		}
	}
	if err = rows.Err(); err != nil {
		return Snapshot{}, err
	}
	return result, tx.Commit()
}

func Audit(ctx context.Context, db *sql.DB, ws, id string, limit int, before int64) ([]Entry, error) {
	tx, _, err := managementView(ctx, db, ws, id)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT e.id,e.actor,e.login,COALESCE(e.project_id,''),COALESCE(p.name,''),e.action,e.previous_value,e.new_value,e.created_at
 FROM access_audit e LEFT JOIN projects p ON p.workspace=e.workspace AND p.id=e.project_id
 WHERE e.workspace=$1 AND ($2='' OR e.project_id=$2) AND ($3::bigint=0 OR e.id<$3)
 ORDER BY e.id DESC LIMIT $4`, ws, id, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var entries []Entry
	for rows.Next() {
		var item Entry
		if err = rows.Scan(&item.ID, &item.Actor, &item.Login, &item.ProjectID, &item.ProjectName, &item.Action, &item.PreviousValue, &item.NewValue, &item.CreatedAt); err != nil {
			return nil, err
		}
		entries = append(entries, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return entries, tx.Commit()
}
