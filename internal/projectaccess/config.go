package projectaccess

import (
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/VolkovDani/project-creator/contracts"
)

type Config struct {
	Admins                       []string
	Header, SecretHeader, Secret string
}

func (c Config) Gateway() bool { return len(c.Admins) > 0 }

var gateway = contracts.GatewayConfig()
var loginPattern = regexp.MustCompile(gateway.LoginPattern)

func NormalizeLogin(value string) (string, error) {
	if !loginPattern.MatchString(value) {
		return "", errors.New("invalid login")
	}
	return strings.ToLower(value), nil
}

var headerPattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9-]*$`)

func safeHeader(h string) bool {
	switch strings.ToLower(h) {
	case "authorization", "host", "cookie", "connection", "content-type", "content-length", "accept", "origin", "referer", "user-agent", "transfer-encoding", "last-event-id", "x-project-creator-snapshot", "x-xsrf-token", "x-forwarded-for", "x-forwarded-host", "x-forwarded-proto":
		return false
	}
	return headerPattern.MatchString(h)
}
func ParseConfig(mode, admins, header, secretHeader, secret string) (Config, error) {
	if mode == "" || mode == "local" {
		return Config{}, nil
	}
	if mode != "gateway" {
		return Config{}, errors.New("invalid PROJECT_CREATOR_AUTH_MODE")
	}
	if header == "" {
		header = gateway.UserHeader
	}
	if secretHeader == "" {
		secretHeader = gateway.SecretHeader
	}
	if !safeHeader(header) || !safeHeader(secretHeader) || strings.EqualFold(header, secretHeader) {
		return Config{}, errors.New("invalid or conflicting PROJECT_CREATOR_USER_ID_HEADER and PROJECT_CREATOR_GATEWAY_SECRET_HEADER")
	}
	if strings.IndexFunc(secret, func(r rune) bool { return r < 33 || r > 126 || r == ',' }) >= 0 {
		return Config{}, errors.New("invalid PROJECT_CREATOR_GATEWAY_SECRET")
	}
	c := Config{Header: http.CanonicalHeaderKey(header), SecretHeader: http.CanonicalHeaderKey(secretHeader), Secret: secret}
	for _, a := range strings.Split(admins, ",") {
		login, err := NormalizeLogin(strings.TrimSpace(a))
		if err != nil {
			return Config{}, errors.New("gateway requires valid PROJECT_CREATOR_ADMIN_USER_IDS")
		}
		if !slices.Contains(c.Admins, login) {
			c.Admins = append(c.Admins, login)
		}
	}
	return c, nil
}
