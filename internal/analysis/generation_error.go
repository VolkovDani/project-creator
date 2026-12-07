package analysis

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/VolkovDani/project-creator/internal/oaicompat"
)

// generationFailure contains only diagnostics assigned by our adapters.
type generationFailure string

func (e generationFailure) Error() string { return string(e) }

const (
	modelUnavailable        generationFailure = "MODEL_UNAVAILABLE"
	tokenBudgetUnavailable  generationFailure = "TOKEN_BUDGET_UNAVAILABLE"
	providerInvalidResponse generationFailure = "PROVIDER_INVALID_RESPONSE"
)

// GenerationErrorCode classifies a model call without exposing provider messages.
func GenerationErrorCode(err error) string {
	if err == nil {
		return ""
	}
	var failure generationFailure
	var npu npuFailure
	var invalid invalidModelOutput
	var status oaicompat.HTTPStatusError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "TIMEOUT"
	case errors.Is(err, errChatPromptLimit):
		return "INPUT_TOO_LONG"
	case errors.Is(err, errChatBudgetUnavailable):
		return string(tokenBudgetUnavailable)
	case errors.Is(err, oaicompat.ErrUnavailable):
		return "PROVIDER_UNAVAILABLE"
	case errors.Is(err, oaicompat.ErrInvalidResponse):
		return string(providerInvalidResponse)
	case errors.As(err, &npu) && knownNPUFailure(string(npu)):
		return string(npu)
	case errors.As(err, &failure):
		return string(failure)
	case errors.As(err, &invalid):
		return "INVALID_OUTPUT"
	case errors.As(err, &status):
		if status == http.StatusGatewayTimeout {
			return "TIMEOUT"
		}
		if status >= 300 && status <= 599 {
			return fmt.Sprintf("PROVIDER_HTTP_%d", status)
		}
	}
	return "GENERATION_FAILED"
}

// managedChatError recognizes the bounded /v1/chat/completions diagnostics.
// The HTTP status still describes the manager's response. The code can
// describe a different status returned by its upstream.
func managedChatError(status int, code string) error {
	if status != http.StatusBadGateway {
		return nil
	}
	switch code {
	case "PROVIDER_UNAVAILABLE":
		return oaicompat.ErrUnavailable
	case "MODEL_UNAVAILABLE":
		return modelUnavailable
	case "INVALID_OUTPUT":
		return providerInvalidResponse
	case "OUTPUT_TOKEN_LIMIT", "completion_limit_before_answer":
		return generationFailure("OUTPUT_TOKEN_LIMIT")
	case "TIMEOUT":
		return context.DeadlineExceeded
	}
	raw, ok := strings.CutPrefix(code, "PROVIDER_HTTP_")
	if !ok || len(raw) != 3 {
		return nil
	}
	upstream, err := strconv.Atoi(raw)
	if err != nil || upstream < 300 || upstream > 599 {
		return nil
	}
	return oaicompat.HTTPStatusError(upstream)
}

// SummaryGenerationErrorCode retains the completion budget diagnostic for
// previews, which do not have the comparison queue's invalid-output policy.
func SummaryGenerationErrorCode(err error) string {
	if errors.Is(err, errChatOutputLimit) {
		return "OUTPUT_TOKEN_LIMIT"
	}
	return GenerationErrorCode(err)
}
