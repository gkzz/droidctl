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
		{"blank run despite stale dispatch", func(e *handoffEvidence) {
			replace(e)
			e.Run = ""
			e.Outcome = "sent"
		}, "fail"},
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
		{"sent after replacement without identity", func(e *handoffEvidence) {
			replace(e)
			e.Replacement = nil
			e.Outcome = "sent"
		}, "fail"},
		{"sent before replacement ready without identity", func(e *handoffEvidence) {
			e.Timeline = []string{"maestro-exit", "replacement-start", "probe-attempt", "replacement-ready"}
		}, "inconclusive"},
		{"probe observed after replacement without identity", func(e *handoffEvidence) {
			e.Timeline = swapped.Timeline
			e.Outcome = ""
		}, "fail"},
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
			if got := e.verdict(""); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

// Keep both controls intact. A matching nonce in one stream cannot fill
// in the other observer's missing probe or connection identity.
func TestHandoffProbeAttribution(t *testing.T) {
	const probeIndex = 2 // Before, Flow, Probe, After in the steady fixture.
	for _, channel := range []string{"routing", "execution"} {
		for _, tc := range []struct {
			name   string
			change func(incomplete, other *handoffTrace)
			want   string
		}{
			{"missing probe", func(trace, _ *handoffTrace) {
				trace.Events = slices.Delete(trace.Events, probeIndex, probeIndex+1)
			}, "inconclusive"},
			{"nonce without connection", func(trace, _ *handoffTrace) {
				trace.Events[probeIndex].Target.Connection = ""
			}, "inconclusive"},
			{"missing probe with wrong connection in other stream", func(trace, other *handoffTrace) {
				trace.Events = slices.Delete(trace.Events, probeIndex, probeIndex+1)
				other.Events[probeIndex].Target.Connection = "unexpected"
			}, "fail"},
			{"missing connection with wrong connection in other stream", func(trace, other *handoffTrace) {
				trace.Events[probeIndex].Target.Connection = ""
				other.Events[probeIndex].Target.Connection = "unexpected"
			}, "fail"},
		} {
			t.Run(channel+"/"+tc.name, func(t *testing.T) {
				e := readHandoff(t, "testdata/handoff-steady.json")
				if len(e.Routing.Events) <= probeIndex || len(e.Execution.Events) <= probeIndex ||
					e.Routing.Events[probeIndex].Nonce != e.Probe || e.Execution.Events[probeIndex].Nonce != e.Probe {
					t.Fatalf("expected probe at event index %d in both steady traces", probeIndex)
				}
				incomplete, other := &e.Routing, &e.Execution
				if channel == "execution" {
					incomplete, other = other, incomplete
				}
				tc.change(incomplete, other)
				if got := e.verdict(""); got != tc.want {
					t.Fatalf("got %s, want %s", got, tc.want)
				}
			})
		}
	}
}

func TestHandoffReplacementReuse(t *testing.T) {
	for _, tc := range []struct {
		name  string
		reuse func(*handoffEvidence)
	}{
		{"process", func(e *handoffEvidence) { e.Replacement.Process = e.Original.Process }},
		{"boot", func(e *handoffEvidence) { e.Replacement.Boot = e.Original.Boot }},
		{"managed connection", func(e *handoffEvidence) { e.Replacement.Connection = e.Original.Connection }},
		{"Maestro connection", func(e *handoffEvidence) { e.Replacement.Connection = e.MaestroConnection }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := readHandoff(t, "testdata/handoff-replacement.json")
			tc.reuse(&e)
			// Keep both closing controls consistent with the declared replacement.
			for _, trace := range []handoffTrace{e.Routing, e.Execution} {
				trace.Events[len(trace.Events)-1].Target = *e.Replacement
			}
			if got := e.verdict(""); got != "inconclusive" {
				t.Fatalf("got %s, want inconclusive", got)
			}
		})
	}
}

func TestHandoffPreservesMaestroFailure(t *testing.T) {
	e := readHandoff(t, "testdata/handoff-steady.json")
	e.Exit = new(37)
	identity := e.verdict("")
	if identity != "pass" {
		t.Fatalf("identity = %s, want pass", identity)
	}
	if handoffPassed(identity, e.Exit) {
		t.Fatal("handoff succeeded despite Maestro exit 37")
	}
}

func TestHandoffPassed(t *testing.T) {
	for _, tc := range []struct {
		name, identity string
		exit           *int
		want           bool
	}{
		{"success", "pass", new(0), true},
		{"Maestro failure", "pass", new(1), false},
		{"Maestro killed", "pass", new(137), false},
		{"missing exit", "pass", nil, false},
		{"identity failure", "fail", new(0), false},
		{"missing evidence", "inconclusive", new(0), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := handoffPassed(tc.identity, tc.exit); got != tc.want {
				t.Fatalf("got %t, want %t", got, tc.want)
			}
		})
	}
}

// TestMaestroHandoff reads a private, normalized observer export. Never log its contents.
func TestHandoffRevision(t *testing.T) {
	const revision = "0123456789abcdef0123456789abcdef01234567"
	for _, tc := range []struct{ name, expected, recorded, want string }{
		{"default", "", anrIncidentRevision, "pass"},
		{"unrequested revision", "", revision, "inconclusive"},
		{"experiment", revision, revision, "pass"},
		{"different revision", revision, anrIncidentRevision, "inconclusive"},
		{"short SHA", "0123456", "0123456", "inconclusive"},
		{"invalid SHA", strings.Repeat("z", 40), strings.Repeat("z", 40), "inconclusive"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := readHandoff(t, "testdata/handoff-steady.json")
			e.Revision = tc.recorded
			if got := e.verdict(tc.expected); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestMaestroHandoff(t *testing.T) {
	path := os.Getenv("DROIDCTL_HANDOFF_EVIDENCE")
	if path == "" {
		t.Skip("requires an independent handoff observation")
	}
	evidence := readHandoff(t, path)
	result := evidence.verdict(os.Getenv("DROIDCTL_HANDOFF_REVISION"))
	if evidence.Exit != nil && *evidence.Exit >= 0 && *evidence.Exit <= 255 {
		t.Logf("Maestro exit status: %d", *evidence.Exit)
	}
	if !handoffPassed(result, evidence.Exit) {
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
