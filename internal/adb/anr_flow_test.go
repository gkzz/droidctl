package adb

import (
	"bufio"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestANRFlowEvidence(t *testing.T) {
	const dialog = `<hierarchy><node package="android" resource-id="android:id/alertTitle" text="Pixel Launcher isn’t responding"/><node package="android" resource-id="android:id/aerr_close"/><node package="android" resource-id="android:id/aerr_wait"/></hierarchy>`
	for _, tc := range []struct{ name, log, ui, want string }{
		{"wikipedia", `Assertion '"All the world's knowledge" is visible' failed.`, strings.Replace(dialog, "Pixel Launcher", "System UI", 1), "maestro_failure=wikipedia_text_not_visible pixel_launcher_anr=no_match system_ui_anr=candidate"},
		{"blank title", "", strings.Replace(dialog, "Pixel Launcher isn’t responding", "  ", 1), "pixel_launcher_anr=unknown system_ui_anr=unknown"},
		{"ordinary screen", "", `<hierarchy><node package="android" resource-id="android:id/content"/></hierarchy>`, "pixel_launcher_anr=no_match system_ui_anr=no_match"},
		{"launcher", "Element not found: Text matching regex: Input/Keyboard private", dialog, "maestro_failure=input_keyboard_not_found pixel_launcher_anr=candidate"},
		{"size", "Screenshot size mismatch: private", "<hierarchy/>", "maestro_failure=screenshot_size_mismatch pixel_launcher_anr=unknown"},
		{"threshold", "Comparison error: Assert screenshot matches private - threshold not met", "<hierarchy/>", "maestro_failure=screenshot_comparison pixel_launcher_anr=unknown"},
		{"comparison", "Screenshot comparison failed. private", strings.Replace(dialog, "Pixel Launcher", "private", 1), "maestro_failure=screenshot_comparison pixel_launcher_anr=no_match"},
		{"incomplete", "Element not found: private", strings.TrimSuffix(dialog, "</hierarchy>"), "maestro_failure=element_not_found pixel_launcher_anr=unknown"},
		{"unknown", "private", "<hierarchy/>", "maestro_failure=unknown pixel_launcher_anr=unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for file, data := range map[string]string{"maestro-exit-code": "1", "maestro.log": tc.log, "hierarchy.xml": tc.ui} {
				if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err := writeANRTrialSummary(dir, "failed", anrMetadataResult{}, ""); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(dir, "trial-summary.md"))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(data), tc.want) || strings.Contains(string(data), "private") {
				t.Errorf("expected sanitized %s", tc.want)
			}
		})
	}
}

func maestroFailure(dir string) string {
	for _, name := range []string{"maestro.log", "maestro-artifacts/maestro.log"} {
		file, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		result := flowFailureMarker(file)
		_ = file.Close()
		if result != "unknown" {
			return result
		}
	}
	return "unknown"
}

func flowFailureMarker(log io.Reader) string {
	scanner := bufio.NewScanner(log)
	scanner.Buffer(nil, 1024*1024)
	for scanner.Scan() {
		line := strings.ToLower(scanner.Text())
		switch {
		case strings.Contains(line, `assertion '"all the world's knowledge" is visible' failed`):
			return "wikipedia_text_not_visible"
		case strings.Contains(line, "element not found"):
			if strings.Contains(line, "input/keyboard") {
				return "input_keyboard_not_found"
			}
			return "element_not_found"
		case strings.Contains(line, "screenshot size mismatch"):
			return "screenshot_size_mismatch"
		case strings.Contains(line, "screenshot comparison failed"),
			strings.Contains(line, "comparison error: assert screenshot matches"),
			strings.Contains(line, "assert screenshot matches") && strings.Contains(line, "failed"):
			return "screenshot_comparison"
		case strings.Contains(line, "assertion is false"):
			return "assertion_failed"
		}
	}
	return "unknown"
}

// A post-flow hierarchy can suggest a dialog but cannot establish why the flow failed.
func postFlowANR(dir string) dialogSignature {
	file, err := os.Open(filepath.Join(dir, "hierarchy.xml"))
	if err != nil {
		return dialogSignature{}
	}
	defer func() { _ = file.Close() }()
	decoder := xml.NewDecoder(file)
	var signature dialogSignature
	var root bool
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return dialogSignature{}
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		if !root {
			if start.Name.Local != "hierarchy" {
				return dialogSignature{}
			}
			root = true
			continue
		}
		if start.Name.Local != "node" {
			return dialogSignature{}
		}
		signature.nodes++
		var pkg, id, text string
		for _, attr := range start.Attr {
			switch attr.Name.Local {
			case "package":
				pkg = attr.Value
			case "resource-id":
				id = attr.Value
			case "text":
				text = attr.Value
			}
		}
		if pkg != "android" {
			continue
		}
		signature.observe(id, text)
	}
	return signature
}

type dialogSignature struct {
	nodes, titles, closeButtons, waitButtons int
	title                                    string
}

func (s *dialogSignature) observe(id, text string) {
	switch id {
	case "android:id/alertTitle":
		s.titles++
		s.title = strings.ReplaceAll(text, "’", "'")
	case "android:id/aerr_close":
		s.closeButtons++
	case "android:id/aerr_wait":
		s.waitButtons++
	}
}

func (s dialogSignature) marker(app string) string {
	matched := s.title == app+" isn't responding" ||
		(app == "System UI" && s.title == "「システム UI」は応答していません")
	if s.nodes == 0 || s.titles > 1 || s.closeButtons > 1 || s.waitButtons > 1 {
		return "unknown"
	}
	if (s.closeButtons > 0 || s.waitButtons > 0) && strings.TrimSpace(s.title) == "" {
		return "unknown"
	}
	if matched && s.closeButtons == 1 && s.waitButtons == 1 {
		return "candidate"
	}
	if matched {
		return "unknown"
	}
	return "no_match"
}

func TestANRFailedStepSummary(t *testing.T) {
	// Both PR #85 captures failed at sequence 3 after three completed commands.
	const commands = `[
  {"metadata":{"status":"COMPLETED","sequenceNumber":0}},
  {"metadata":{"status":"COMPLETED","sequenceNumber":1}},
  {"metadata":{"status":"COMPLETED","sequenceNumber":2}},
  {"metadata":{"status":"FAILED","sequenceNumber":3}}
 ]`
	readPanel := func(app string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("testdata", "anr", app, "pr85.json"))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	dialog := readPanel("pixel-launcher")
	systemUI := readPanel("system-ui")
	withExtraNode := func(attributes string) string {
		return `{"children":[` + dialog + `,{"attributes":` + attributes + `}]}`
	}
	for _, tc := range []struct{ name, metadata, tree, shot, want string }{
		{"pixel launcher retry", commands, dialog, "step-004-private.png", "step_screenshot=present step_pixel_launcher_anr=candidate"},
		{"earlier warning", strings.Replace(commands, "COMPLETED", "WARNED", 1), dialog, "step-004-private.png", "step_screenshot=present step_pixel_launcher_anr=candidate"},
		{"missing title", commands, strings.Replace(systemUI, "android:id/alertTitle", "other", 1), "step-004-private.png", "step_pixel_launcher_anr=unknown step_system_ui_anr=unknown"},
		{"empty title", commands, strings.Replace(systemUI, "System UI isn't responding", "", 1), "step-004-private.png", "step_pixel_launcher_anr=unknown step_system_ui_anr=unknown"},
		{"close only", commands, `{"attributes":{"resource-id":"android:id/aerr_close"}}`, "step-004-private.png", "step_pixel_launcher_anr=unknown step_system_ui_anr=unknown"},
		{"wait only", commands, `{"attributes":{"resource-id":"android:id/aerr_wait"}}`, "step-004-private.png", "step_pixel_launcher_anr=unknown step_system_ui_anr=unknown"},
		{"system UI first attempt", commands, systemUI, "step-004-private.png", "step_screenshot=present step_pixel_launcher_anr=no_match step_system_ui_anr=candidate"},
		{"conflicting title", commands, withExtraNode(`{"resource-id":"android:id/alertTitle","text":"System UI isn't responding"}`), "step-004-private.png", "step_screenshot=present step_pixel_launcher_anr=unknown"},
		{"duplicate close", commands, withExtraNode(`{"resource-id":"android:id/aerr_close"}`), "step-004-private.png", "step_screenshot=present step_pixel_launcher_anr=unknown"},
		{"missing wait", commands, strings.Replace(dialog, "android:id/aerr_wait", "unrelated", 1), "step-004-private.png", "step_screenshot=present step_pixel_launcher_anr=unknown"},
		{"wrong screenshot", commands, `{"attributes":{"text":"private"}}`, "step-001-private.png", "step_screenshot=unknown step_pixel_launcher_anr=no_match"},
		{"partial", commands, dialog[:20], "step-004-private.png", "step_screenshot=present step_pixel_launcher_anr=unknown"},
		{"missing sequence", `[{"metadata":{"status":"FAILED"}}]`, dialog, "step-004-private.png", "step_screenshot=unknown step_pixel_launcher_anr=unknown"},
		{"duplicate sequence", strings.Replace(commands, ":0", ":1", 1), dialog, "step-004-private.png", "step_screenshot=unknown step_pixel_launcher_anr=unknown"},
		{"different stem", commands, dialog, "step-004-other.png", "step_screenshot=unknown step_pixel_launcher_anr=unknown"},
		{"multiple failures", strings.Replace(commands, "COMPLETED", "FAILED", 1), dialog, "step-004-private.png", "step_screenshot=unknown step_pixel_launcher_anr=unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			const base = "maestro-artifacts/android/"
			for name, data := range map[string]string{
				"maestro-exit-code":                             "37",
				base + "commands.json":                          tc.metadata,
				base + "screen-hierarchy/step-001-private.json": dialog,
				base + "screen-hierarchy/step-004-private.json": tc.tree,
				base + "screenshots/" + tc.shot:                 "private",
			} {
				path := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err := writeANRTrialSummary(dir, "failed", anrMetadataResult{}, ""); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(dir, "trial-summary.md"))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(data), tc.want) || strings.Contains(string(data), "private") {
				t.Errorf("want %s, got %s", tc.want, data)
			}
		})
	}
}

func TestJapaneseSystemUISignature(t *testing.T) {
	for _, tc := range []struct{ name, title, waitID, want string }{
		{"missing wait", "「システム UI」は応答していません", "other", "unknown"},
		{"other app", "「別のアプリ」は応答していません", "android:id/aerr_wait", "no_match"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := dialogSignature{nodes: 3}
			s.observe("android:id/alertTitle", tc.title)
			s.observe("android:id/aerr_close", "アプリを閉じる")
			s.observe(tc.waitID, "待機")
			if got := s.marker("System UI"); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// Both Wikipedia captures failed after four completed commands.
func TestWikipediaFailedStep(t *testing.T) {
	for _, tc := range []struct{ locale, panel string }{
		{"en", "pr85.json"},
		{"ja", "wikipedia-ja.json"},
	} {
		t.Run(tc.locale, func(t *testing.T) { checkWikipediaFailedStep(t, tc.panel) })
	}
}

func checkWikipediaFailedStep(t *testing.T, panelFile string) {
	t.Helper()
	dir := t.TempDir()
	root := filepath.Join(dir, "maestro-artifacts", "android")
	if err := os.MkdirAll(filepath.Join(root, "screen-hierarchy"), 0700); err != nil {
		t.Fatal(err)
	}
	const commands = `[
 {"metadata":{"status":"COMPLETED","sequenceNumber":0}},
 {"metadata":{"status":"COMPLETED","sequenceNumber":1}},
 {"metadata":{"status":"COMPLETED","sequenceNumber":2}},
 {"metadata":{"status":"COMPLETED","sequenceNumber":3}},
 {"metadata":{"status":"FAILED","sequenceNumber":4}}
 ]`
	if err := os.WriteFile(filepath.Join(root, "commands.json"), []byte(commands), 0600); err != nil {
		t.Fatal(err)
	}
	for step, fixture := range map[string]string{"step-004": "pixel-launcher/pr85.json", "step-005": "system-ui/" + panelFile} {
		panel, err := os.ReadFile(filepath.Join("testdata", "anr", fixture))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "screen-hierarchy", step+".json"), panel, 0600); err != nil {
			t.Fatal(err)
		}
	}
	_, signature := failedStepEvidence(dir)
	if signature.marker("System UI") != "candidate" || signature.marker("Pixel Launcher") != "no_match" {
		t.Fatal("expected the System UI dialog at the failed fifth step")
	}
}

func failedStepEvidence(dir string) (string, dialogSignature) {
	root, err := os.OpenRoot(filepath.Join(dir, "maestro-artifacts"))
	if err != nil {
		return "unknown", dialogSignature{}
	}
	defer func() { _ = root.Close() }()
	var commands []struct {
		Metadata struct {
			Status         string
			SequenceNumber *uint32
		}
	}
	if !readStepJSON(root, "android/commands.json", &commands) {
		return "unknown", dialogSignature{}
	}
	seen := make(map[uint32]bool)
	var failed *uint32
	for _, cmd := range commands {
		seq := cmd.Metadata.SequenceNumber
		if seq == nil || seen[*seq] || cmd.Metadata.Status == "" {
			return "unknown", dialogSignature{}
		}
		seen[*seq] = true
		if cmd.Metadata.Status == "FAILED" {
			if failed != nil {
				return "unknown", dialogSignature{}
			}
			failed = seq
		}
	}
	if failed == nil {
		return "unknown", dialogSignature{}
	}
	prefix := fmt.Sprintf("step-%03d", uint64(*failed)+1)
	shot := stepArtifact(root, "android/screenshots", prefix, ".png")
	tree := stepArtifact(root, "android/screen-hierarchy", prefix, ".json")
	if shot != "" && tree != "" && shot != tree {
		return "unknown", dialogSignature{}
	}
	screenshot := "unknown"
	if shot != "" {
		screenshot = "present"
	}
	var node stepNode
	var signature dialogSignature
	if tree == "" || !readStepJSON(root, "android/screen-hierarchy/"+tree+".json", &node) || !node.collect(&signature) {
		return screenshot, dialogSignature{}
	}
	return screenshot, signature
}

func stepArtifact(root *os.Root, dir, prefix, ext string) string {
	folder, err := root.Open(dir)
	if err != nil {
		return ""
	}
	defer func() { _ = folder.Close() }()
	entries, err := folder.ReadDir(1025)
	if (err != nil && err != io.EOF) || len(entries) > 1024 {
		return ""
	}
	var found string
	for _, entry := range entries {
		stem, ok := strings.CutSuffix(entry.Name(), ext)
		if !ok || (stem != prefix && !strings.HasPrefix(stem, prefix+"-")) {
			continue
		}
		info, err := entry.Info()
		if found != "" || err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return ""
		}
		found = stem
	}
	return found
}

func readStepJSON(root *os.Root, name string, dest any) bool {
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4<<20 {
		return false
	}
	data, err := root.ReadFile(name)
	return err == nil && json.Unmarshal(data, dest) == nil
}

type stepNode struct {
	Attributes map[string]string
	Children   []stepNode
}

func (n stepNode) collect(s *dialogSignature) bool {
	if len(n.Attributes) == 0 && len(n.Children) == 0 {
		return false
	}
	if len(n.Attributes) > 0 {
		s.nodes++
		s.observe(n.Attributes["resource-id"], n.Attributes["text"])
	}
	for _, child := range n.Children {
		if !child.collect(s) {
			return false
		}
	}
	return true
}
