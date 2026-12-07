package api

import (
	"cmp"
	"context"
	"crypto/rand"
	"log/slog"
	"net/http"
	"regexp"
	"time"
)

const backendService = "project-creator-backend"

var requestIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

type requestLogKey struct{}

type requestLog struct {
	logger        *slog.Logger
	writer        http.ResponseWriter
	id            string
	reason        string
	graphqlErrors int
}

// LogRequests writes an outcome for each HTTP request without recording request data.
func LogRequests(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		id := r.Header.Get("X-Request-ID")
		if len(r.Header.Values("X-Request-ID")) != 1 || !requestIDPattern.MatchString(id) {
			id = rand.Text()
		}
		w.Header().Set("X-Request-ID", id)
		state := &requestLog{logger: logger, writer: w, id: id}
		ctx := context.WithValue(r.Context(), requestLogKey{}, state)
		observed := &requestLogWriter{ResponseWriter: w}
		var writer http.ResponseWriter = observed
		if _, ok := w.(http.Flusher); ok {
			writer = requestLogFlusher{observed}
		}
		returned := false
		defer func() {
			status := observed.status
			if !returned {
				state.reason = "handler_aborted"
			} else {
				status = cmp.Or(status, http.StatusOK)
			}
			state.finish(ctx, r, status, time.Since(started))
		}()
		next.ServeHTTP(writer, r.WithContext(ctx))
		returned = true
	})
}

func (log *requestLog) finish(ctx context.Context, r *http.Request, status int, duration time.Duration) {
	attrs := []slog.Attr{
		slog.String("service", backendService),
		slog.String("method", logMethod(r.Method)),
		slog.String("route", logRoute(r.URL.Path)),
		slog.Int("status", status),
		slog.Int64("duration_ms", duration.Milliseconds()),
		slog.String("request_id", log.id),
	}
	level := slog.LevelInfo
	if status >= 500 || log.reason == "handler_aborted" {
		level = slog.LevelError
	} else if status >= 400 || log.graphqlErrors > 0 {
		level = slog.LevelWarn
	}
	if log.reason != "" {
		attrs = append(attrs, slog.String("reason", log.reason))
	}
	if log.graphqlErrors > 0 {
		attrs = append(attrs, slog.Int("graphql_errors", log.graphqlErrors))
	}
	log.logger.LogAttrs(ctx, level, "http_request", attrs...)
}

func logRoute(path string) string {
	switch path {
	case "/graphql", "/events":
		return path
	default:
		return "unmatched"
	}
}

func logMethod(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodOptions, http.MethodTrace, http.MethodConnect:
		return method
	default:
		return "OTHER"
	}
}

func logState(ctx context.Context) *requestLog {
	state, _ := ctx.Value(requestLogKey{}).(*requestLog)
	return state
}

func markRequestFailure(r *http.Request, reason string) {
	if state := logState(r.Context()); state != nil {
		state.reason = reason
	}
}

func requestBodyWriter(r *http.Request, w http.ResponseWriter) http.ResponseWriter {
	if state := logState(r.Context()); state != nil {
		// MaxBytesReader needs the original server writer to request connection closure.
		return state.writer
	}
	return w
}

func logGraphQLPanic(ctx context.Context, _ any) {
	if state := logState(ctx); state != nil {
		state.logger.ErrorContext(ctx, "graphql_resolver_panic", "service", backendService, "request_id", state.id)
		return
	}
	slog.ErrorContext(ctx, "graphql_resolver_panic", "service", backendService)
}

type requestLogWriter struct {
	http.ResponseWriter
	status int
}

func (w *requestLogWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *requestLogWriter) WriteHeader(status int) {
	if status >= 200 || status == http.StatusSwitchingProtocols {
		w.status = cmp.Or(w.status, status)
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *requestLogWriter) Write(data []byte) (int, error) {
	w.status = cmp.Or(w.status, http.StatusOK)
	return w.ResponseWriter.Write(data)
}

type requestLogFlusher struct{ *requestLogWriter }

func (w requestLogFlusher) Flush() { _ = w.FlushError() }

func (w requestLogFlusher) FlushError() error {
	w.status = cmp.Or(w.status, http.StatusOK)
	return http.NewResponseController(w.ResponseWriter).Flush()
}
