package recordclassifier

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"regexp"
	"strings"
)

// Route only explicitly supported manager providers.
var managedProfileID = regexp.MustCompile(`^(ollama|vllm)\.[a-zA-Z0-9][a-zA-Z0-9_.-]{0,79}\.[a-f0-9]{64}$`)

var modelRevision = regexp.MustCompile(`^[a-f0-9]{40}$`)

var vllmModelID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_./:-]{0,199}$`)

// NewManaged uses the manager's immutable ID for routing and the artifact identity for review records.
func NewManaged(base, profileID, model, digest string) (*Adapter, error) {
	if !managedProfileID.MatchString(profileID) {
		return nil, errors.New("managed record classifier requires a full local decision profile ID")
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(base, "#") ||
		(u.EscapedPath() != "/v1" && u.EscapedPath() != "/v1/") {
		return nil, errors.New("managed record classifier requires an explicit local HTTP URL ending in /v1")
	}
	host := u.Hostname()
	if host != "localhost" && !net.ParseIP(host).IsLoopback() && u.Host != "models-configurator" && u.Host != "models-configurator:8317" {
		return nil, errors.New("managed record classifier requires loopback or the local models-configurator service")
	}
	return newAdapter(base, model, digest, profileID, "")
}

func (a *Adapter) managedDecision(ctx context.Context, q question, source string, revision *string) (answer, usage, string, error) {
	request := map[string]any{"model": a.managedID, "state": source, "question": q.Wire}
	if a.digest != "" {
		request["digest"] = a.digest
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return answer{}, usage{}, "", err
	}
	var res struct {
		Model, Digest, Revision, Reason string
		Answer                          *answer
		Usage                           *usage
	}
	if err = a.request(ctx, "/decisions", payload, &res); err != nil {
		return answer{}, usage{}, "", err
	}
	if res.Model != a.managedID || res.Digest != a.digest {
		return answer{}, usage{}, "", errors.New("managed record classifier profile binding mismatch")
	}
	if a.digest == "" {
		if !modelRevision.MatchString(res.Revision) || (*revision != "" && *revision != res.Revision) {
			return answer{}, usage{}, "", errors.New("managed record classifier revision mismatch")
		}
		*revision = res.Revision
	} else if res.Revision != "" {
		return answer{}, usage{}, "", errors.New("ambiguous managed record classifier artifact identity")
	}
	if res.Reason == "" && res.Answer != nil && res.Usage != nil {
		return *res.Answer, *res.Usage, "", nil
	}
	if res.Answer == nil && res.Usage == nil {
		switch res.Reason {
		case "reserved_token", "input_limit", "outside_training_context":
			return answer{}, usage{}, res.Reason, nil
		}
	}
	return answer{}, usage{}, "", errors.New("invalid managed record classifier response")
}
