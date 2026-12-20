package adb

import (
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHandoffExport(t *testing.T) {
	for _, tc := range []struct{ name, scenario, edit, want string }{
		{"steady", "steady", "", "pass"},
		{"replacement", "replacement", "", "pass"},
		{"missing observer", "steady", "missing", "inconclusive"},
		{"wrong channel", "steady", "channel", "inconclusive"},
		{"duplicate key", "steady", "duplicate", "inconclusive"},
		{"truncated", "steady", "truncate", "inconclusive"},
		{"string sequence", "steady", "string", "inconclusive"},
		{"stale dispatch with string sequence", "replacement", "stale-string", "fail"},
		{"stale dispatch with malformed target", "replacement", "stale-target", "fail"},
		{"malformed target without violation", "steady", "target", "inconclusive"},
		{"lost record", "steady", "sequence", "inconclusive"},
		{"wrong run", "steady", "run", "inconclusive"},
		{"missing coverage", "steady", "gap", "inconclusive"},
		{"stale dispatch despite gap", "replacement", "stale", "fail"},
		{"stale dispatch after oversized line", "replacement", "oversized", "fail"},
		{"wrong boot despite missing observer", "steady", "wrong", "fail"},
		{"nonzero exit", "steady", "exit", "pass"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := readHandoff(t, "testdata/handoff-"+tc.scenario+".json")
			dir := t.TempDir()
			write := func(name, body string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.edit == "exit" {
				*e.Exit = 37
			}
			host, err := json.Marshal(e.handoffHost)
			if err != nil {
				t.Fatal(err)
			}
			write("host.json", string(host))
			for _, channel := range []string{"routing", "execution"} {
				events := e.Routing.Events
				if channel == "execution" {
					events = e.Execution.Events
					if tc.edit == "missing" || tc.edit == "wrong" {
						continue
					}
				} else if tc.edit == "wrong" {
					events[1].Target.Boot = "other"
				}
				if channel == "routing" && (strings.HasPrefix(tc.edit, "stale") || tc.edit == "oversized") {
					events = append(events, handoffEvent{e.Run, e.Probe, *e.Replacement})
				}
				lines := observerLines(t, channel, e.Run, events, tc.edit == "gap" || tc.edit == "stale")
				if channel == "routing" {
					switch tc.edit {
					case "target", "stale-target":
						i := len(lines) - 2
						boot := events[len(events)-1].Target.Boot
						lines[i] = strings.Replace(lines[i], `"Boot":"`+boot+`"`, `"Boot":123`, 1)
					case "string", "stale-string":
						i := len(lines) - 2
						lines[i] = strings.Replace(lines[i], `"Sequence":5`, `"Sequence":"5"`, 1)
					case "oversized":
						lines[1] = strings.Repeat("x", 1<<16)
					case "duplicate":
						lines[1] = strings.Replace(lines[1], "{", `{"Sequence":2,`, 1)
					case "truncate":
						lines = lines[:len(lines)-1]
					case "sequence":
						lines[1] = strings.Replace(lines[1], `"Sequence":2`, `"Sequence":7`, 1)
					case "run":
						lines[0] = strings.Replace(lines[0], e.Run, "other", 1)
					case "channel":
						lines[0] = strings.Replace(lines[0], "routing", "execution", 1)
					}
				}
				write(channel+".jsonl", strings.Join(lines, "\n"))
			}
			if err := exportHandoff(dir); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "evidence.json")
			got := readHandoff(t, path)
			if (tc.edit == "target" || tc.edit == "stale-target") && got.Routing.Complete {
				t.Fatal("malformed target left coverage complete")
			}
			if v := got.verdict(""); v != tc.want {
				t.Fatalf("got %s, want %s", v, tc.want)
			}
			if got.Exit == nil || *got.Exit != *e.Exit {
				t.Fatal("lost Maestro exit")
			}
			if err := exportHandoff(dir); err == nil {
				t.Fatal("overwrote evidence")
			}
		})
	}
}

func observerLines(t *testing.T, channel, run string, events []handoffEvent, gap bool) []string {
	t.Helper()
	var lines []string
	add := func(kind string, event *handoffEvent) {
		record := map[string]any{"Channel": channel, "Run": run, "Sequence": len(lines) + 1, "Kind": kind}
		if event != nil {
			record["Nonce"] = event.Nonce
			record["Target"] = event.Target
		}
		b, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, string(b))
	}
	add("begin", nil)
	for _, event := range events {
		add("event", &event)
	}
	if gap {
		add("gap", nil)
	}
	add("end", nil)
	return lines
}

func TestHandoffExportRejectsEmbeddedTraces(t *testing.T) {
	dir := t.TempDir()
	data, err := os.ReadFile("testdata/handoff-steady.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "host.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := exportHandoff(dir); err == nil {
		t.Fatal("accepted observer traces from host")
	}
}

func TestHandoffWriteRetry(t *testing.T) {
	dir := t.TempDir()
	e := readHandoff(t, "testdata/handoff-steady.json")
	bad := e
	bad.Run = "\xff" // Invalid UTF-8 makes the JSON encoder fail after file creation.
	if err := writeHandoff(dir, bad); err == nil {
		t.Fatal("accepted invalid UTF-8")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("expected empty directory after failed write, got %v, %v", entries, err)
	}
	if err := writeHandoff(dir, e); err != nil {
		t.Fatalf("retry after failed write: %v", err)
	}
	if err := writeHandoff(dir, bad); err == nil {
		t.Fatal("overwrote existing evidence")
	}
	if got := readHandoff(t, filepath.Join(dir, "evidence.json")); got.Run != e.Run {
		t.Fatal("lost original evidence")
	}
}

func TestHandoffPublishAfterWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "evidence.json")
	err := publishHandoff(dir, func(f *os.File) error {
		if _, err := f.WriteString("{"); err != nil {
			return err
		}
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("expected no evidence file during write, got %v", err)
		}
		_, err := f.WriteString("}")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "{}" {
		t.Fatalf("expected complete evidence, got %q, %v", data, err)
	}
}
