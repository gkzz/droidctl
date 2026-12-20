package adb

import (
	"bufio"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestExportMaestroHandoff(t *testing.T) {
	dir := os.Getenv("DROIDCTL_HANDOFF_DIR")
	if dir == "" {
		t.Skip("requires private handoff records")
	}
	if err := exportHandoff(dir); err != nil {
		t.Fatal(err)
	}
}

func exportHandoff(dir string) error {
	data, err := os.ReadFile(filepath.Join(dir, "host.json"))
	var e handoffEvidence
	if err != nil || json.Unmarshal(data, &e.handoffHost, json.RejectUnknownMembers(true)) != nil || !handoffIDPresent(e.Run) {
		return errors.New("inconclusive: missing or invalid host record")
	}
	e.Routing = observeHandoff(dir, "routing", e.Run)
	e.Execution = observeHandoff(dir, "execution", e.Run)
	return writeHandoff(dir, e)
}

func writeHandoff(dir string, e handoffEvidence) error {
	f, err := os.OpenFile(filepath.Join(dir, "evidence.json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return errors.New("cannot create new handoff evidence file")
	}
	err = json.MarshalWrite(f, e)
	if closeErr := f.Close(); err != nil || closeErr != nil {
		if removeErr := os.Remove(f.Name()); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			return errors.New("cannot finish or remove incomplete handoff evidence file")
		}
		return errors.New("cannot finish handoff evidence file")
	}
	return nil
}

type observerRecord struct {
	Channel, Run, Kind string
	Sequence           jsontext.Value
	Nonce              string
	Target             jsontext.Value
}

// Keep attributable events across gaps so an observed violation still wins.
func observeHandoff(dir, channel, run string) handoffTrace {
	var trace handoffTrace
	f, err := os.Open(filepath.Join(dir, channel+".jsonl"))
	if err != nil {
		return trace
	}
	defer func() { _ = f.Close() }()
	reader := bufio.NewReader(f)
	valid, ended := true, false
	seq := 0
	for {
		line, err := reader.ReadBytes('\n')
		if err != nil && err != io.EOF {
			return trace
		}
		if len(line) == 0 {
			break
		}
		seq++
		var r observerRecord
		if json.Unmarshal(line, &r, json.RejectUnknownMembers(true)) != nil || r.Channel != channel || r.Run != run {
			valid = false
			continue
		}
		// A malformed sequence invalidates coverage without erasing an attributable event.
		if ended || string(r.Sequence) != strconv.Itoa(seq) || (seq == 1 && r.Kind != "begin") {
			valid = false
		}
		switch r.Kind {
		case "begin", "end":
			valid = valid && r.Target == nil && r.Nonce == ""
			if r.Kind == "begin" && seq != 1 {
				valid = false
			}
			ended = r.Kind == "end"
		case "event":
			// A probe nonce can prove stale dispatch even without a usable target.
			var target handoffTarget
			if json.Unmarshal(r.Target, &target, json.RejectUnknownMembers(true)) != nil {
				target = handoffTarget{}
			}
			if !target.known() {
				valid = false
			}
			trace.Events = append(trace.Events, handoffEvent{run, r.Nonce, target})
		default:
			valid = false
		}
	}
	trace.Complete = valid && ended
	return trace
}
