package glossary

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/VolkovDani/project-creator/contracts"
)

// DefinitionRequest describes a candidate in the authorized requirement version.
// Start and End are Unicode code point offsets, with an exclusive End.
type DefinitionRequest struct {
	Text, Abbreviation, Name string
	Start, End               int
}

// DefinitionDraft is a proposal for review. Hypothesis marks an inferred meaning.
type DefinitionDraft struct {
	Text       string
	Hypothesis bool
}

// DefinitionGenerator returns an empty draft when the source provides insufficient evidence.
type DefinitionGenerator interface {
	// DefinitionProfile identifies the model and prompt. An empty profile means unavailable.
	DefinitionProfile() string
	SuggestDefinition(context.Context, DefinitionRequest) (DefinitionDraft, error)
}

func (d DefinitionDraft) Valid() bool {
	return d.Text != "" && d.Text == strings.TrimSpace(d.Text) && utf8.ValidString(d.Text) &&
		!strings.ContainsRune(d.Text, 0) && utf8.RuneCountInString(d.Text) <= contracts.GlossaryRules().DefinitionMax
}
