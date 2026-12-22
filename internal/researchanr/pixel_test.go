package researchanr

import (
	"os"
	"strings"
	"testing"
)

func TestDetectPixelLauncher(t *testing.T) {
	data, err := os.ReadFile("../adb/testdata/anr/pixel-launcher/pr85.json")
	if err != nil {
		t.Fatal(err)
	}
	panel := string(data)
	const title = "Pixel Launcher isn't responding"
	want := Finding{"detected", title, [3]string{"android:id/alertTitle", "android:id/aerr_close", "android:id/aerr_wait"}}
	curly := want
	curly.Title = "Pixel Launcher isn’t responding"
	screen := `{"children":[
		{"attributes":{"class":"android.widget.FrameLayout"},"children":[
			{"attributes":{"text":"Input/Keyboard"}}]},
		{"children":[` + panel + `]},
		{"attributes":{"resource-id":"android:id/navigationBarBackground"}}
	]}`
	const titleNode = `{"attributes":{"resource-id":"android:id/alertTitle","text":"Pixel Launcher isn't responding"}}`
	const closeNode = `{"attributes":{"resource-id":"android:id/aerr_close"}}`
	const waitNode = `{"attributes":{"resource-id":"android:id/aerr_wait"}}`
	panelWith := func(nodes ...string) string {
		return `{"attributes":{"resource-id":"android:id/parentPanel"},"children":[` + strings.Join(nodes, ",") + `]}`
	}
	unknown := Finding{Status: "indeterminate"}
	absent := Finding{Status: "not_detected"}
	for _, tc := range []struct {
		name, input string
		want        Finding
	}{
		{"issue 74 signature in PR 85", panel, want},
		{"panel in a larger screen hierarchy", screen, want},
		{"preserve curly apostrophe", strings.Replace(panel, title, curly.Title, 1), curly},
		{"missing close node", panelWith(titleNode, waitNode), unknown},
		{"missing title node", panelWith(closeNode, waitNode), unknown},
		{"other app", strings.Replace(panel, title, "System UI isn't responding", 1), absent},
		{"ordinary screen", `{"attributes":{"text":"Hello"}}`, absent},
		{"missing title text", `{"attributes":{"resource-id":"android:id/parentPanel"},"children":[{"attributes":{"resource-id":"android:id/alertTitle"}}]}`, unknown},
		{"duplicate children key", `{"children":[` + panel + `],"children":[{"attributes":{"text":"Hello"}}]}`, unknown},
		{"duplicate attribute key", `{"attributes":{"text":"Hello","text":"World"}}`, unknown},
		{"missing wait", strings.Replace(panel, "aerr_wait", "other", 1), unknown},
		{"duplicate", `{"children":[` + panel + "," + panel + "]}", unknown},
		{"split", `{"children":[` + strings.Replace(panel, "aerr_wait", "other", 1) + `,{"attributes":{"resource-id":"android:id/aerr_wait"}}]}`, unknown},
		{"empty", "{}", unknown},
		{"invalid", panel + "!", unknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := DetectPixelLauncher([]byte(tc.input)); got != tc.want {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}
