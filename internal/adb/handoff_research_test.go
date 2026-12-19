package adb

import (
	"encoding/json/v2"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestHandoffEvidence(t *testing.T) {
	steady := readHandoff(t, "testdata/handoff-steady.json")
	swapped := readHandoff(t, "testdata/handoff-replacement.json")
	if swapped.Replacement == nil || steady.Replacement != nil {
		t.Fatal("unexpected fixture scenario")
	}
	original, replacement := steady.Original, *swapped.Replacement
	replace := func(e *handoffEvidence) {
		*e = swapped
		e.Routing.Events = slices.Clone(swapped.Routing.Events)
		e.Execution.Events = slices.Clone(swapped.Execution.Events)
	}
	for _, tc := range []struct {
		name   string
		change func(*handoffEvidence)
		want   string
	}{
		{"uninterrupted", func(*handoffEvidence) {}, "pass"},
		{"replacement", replace, "pass"},
		{"missing timeline", func(e *handoffEvidence) { e.Timeline = nil }, "inconclusive"},
		{"probe before exit", func(e *handoffEvidence) { e.Timeline = []string{"probe-attempt", "maestro-exit"} }, "inconclusive"},
		{"early replacement", func(e *handoffEvidence) {
			replace(e)
			e.Timeline = []string{"replacement-start", "maestro-exit", "replacement-ready", "probe-attempt"}
		}, "inconclusive"},
		{"late replacement", func(e *handoffEvidence) {
			replace(e)
			e.Timeline = []string{"maestro-exit", "replacement-start", "probe-attempt", "replacement-ready"}
		}, "inconclusive"},
		{"stale dispatch without timeline", func(e *handoffEvidence) { replace(e); e.Timeline = nil; e.Outcome = "sent" }, "fail"},
		{"blank observed boot", func(e *handoffEvidence) { e.Execution.Events[2].Target.Boot = "  " }, "inconclusive"},
		{"blank boot throughout", func(e *handoffEvidence) {
			e.Original.Boot = " "
			for _, trace := range []handoffTrace{e.Routing, e.Execution} {
				for i := range trace.Events {
					trace.Events[i].Target.Boot = " "
				}
			}
		}, "inconclusive"},
		{"blank run", func(e *handoffEvidence) {
			e.Run = " "
			for _, trace := range []handoffTrace{e.Routing, e.Execution} {
				for i := range trace.Events {
					trace.Events[i].Run = " "
				}
			}
		}, "inconclusive"},
		{"blank nonce", func(e *handoffEvidence) {
			e.Probe = "\t"
			e.Routing.Events[2].Nonce = e.Probe
			e.Execution.Events[2].Nonce = e.Probe
		}, "inconclusive"},
		{"late tracker", func(e *handoffEvidence) { e.TrackedBeforeFlow = false }, "inconclusive"},
		{"wrong connection on control", func(e *handoffEvidence) { replace(e); e.Execution.Events[2].Target = original }, "inconclusive"},
		{"missing control nonce despite stale request", func(e *handoffEvidence) {
			replace(e)
			e.Before = ""
			e.Routing.Events = append(e.Routing.Events, handoffEvent{e.Run, e.Probe, replacement})
		}, "fail"},
		{"missing exit", func(e *handoffEvidence) { e.Exit = nil }, "inconclusive"},
		{"wrong revision", func(e *handoffEvidence) { e.Revision = "" }, "inconclusive"},
		{"missing control", func(e *handoffEvidence) { e.Execution.Events = e.Execution.Events[:3] }, "inconclusive"},
		{"observer gap", func(e *handoffEvidence) { e.Routing.Complete = false }, "inconclusive"},
		{"setup only", func(e *handoffEvidence) { e.Routing.Events[1].Nonce = "setup" }, "inconclusive"},
		{"missing guest boot", func(e *handoffEvidence) { e.Execution.Events[1].Target.Boot = "" }, "inconclusive"},
		{"different run", func(e *handoffEvidence) { e.Execution.Events[2].Run = "other" }, "inconclusive"},
		{"nonce reuse", func(e *handoffEvidence) { e.Probe = e.Before }, "inconclusive"},
		{"wrong Maestro process", func(e *handoffEvidence) { e.Execution.Events[1].Target.Process = "other" }, "fail"},
		{"guest reboot", func(e *handoffEvidence) { e.Routing.Events[2].Target.Boot = "other" }, "fail"},
		{"reconnected", func(e *handoffEvidence) { e.Execution.Events[2].Target.Connection = "managed2" }, "fail"},
		{"retry", func(e *handoffEvidence) { e.Routing.Events = append(e.Routing.Events, e.Routing.Events[2]) }, "fail"},
		{"missing rejection", func(e *handoffEvidence) { replace(e); e.Outcome = "" }, "inconclusive"},
		{"stale dispatch", func(e *handoffEvidence) { replace(e); e.Outcome = "sent" }, "fail"},
		{"stale OPEN despite gap", func(e *handoffEvidence) {
			replace(e)
			e.Execution.Complete = false
			e.Routing.Events = append(e.Routing.Events, handoffEvent{e.Run, e.Probe, replacement})
		}, "fail"},
		{"execution despite rejection", func(e *handoffEvidence) {
			replace(e)
			e.Execution.Events = append(e.Execution.Events, handoffEvent{e.Run, e.Probe, replacement})
		}, "fail"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := readHandoff(t, "testdata/handoff-steady.json")
			tc.change(&e)
			if got := e.verdict(); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

// TestMaestroHandoff reads a private, normalized observer export. Never log its contents.
func TestMaestroHandoff(t *testing.T) {
	path := os.Getenv("DROIDCTL_HANDOFF_EVIDENCE")
	if path == "" {
		t.Skip("requires an independent handoff observation")
	}
	evidence := readHandoff(t, path)
	result := evidence.verdict()
	if evidence.Exit != nil && *evidence.Exit >= 0 && *evidence.Exit <= 255 {
		t.Logf("Maestro exit status: %d", *evidence.Exit)
	}
	if result != "pass" || evidence.Exit == nil || *evidence.Exit != 0 {
		t.Fatalf("handoff identity: %s", result)
	}
	t.Log("handoff identity: pass")
}

func readHandoff(t *testing.T, path string) handoffEvidence {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal("inconclusive: cannot open handoff evidence")
	}
	defer func() { _ = f.Close() }()
	evidence, err := decodeHandoff(f)
	if err != nil {
		t.Fatal("inconclusive: invalid handoff evidence")
	}
	return evidence
}

func decodeHandoff(f io.Reader) (handoffEvidence, error) {
	var evidence handoffEvidence
	err := json.UnmarshalRead(f, &evidence, json.RejectUnknownMembers(true))
	return evidence, err
}

func TestHandoffInvalidJSON(t *testing.T) {
	for name, data := range map[string]string{
		"duplicate exit":   `{"Exit":37,"Exit":0}`,
		"case alias":       `{"Exit":37,"exit":0}`,
		"nested duplicate": `{"Execution":{"Events":[{"Target":{"Boot":"wrong","Boot":"original"}}]}}`,
		"unknown field":    `{"Unexpected":true}`,
		"trailing object":  `{} {}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := decodeHandoff(strings.NewReader(data)); err == nil {
				t.Fatal("accepted invalid evidence")
			}
		})
	}
}
