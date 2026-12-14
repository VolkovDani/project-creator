package projectaccess

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strconv"
)

// Take the same transaction lock used by the cache outbox before reading the
// revision, so concurrent writers cannot both validate a stale preview.
func lockChanges(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(724183092)")
	return err
}

func currentActor(ctx context.Context, tx *sql.Tx, ws string) (Principal, error) {
	p, ok := FromContext(ctx)
	if !ok || p.Login == "" {
		return Principal{}, ErrForbidden
	}
	return lookup(ctx, tx, ws, p.Login, p.Admins)
}

func audit(ctx context.Context, tx *sql.Tx, ws, actor, login, project, action, previous, value string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO access_audit(workspace,actor,login,project_id,action,previous_value,new_value)
 VALUES($1,$2,$3,NULLIF($4,''),$5,$6,$7)`, ws, actor, login, project, action, previous, value)
	return err
}

// AssignCreator runs in the project insert transaction. A concurrent revocation
// must roll back both the new project and the creator's implicit grant.
func AssignCreator(ctx context.Context, tx *sql.Tx, ws, id string) error {
	p, _ := FromContext(ctx)
	if p.Login == "" {
		return nil
	}
	if err := lockChanges(ctx, tx); err != nil {
		return err
	}
	p, err := currentActor(ctx, tx, ws)
	if err != nil {
		return err
	}
	if !p.CanCreate {
		return ErrForbidden
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO project_members(workspace,project_id,login,role) VALUES($1,$2,$3,'admin')`, ws, id, p.Login); err != nil {
		return err
	}
	return audit(ctx, tx, ws, p.Login, p.Login, id, "creator", "", "admin")
}

func RecordArchive(ctx context.Context, tx *sql.Tx, ws, id string, archived bool) error {
	if err := lockChanges(ctx, tx); err != nil {
		return err
	}
	actor := "[local]"
	if p, _ := FromContext(ctx); p.Login != "" {
		current, err := currentActor(ctx, tx, ws)
		if err != nil {
			return err
		}
		if !current.CanManage(id) {
			return ErrForbidden
		}
		actor = current.Login
	}
	action := "restore"
	if archived {
		action = "archive"
	}
	return audit(ctx, tx, ws, actor, "", id, action, strconv.FormatBool(!archived), strconv.FormatBool(archived))
}

func change(ctx context.Context, db *sql.DB, ws string, revision int64, apply func(*sql.Tx, Principal) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = lockChanges(ctx, tx); err != nil {
		return err
	}
	p, err := currentActor(ctx, tx, ws)
	if err != nil {
		return err
	}
	if revision != p.Revision {
		return ErrStale
	}
	if err = apply(tx, p); err != nil {
		return err
	}
	return tx.Commit()
}

func SetCreation(ctx context.Context, db *sql.DB, ws, login string, allowed bool, revision int64) error {
	return change(ctx, db, ws, revision, func(tx *sql.Tx, p Principal) error {
		if !p.SystemAdmin {
			return ErrForbidden
		}
		login, err := NormalizeLogin(login)
		if err != nil {
			return ErrInvalid
		}
		var previous bool
		err = tx.QueryRowContext(ctx, `SELECT can_create FROM access_users WHERE workspace=$1 AND login=$2`, ws, login).Scan(&previous)
		if err == sql.ErrNoRows {
			return ErrInvalid
		}
		if err != nil || previous == allowed {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE access_users SET can_create=$3 WHERE workspace=$1 AND login=$2`, ws, login, allowed); err != nil {
			return err
		}
		return audit(ctx, tx, ws, p.Login, login, "", "creation", strconv.FormatBool(previous), strconv.FormatBool(allowed))
	})
}

type Change struct {
	ProjectID    string
	Login        string
	PreviousRole string
	Role         string
}

func ChangeRoles(ctx context.Context, db *sql.DB, ws string, changes []Change, revision int64) error {
	return change(ctx, db, ws, revision, func(tx *sql.Tx, p Principal) error {
		if len(changes) == 0 {
			return ErrInvalid
		}
		seen := make(map[[2]string]bool, len(changes))
		changes = slices.Clone(changes)
		for i, c := range changes {
			login, err := NormalizeLogin(c.Login)
			if err != nil {
				return ErrInvalid
			}
			changes[i].Login = login
			if !p.CanManage(c.ProjectID) {
				return ErrForbidden
			}
			key := [2]string{c.ProjectID, login}
			if seen[key] || c.ProjectID == "" || (c.Role != "" && c.Role != "admin" && c.Role != "editor" && c.Role != "viewer") {
				return ErrInvalid
			}
			seen[key] = true
		}
		return applyRoles(ctx, tx, ws, p.Login, "role", changes)
	})
}

func Leave(ctx context.Context, db *sql.DB, ws, id string, revision int64) error {
	return change(ctx, db, ws, revision, func(tx *sql.Tx, p Principal) error {
		if p.Roles[id] == "" {
			return ErrForbidden
		}
		return applyRoles(ctx, tx, ws, p.Login, "leave", []Change{{id, p.Login, p.Roles[id], ""}})
	})
}

const changeRows = `WITH changes AS (
 SELECT * FROM jsonb_to_recordset($2::jsonb) AS c("ProjectID" text, "Login" text, "PreviousRole" text, "Role" text)
)`

func applyRoles(ctx context.Context, tx *sql.Tx, ws, actor, action string, changes []Change) error {
	data, err := json.Marshal(changes)
	if err != nil {
		return err
	}
	var invalid, stale bool
	if err = tx.QueryRowContext(ctx, changeRows+`
 SELECT bool_or(p.id IS NULL OR u.login IS NULL),bool_or(COALESCE(m.role,'')<>c."PreviousRole")
 FROM changes c
 LEFT JOIN projects p ON p.workspace=$1 AND p.id=c."ProjectID"
 LEFT JOIN access_users u ON u.workspace=$1 AND u.login=c."Login"
 LEFT JOIN project_members m ON m.workspace=$1 AND m.project_id=c."ProjectID" AND m.login=c."Login"`, ws, data).Scan(&invalid, &stale); err != nil {
		return err
	}
	if invalid {
		return ErrInvalid
	}
	if stale {
		return ErrStale
	}
	_, err = tx.ExecContext(ctx, changeRows+`,
 removed AS (
 DELETE FROM project_members m USING changes c
 WHERE m.workspace=$1 AND m.project_id=c."ProjectID" AND m.login=c."Login" AND c."Role"=''
 ), assigned AS (
 INSERT INTO project_members(workspace,project_id,login,role)
 SELECT $1,"ProjectID","Login","Role" FROM changes WHERE "Role"<>'' AND "Role"<>"PreviousRole"
 ON CONFLICT(workspace,project_id,login) DO UPDATE SET role=excluded.role
 )
 INSERT INTO access_audit(workspace,actor,login,project_id,action,previous_value,new_value)
 SELECT $1,$3,"Login","ProjectID",$4,"PreviousRole","Role" FROM changes WHERE "Role"<>"PreviousRole"`, ws, data, actor, action)
	if err != nil {
		return err
	}
	// Check the final state, allowing an administrator transfer in either order.
	var missing bool
	if err = tx.QueryRowContext(ctx, changeRows+`
 SELECT EXISTS(SELECT FROM changes c WHERE c."PreviousRole"='admin' AND NOT EXISTS(
 SELECT FROM project_members m WHERE m.workspace=$1 AND m.project_id=c."ProjectID" AND m.role='admin'))`, ws, data).Scan(&missing); err != nil {
		return err
	}
	if missing {
		return ErrLastAdmin
	}
	return nil
}
