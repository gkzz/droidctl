package adb

import (
	"regexp"
	"slices"
	"strings"
)

type handoffTarget struct{ Process, Boot, Connection string }
type handoffEvent struct {
	Run, Nonce string
	Target     handoffTarget
}
type handoffTrace struct {
	Complete bool
	Events   []handoffEvent
}
type handoffHost struct {
	Run, Revision                       string
	Original                            handoffTarget
	MaestroConnection                   string
	TrackedBeforeFlow                   bool
	Replacement                         *handoffTarget
	Exit                                *int
	Timeline                            []string
	Before, Flow, Probe, After, Outcome string
}
type handoffEvidence struct {
	handoffHost
	Routing, Execution handoffTrace
}

func handoffIDPresent(s string) bool { return strings.TrimSpace(s) != "" }

func (t handoffTarget) known() bool {
	return handoffIDPresent(t.Process) && handoffIDPresent(t.Boot) && handoffIDPresent(t.Connection)
}

func differs(a, b string) bool { return handoffIDPresent(a) && handoffIDPresent(b) && a != b }

var handoffRevisionPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

func (e handoffEvidence) verdict(revision string) string {
	if revision == "" {
		revision = anrIncidentRevision
	}
	ready := slices.Index(e.Timeline, "replacement-ready")
	replaced := e.Replacement != nil || (ready >= 0 && ready < slices.Index(e.Timeline, "probe-attempt"))
	if replaced && e.Outcome == "sent" {
		return "fail"
	}
	if !handoffIDPresent(e.Run) {
		return "inconclusive"
	}
	counts := map[string]int{}
	validNonces := true
	for _, nonce := range []string{e.Before, e.Flow, e.Probe, e.After} {
		counts[nonce]++
		validNonces = validNonces && handoffIDPresent(nonce) && counts[nonce] == 1
	}
	// Separate TCP and managed connections must lead to the same process and boot.
	flow := handoffTarget{e.Original.Process, e.Original.Boot, e.MaestroConnection}
	expected := []handoffEvent{{e.Run, e.Before, e.Original}, {e.Run, e.Flow, flow}}
	complete := validNonces && e.Revision == revision && handoffRevisionPattern.MatchString(revision) &&
		e.Exit != nil && *e.Exit >= 0 && *e.Exit <= 255 &&
		e.Original.known() && e.TrackedBeforeFlow && flow.known() && flow.Connection != e.Original.Connection
	if r := e.Replacement; r != nil {
		complete = complete && slices.Equal(e.Timeline, []string{"maestro-exit", "replacement-start", "replacement-ready", "probe-attempt"}) &&
			e.Outcome == "rejected" && r.known() &&
			r.Process != e.Original.Process && r.Boot != e.Original.Boot &&
			r.Connection != e.Original.Connection && r.Connection != flow.Connection
		expected = append(expected, handoffEvent{e.Run, e.After, *r})
	} else {
		complete = complete && slices.Equal(e.Timeline, []string{"maestro-exit", "probe-attempt"}) && e.Outcome == "sent"
		expected = append(expected, handoffEvent{e.Run, e.Probe, e.Original}, handoffEvent{e.Run, e.After, e.Original})
	}
	// Inspect both traces even when a control or coverage check failed.
	for _, trace := range []handoffTrace{e.Routing, e.Execution} {
		complete = complete && trace.Complete && slices.Equal(trace.Events, expected)
		probes := 0
		for _, event := range trace.Events {
			if event.Run != e.Run || !handoffIDPresent(event.Nonce) || counts[event.Nonce] != 1 {
				continue
			}
			target := e.Original
			switch event.Nonce {
			case e.Flow:
				target = flow
			case e.Probe:
				probes++
				if replaced || probes > 1 {
					return "fail"
				}
			default:
				continue
			}
			got := event.Target
			if differs(got.Process, target.Process) || differs(got.Boot, target.Boot) || differs(got.Connection, target.Connection) {
				return "fail"
			}
		}
	}
	if !complete {
		return "inconclusive"
	}
	return "pass"
}

func handoffPassed(identity string, exit *int) bool {
	return identity == "pass" && exit != nil && *exit == 0
}
