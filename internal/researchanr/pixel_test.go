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
	unknown := Finding{Status: "indeterminate"}
	absent := Finding{Status: "not_detected"}
	for _, tc := range []struct {
		name, input string
		want        Finding
	}{
		{"issue 74 signature in PR 85", panel, want},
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
