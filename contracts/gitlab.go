package contracts

import (
	_ "embed"
	"encoding/json"
)

//go:embed gitlab.json
var gitLabConstraints []byte

var gitLabLimits struct {
	CommentMaxLength int
	SelectionMax     int
}

func init() {
	if json.Unmarshal(gitLabConstraints, &gitLabLimits) != nil || gitLabLimits.CommentMaxLength <= 0 || gitLabLimits.SelectionMax <= 0 {
		panic("invalid GitLab limits")
	}
}

func GitLabCommentMaxLength() int { return gitLabLimits.CommentMaxLength }
func GitLabSelectionMax() int     { return gitLabLimits.SelectionMax }
