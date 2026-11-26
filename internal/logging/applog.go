package logging

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Persistent application log shared by the CLI, TUI and web server:
//
//	<workspace>/.ws/logs/ws.log
//
// One entry per line: `<RFC3339 UTC> <LEVEL> <source> <message>`. The file
// rotates to ws.log.1 once it passes maxLogBytes so it never grows unbounded.

const (
	// AppLogName is the file name of the shared application log.
	AppLogName   = "ws.log"
	maxLogBytes  = 5 * 1024 * 1024
	maxEntryText = 4000
)

// Log severity levels.
const (
	LevelDebug = "DEBUG"
	LevelInfo  = "INFO"
	LevelWarn  = "WARN"
	LevelError = "ERROR"
)

var levelRank = map[string]int{LevelDebug: 0, LevelInfo: 1, LevelWarn: 2, LevelError: 3}

// Entry is one parsed application log line.
type Entry struct {
	Time    string `json:"time"`
	Level   string `json:"level"`
	Source  string `json:"source"`
	Message string `json:"message"`
}

var appMu sync.Mutex

// AppLogPath returns the path of the shared application log for wsRoot.
func AppLogPath(wsRoot string) string {
	return filepath.Join(wsRoot, ".ws", "logs", AppLogName)
}

// Logf appends one entry to the application log. Failures are swallowed:
// logging must never break the command that is being logged.
func Logf(wsRoot, level, source, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	msg = strings.ReplaceAll(strings.ReplaceAll(msg, "\r", ""), "\n", "\\n")
	if len(msg) > maxEntryText {
		msg = msg[:maxEntryText] + "…(truncated)"
	}
	line := fmt.Sprintf("%s %s %s %s\n", time.Now().UTC().Format(time.RFC3339), level, source, msg)

	appMu.Lock()
	defer appMu.Unlock()
	path := filepath.Join(ensureLogDir(wsRoot), AppLogName)
	if info, err := os.Stat(path); err == nil && info.Size() > maxLogBytes {
		_ = os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(line)
}

// Info, Warn, Error and Debug are level shorthands for Logf.
func Info(wsRoot, source, format string, args ...any) {
	Logf(wsRoot, LevelInfo, source, format, args...)
}
func Warn(wsRoot, source, format string, args ...any) {
	Logf(wsRoot, LevelWarn, source, format, args...)
}
func Error(wsRoot, source, format string, args ...any) {
	Logf(wsRoot, LevelError, source, format, args...)
}
func Debug(wsRoot, source, format string, args ...any) {
	Logf(wsRoot, LevelDebug, source, format, args...)
}

func parseLine(line string) (Entry, bool) {
	parts := strings.SplitN(strings.TrimSpace(line), " ", 4)
	if len(parts) < 4 {
		return Entry{}, false
	}
	if _, ok := levelRank[parts[1]]; !ok {
		return Entry{}, false
	}
	return Entry{Time: parts[0], Level: parts[1], Source: parts[2], Message: strings.TrimSpace(parts[3])}, true
}

// ReadEntries returns up to tail most recent entries (oldest first),
// optionally filtered by minimum level, source and a case-insensitive
// substring query. tail <= 0 returns everything that matches.
func ReadEntries(wsRoot string, tail int, minLevel, source, query string) ([]Entry, error) {
	f, err := os.Open(AppLogPath(wsRoot))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	minRank := levelRank[strings.ToUpper(minLevel)]
	query = strings.ToLower(query)
	var out []Entry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		e, ok := parseLine(sc.Text())
		if !ok {
			continue
		}
		if levelRank[e.Level] < minRank {
			continue
		}
		if source != "" && !strings.EqualFold(e.Source, source) {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(e.Message+" "+e.Source), query) {
			continue
		}
		out = append(out, e)
	}
	if tail > 0 && len(out) > tail {
		out = out[len(out)-tail:]
	}
	return out, sc.Err()
}

// FormatEntry renders an entry as a single plain-text line.
func FormatEntry(e Entry) string {
	return fmt.Sprintf("%s %-5s %-4s %s", e.Time, e.Level, e.Source, e.Message)
}
