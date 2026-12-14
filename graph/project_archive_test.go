package graph

import (
	"errors"
	"testing"

	"github.com/VolkovDani/project-creator/internal/projectaccess"
)

func TestProjectArchiveRequiresAdmin(t *testing.T) {
	r := &Resolver{}
	for _, role := range []string{"", "viewer", "editor"} {
		user := projectaccess.Principal{Login: "alice", Roles: map[string]string{"p": role}}
		ctx := WithBudget(projectaccess.WithPrincipal(t.Context(), user))
		if _, err := r.ProjectArchivePreview(ctx, ProjectArchivePreviewArgs{ProjectId: "p"}); !errors.Is(err, projectaccess.ErrForbidden) {
			t.Fatalf("preview %q: %v", role, err)
		}
		if _, err := r.ArchiveProject(ctx, ArchiveProjectArgs{ProjectId: "p"}); !errors.Is(err, projectaccess.ErrForbidden) {
			t.Fatalf("archive %q: %v", role, err)
		}
		if _, err := r.RestoreProject(ctx, RestoreProjectArgs{ProjectId: "p"}); !errors.Is(err, projectaccess.ErrForbidden) {
			t.Fatalf("restore %q: %v", role, err)
		}
	}
}
