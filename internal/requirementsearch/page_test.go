package requirementsearch

import (
	"strings"
	"testing"
)

func TestSelectionPreservesConnectionModes(t *testing.T) {
	active, archived := false, true
	for _, tc := range []struct {
		archived            *bool
		match, kind, filter string
	}{
		{nil, "", "requirements", "archived_at IS NULL"},
		{nil, " order ", "all-requirements", ""},
		{&active, "order", "requirements", "archived_at IS NULL"},
		{&archived, "order", "archived-requirements", "archived_at IS NOT NULL"},
	} {
		kind, scope, sql, args := selection(Options{Workspace: "w", Project: "p", Match: tc.match, Archived: tc.archived})
		if kind != tc.kind || !strings.Contains(sql, tc.filter) || !strings.HasPrefix(scope, "w\x00p") {
			t.Fatalf("selection %s %s %s", kind, scope, sql)
		}
		if strings.TrimSpace(tc.match) != "" && (len(args) != 3 || args[2] != "order" || !strings.Contains(sql, "strpos(lower(identifier)")) {
			t.Fatalf("literal match: %s %v", sql, args)
		}
	}
}
