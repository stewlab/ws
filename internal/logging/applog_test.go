package logging

import (
	"strings"
	"testing"
)

func TestAppLogRoundTripAndFilters(t *testing.T) {
	dir := t.TempDir()
	Info(dir, "cli", "ws status")
	Warn(dir, "web", "slow request\nsecond line")
	Error(dir, "tui", "backup failed: %v", "disk full")
	Debug(dir, "cli", "resolved profile default")

	all, err := ReadEntries(dir, 0, "", "", "")
	if err != nil || len(all) != 4 {
		t.Fatalf("expected 4 entries, got %d (%v)", len(all), err)
	}
	if strings.Contains(all[1].Message, "\n") {
		t.Errorf("newlines must be escaped, got %q", all[1].Message)
	}

	warn, _ := ReadEntries(dir, 0, "WARN", "", "")
	if len(warn) != 2 {
		t.Errorf("WARN+ filter: expected 2, got %d", len(warn))
	}
	web, _ := ReadEntries(dir, 0, "", "web", "")
	if len(web) != 1 || web[0].Source != "web" {
		t.Errorf("source filter failed: %+v", web)
	}
	q, _ := ReadEntries(dir, 0, "", "", "DISK FULL")
	if len(q) != 1 {
		t.Errorf("query filter failed: %+v", q)
	}
	last, _ := ReadEntries(dir, 2, "", "", "")
	if len(last) != 2 || last[1].Level != LevelDebug {
		t.Errorf("tail failed: %+v", last)
	}
}

func TestReadEntriesMissingFile(t *testing.T) {
	got, err := ReadEntries(t.TempDir(), 10, "", "", "")
	if err != nil || len(got) != 0 {
		t.Fatalf("missing log must be empty without error, got %v %v", got, err)
	}
}
