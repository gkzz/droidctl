package adb

import (
	"bufio"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestANRFlowEvidence(t *testing.T) {
	const dialog = `<hierarchy><node package="android" resource-id="android:id/alertTitle" text="Pixel Launcher isn’t responding"/><node package="android" resource-id="android:id/aerr_close"/><node package="android" resource-id="android:id/aerr_wait"/></hierarchy>`
	for _, tc := range []struct{ name, log, ui, want string }{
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
func launcherANRMarker(dir string) string {
	file, err := os.Open(filepath.Join(dir, "hierarchy.xml"))
	if err != nil {
		return "unknown"
	}
	defer func() { _ = file.Close() }()
	decoder := xml.NewDecoder(file)
	var nodes, titles, closeButtons, waitButtons int
	var root bool
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "unknown"
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		if !root {
			if start.Name.Local != "hierarchy" {
				return "unknown"
			}
			root = true
			continue
		}
		if start.Name.Local != "node" {
			return "unknown"
		}
		nodes++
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
		switch id {
		case "android:id/alertTitle":
			if strings.ReplaceAll(text, "’", "'") == "Pixel Launcher isn't responding" {
				titles++
			}
		case "android:id/aerr_close":
			closeButtons++
		case "android:id/aerr_wait":
			waitButtons++
		}
	}
	if nodes == 0 || titles > 1 || closeButtons > 1 || waitButtons > 1 {
		return "unknown"
	}
	if titles == 1 && closeButtons == 1 && waitButtons == 1 {
		return "candidate"
	}
	if titles == 1 {
		return "unknown"
	}
	return "no_match"
}
