package web

import (
	"bufio"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ws/internal/logging"
)

// statusRecorder captures the response status for access logging while
// still allowing WebSocket upgrades (Hijacker) and streaming (Flusher).
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(b)
}

func (r *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := r.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, fmt.Errorf("response writer does not support hijacking")
	}
	r.status = http.StatusSwitchingProtocols
	return h.Hijack()
}

func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// quietPaths are polled by the UI constantly; they are only logged on failure.
var quietPaths = map[string]bool{
	"/api/v1/status": true,
	"/api/v1/docs":   true,
	"/api/v1/logs":   true,
}

// withAccessLog records every request to the shared application log
// (source "web"). Query strings are never logged: they can carry the token.
func withAccessLog(wsRoot string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		if rec.status == 0 {
			rec.status = http.StatusOK
		}
		isAPI := strings.HasPrefix(r.URL.Path, "/api/")
		if !isAPI && rec.status < 400 {
			return // static assets/docs are not interesting
		}
		level := logging.LevelDebug
		switch {
		case rec.status >= 500:
			level = logging.LevelError
		case rec.status >= 400:
			level = logging.LevelWarn
		case r.Method != http.MethodGet:
			level = logging.LevelInfo
		case r.URL.Path == "/api/v1/terminal/ws":
			level = logging.LevelInfo
		}
		if quietPaths[r.URL.Path] && rec.status < 400 {
			return
		}
		logging.Logf(wsRoot, level, "web", "%s %s -> %d (%s) from %s",
			r.Method, r.URL.Path, rec.status, time.Since(start).Round(time.Millisecond), clientIP(r))
	})
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// logsHandler serves GET /api/v1/logs?tail=N&level=&source=&q=
func logsHandler(wsRoot string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		tail := 300
		if n, err := strconv.Atoi(q.Get("tail")); err == nil && n > 0 && n <= 5000 {
			tail = n
		}
		entries, err := logging.ReadEntries(wsRoot, tail, q.Get("level"), q.Get("source"), q.Get("q"))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if entries == nil {
			entries = []logging.Entry{}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"path":    logging.AppLogPath(wsRoot),
			"entries": entries,
		})
	}
}
