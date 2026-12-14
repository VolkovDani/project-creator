package projectaccess

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestGatewayConfig(t *testing.T) {
	for _, c := range []struct {
		mode, admins, header, secretHeader, secret string
		bad                                        bool
	}{
		{"", "", "", "", "", false},
		{"gateway", "Alice, Bob,alice", "X-Login", "", "", false},
		{"gateway", "", "", "", "", true},
		{"other", "alice", "", "", "", true},
		{"gateway", "a,,b", "", "", "", true},
		{"gateway", "a", "Authorization", "", "", true},
		{"gateway", "a", "Cookie", "", "", true},
		{"gateway", "a", "x-login", "X-Login", "token", true},
		{"gateway", "a", "bad header", "", "", true},
	} {
		cfg, e := ParseConfig(c.mode, c.admins, c.header, c.secretHeader, c.secret)
		if (e != nil) != c.bad {
			t.Fatalf("mode %q admins %q header %q error %v", c.mode, c.admins, c.header, e)
		}
		if !c.bad && c.mode == "gateway" && (!reflect.DeepEqual(cfg.Admins, []string{"alice", "bob"}) || cfg.Header != "X-Login") {
			t.Fatal("normalization")
		}
	}
}

func TestLoginExamples(t *testing.T) {
	data, err := os.ReadFile("../../contracts/gateway.fixtures.json")
	if err != nil {
		t.Fatal(err)
	}
	var examples []struct {
		Login string
		Valid bool
	}
	if err = json.Unmarshal(data, &examples); err != nil {
		t.Fatal(err)
	}
	for _, example := range examples {
		if _, err := NormalizeLogin(example.Login); (err == nil) != example.Valid {
			t.Errorf("validation for %q: %v", example.Login, err)
		}
	}
}
