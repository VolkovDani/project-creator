// Package oaicompat connects to an explicitly configured OpenAI-compatible API.
package oaicompat

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/VolkovDani/project-creator/internal/infermeta"
)

var managedModelID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*\.[A-Za-z0-9][A-Za-z0-9_.-]{0,79}\.[0-9a-f]{64}$`)

func IsManagerProfile(model string) bool { return managedModelID.MatchString(model) }

func localManager(u *url.URL) bool {
	if u.Scheme != "http" || (u.EscapedPath() != "/v1" && u.EscapedPath() != "/v1/") {
		return false
	}
	host := u.Hostname()
	return host == "localhost" || net.ParseIP(host).IsLoopback() || (host == "models-configurator" && (u.Port() == "" || u.Port() == "8317"))
}

type Client struct {
	managed                    bool
	base, model, key, identity string
	http                       *http.Client
	mapErrorCode               func(int, string) error
}

func New(baseURL, model, key string) (*Client, error) {
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(baseURL, "#") {
		return nil, errors.New("configure an HTTP(S) provider base URL without embedded credentials, query or fragment")
	}
	if model == "" || strings.TrimSpace(model) != model || len(model) > 200 || strings.ContainsAny(model, "\r\n") {
		return nil, errors.New("configure a valid provider model ID")
	}
	if strings.TrimSpace(key) != key || strings.ContainsAny(key, "\r\n") {
		return nil, errors.New("invalid provider API key")
	}
	base := strings.TrimRight(u.String(), "/")
	digest := sha256.Sum256([]byte(base + "\n" + model))
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &Client{
		managed: localManager(u) && IsManagerProfile(model),
		base:    base, model: model, key: key, identity: hex.EncodeToString(digest[:]),
		http: &http.Client{
			Transport:     transport,
			Timeout:       120 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func (c *Client) Managed() bool { return c.managed }

func (c *Client) Model() string { return c.model }

// Identity distinguishes deployments that serve different weights under the same model ID.
func (c *Client) Identity() string { return c.identity }

// WithErrorCodes returns a client that recognizes selected status/code pairs.
// The mapper must return nil for unknown codes and only return sanitized errors.
func (c Client) WithErrorCodes(mapCode func(status int, code string) error) *Client {
	c.mapErrorCode = mapCode
	return &c
}

var (
	ErrUnavailable     = errors.New("model endpoint unavailable")
	ErrInvalidResponse = errors.New("invalid model response")
)

// HTTPStatusError is a sanitized status returned by a provider without a recognized error code.
type HTTPStatusError int

func (e HTTPStatusError) Error() string { return fmt.Sprintf("model endpoint returned HTTP %d", e) }

func (c *Client) Get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return errors.New("invalid model request")
	}
	return c.do(req, out)
}

func (c *Client) Post(ctx context.Context, path string, body, out any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return errors.New("invalid model request")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, bytes.NewReader(payload))
	if err != nil {
		return errors.New("invalid model request")
	}
	req.Header.Set("Content-Type", "application/json")
	if c.managed {
		if err := infermeta.Apply(req, c.identity); err != nil {
			return err
		}
	}
	return c.do(req, out)
}

func (c *Client) do(req *http.Request, out any) error {
	if c.key != "" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if req.Context().Err() != nil {
			return req.Context().Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return context.DeadlineExceeded
		}
		return ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if c.mapErrorCode != nil {
			const limit = 4096
			var envelope struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
			if err == nil && len(raw) <= limit && json.Unmarshal(raw, &envelope) == nil {
				if mapped := c.mapErrorCode(resp.StatusCode, envelope.Error.Code); mapped != nil {
					return mapped
				}
			}
		}
		return HTTPStatusError(resp.StatusCode)
	}
	const maxResponse = 8 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(data) > maxResponse || json.Unmarshal(data, out) != nil {
		return ErrInvalidResponse
	}
	return nil
}
