package projectaccess

import (
	"strings"
	"testing"
)

func TestParseProjectAccessPolicy(t *testing.T) {
	policy, err := Parse(strings.NewReader(`[
		{"workspace":"default","userId":"reader","role":"viewer","projectIds":["p2","p1"]},
		{"workspace":"default","userId":"operator","role":"admin"},
		{"workspace":"second","userId":"reader","role":"viewer"}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	reader, found := policy.Lookup("default", "reader")
	if !found || !reader.Allows("p1") || reader.Allows("p3") || !reader.Restricted() {
		t.Fatal("wrong project grants")
	}
	operator, found := policy.Lookup("default", "operator")
	if !found || !operator.Allows("p3") || operator.ProjectIDs() != nil {
		t.Fatal("wrong administrator permissions")
	}
	empty, found := policy.Lookup("second", "reader")
	if !found || empty.Allows("p1") || empty.ProjectIDs() == nil {
		t.Fatal("an empty viewer grant must remain distinct from all projects")
	}
	if _, found = policy.Lookup("default", "Reader"); found {
		t.Fatal("resolved a different identity")
	}
	reordered, err := New([]Entry{{Workspace: "default", UserID: "reader", Role: "viewer", ProjectIDs: []string{"p1", "p2"}}})
	if err != nil {
		t.Fatal(err)
	}
	same, _ := reordered.Lookup("default", "reader")
	if same.CursorScope("default") != reader.CursorScope("default") {
		t.Fatal("reordering project grants changed the cursor scope")
	}
	removed, err := New([]Entry{{Workspace: "default", UserID: "reader", Role: "viewer", ProjectIDs: []string{"p2"}}})
	if err != nil {
		t.Fatal(err)
	}
	changed, _ := removed.Lookup("default", "reader")
	if changed.CursorScope("default") == reader.CursorScope("default") {
		t.Fatal("removing a grant retained the old cursor scope")
	}
}

func TestParseRejectsInvalidProjectAccess(t *testing.T) {
	for _, invalid := range []string{
		`null`,
		`[] []`,
		`[{"workspace":"default","userId":"alice,operator","role":"viewer"}]`,
		`[{"workspace":"default","userId":"alice","role":"unknown"}]`,
		`[{"workspace":"default","userId":"alice","role":"viewer","projectID":["p"]}]`,
		`[{"workspace":"default","userId":"alice","role":"viewer","projectIds":["p","p"]}]`,
		`[{"workspace":"default","userId":"alice","role":"viewer"},{"workspace":"default","userId":"alice","role":"admin"}]`,
	} {
		if _, err := Parse(strings.NewReader(invalid)); err == nil {
			t.Errorf("accepted invalid policy: %s", invalid)
		}
	}
}
