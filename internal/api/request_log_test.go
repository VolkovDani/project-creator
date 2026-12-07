package api

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLogRequestsReportsGraphQLErrorsWithoutRequestData(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	graphql := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"errors":[{"message":"private-error"}]}`)
	})
	h := LogRequests(logger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serveTaggedGraphQL(graphql, w, r)
	}))
	req := httptest.NewRequest(http.MethodPost, "/graphql?query=private-query", strings.NewReader("private-body"))
	req.Header.Set("Authorization", "Bearer private-token")
	req.Header.Set("X-Request-ID", "proxy-request_1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK || w.Header().Get("X-Request-ID") != "proxy-request_1" {
		t.Fatalf("response = %d, headers = %v", w.Code, w.Header())
	}
	var event map[string]any
	if err := json.Unmarshal(logs.Bytes(), &event); err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]any{
		"msg": "http_request", "service": "project-creator-backend", "method": "POST", "route": "/graphql",
		"status": float64(200), "request_id": "proxy-request_1", "reason": "graphql_error", "graphql_errors": float64(1),
	} {
		if event[key] != value {
			t.Errorf("%s = %v, want %v", key, event[key], value)
		}
	}
	if _, ok := event["duration_ms"].(float64); !ok || strings.Contains(logs.String(), "private-") {
		t.Errorf("unexpected log contents: %s", logs.Bytes())
	}
}

func TestLogRequestsRedactsUnknownPathsAndReplacesInvalidIDs(t *testing.T) {
	var logs bytes.Buffer
	h := LogRequests(slog.New(slog.NewJSONHandler(&logs, nil)), http.NotFoundHandler())
	req := httptest.NewRequest(http.MethodGet, "/tenant/private-path?secret=private-query", nil)
	req.Header.Set("X-Request-ID", "private invalid id")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if id := w.Header().Get("X-Request-ID"); id == "" || strings.Contains(id, "private") {
		t.Fatalf("unexpected response request ID %q", id)
	}
	if strings.Contains(logs.String(), "private") || !strings.Contains(logs.String(), `"route":"unmatched"`) {
		t.Errorf("unexpected log contents: %s", logs.Bytes())
	}
}

func TestLogRequestsKeepsSSEStreaming(t *testing.T) {
	h := LogRequests(slog.New(slog.NewJSONHandler(io.Discard, nil)), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := w.(http.Flusher); !ok {
			http.Error(w, "streaming unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "retry: 3000\n\n")
		controller := http.NewResponseController(w)
		if err := controller.SetWriteDeadline(time.Now().Add(time.Second)); err != nil {
			t.Error(err)
		}
		if err := controller.Flush(); err != nil {
			t.Error(err)
		}
		<-r.Context().Done()
	}))
	server := httptest.NewServer(h)
	defer server.Close()
	client := &http.Client{Timeout: 2 * time.Second}
	response, err := client.Get(server.URL + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	line, err := bufio.NewReader(response.Body).ReadString('\n')
	if response.StatusCode != http.StatusOK || response.Header.Get("X-Request-ID") == "" || line != "retry: 3000\n" || err != nil {
		t.Fatalf("SSE response = %d %v %q %v", response.StatusCode, response.Header, line, err)
	}
}
