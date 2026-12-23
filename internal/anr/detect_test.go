package anr

import (
	"strings"
	"testing"
)

// Synthetic UI Automator XML. The titles and IDs come from sanitized Maestro panels.
func TestDetectXML(t *testing.T) {
	const start = `<hierarchy rotation="0"><node package="android" class="android.widget.FrameLayout">`
	const end = `</node></hierarchy>`
	const panel = `<node package="android" resource-id="android:id/parentPanel">`
	const title = `<node package="android" resource-id="android:id/alertTitle" text="Pixel Launcher isn't responding"/>`
	const closeApp = `<node package="android" resource-id="android:id/aerr_close"/>`
	const wait = `<node package="android" resource-id="android:id/aerr_wait"/>`
	const dialog = panel + title + "<node package=\"android\">" + closeApp + wait + "</node></node>"
	const pixel = start + dialog + end
	const declaration = `<?xml version="1.0"?>`
	const confirm = `<node package="android" resource-id="android:id/alertTitle" text="Confirm"/>`
	const titleOnly = start + panel + title + "</node>" + end
	unknown := Finding{Status: "indeterminate"}
	absent := Finding{Status: "not_detected"}
	for _, tt := range []struct {
		name, input string
		want        Finding
	}{
		{"pixel", pixel, Finding{"detected", "android", "Pixel Launcher"}},
		{"other app", strings.Replace(pixel, "Pixel Launcher isn't", "System UI isn’t", 1), Finding{"detected", "android", "System UI"}},
		{"Japanese", strings.Replace(pixel, "Pixel Launcher isn't responding", "「システム UI」は応答していません", 1), Finding{"detected", "android", "システム UI"}},
		{"ordinary UI", start + end, absent},
		{"other alert", start + panel + confirm + "</node>" + end, absent},
		{"ordinary title outside panel", start + confirm + end, absent},
		{"ANR title outside panel", start + title + end, unknown},
		{"unrelated title before ANR", start + confirm + dialog + end, Finding{"detected", "android", "Pixel Launcher"}},
		{"unrelated alert panel before ANR", start + panel + confirm + "</node>" + dialog + end, Finding{"detected", "android", "Pixel Launcher"}},
		{"unrelated alert panel after ANR", start + dialog + panel + confirm + "</node>" + end, Finding{"detected", "android", "Pixel Launcher"}},
		{"two complete ANR panels", start + dialog + dialog + end, unknown},
		{"duplicate title before ANR in panel", strings.Replace(pixel, title, confirm+title, 1), unknown},
		{"duplicate title in panel", strings.Replace(pixel, title, title+confirm, 1), unknown},
		{"initial declaration", declaration + start + end, absent},
		{"UTF-8 BOM before declaration", "\uFEFF" + declaration + pixel, Finding{"detected", "android", "Pixel Launcher"}},
		{"UTF-8 BOM without declaration", "\uFEFF" + start + end, absent},
		{"duplicate BOM", "\uFEFF\uFEFF" + pixel, unknown},
		{"misplaced BOM", declaration + "\uFEFF" + pixel, unknown},
		{"duplicate declaration", declaration + declaration + start + end, unknown},
		{"misplaced declaration", "<!--comment-->" + declaration + pixel, unknown},
		{"missing", "", unknown},
		{"empty", "<hierarchy/>", unknown},
		{"insufficient", "<hierarchy><node/></hierarchy>", unknown},
		{"wrong root", dialog, unknown},
		{"truncated", start + dialog, unknown},
		{"multiple documents", pixel + pixel, unknown},
		{"trailing text", pixel + "junk", unknown},
		{"duplicate attribute", strings.Replace(pixel, "package=", `package="other" package=`, 1), unknown},
		{"duplicate control", strings.Replace(pixel, wait, wait+wait, 1), unknown},
		{"missing wait", strings.Replace(pixel, wait, "", 1), unknown},
		{"missing title", strings.Replace(pixel, title, "", 1), unknown},
		{"title only", titleOnly, unknown},
		{"English suffix only", strings.Replace(titleOnly, "Pixel Launcher ", "", 1), unknown},
		{"curly apostrophe suffix only", strings.Replace(titleOnly, "Pixel Launcher isn't", "isn’t", 1), unknown},
		{"Japanese empty label", strings.Replace(titleOnly, "Pixel Launcher isn't responding", "「」は応答していません", 1), unknown},
		{"Japanese blank label", strings.Replace(titleOnly, "Pixel Launcher isn't responding", "「　」は応答していません", 1), unknown},
		{"unrecognized title", strings.Replace(pixel, "Pixel Launcher isn't responding", "Confirm", 1), unknown},
		{"split panels", start + panel + title + "</node>" + panel + wait + closeApp + "</node>" + end, unknown},
		{"mixed owners", strings.Replace(pixel, wait, strings.Replace(wait, "android", "other", 1), 1), unknown},
		{"hidden panel", strings.Replace(pixel, panel, `<node visible-to-user="false" package="android" resource-id="android:id/parentPanel">`, 1), unknown},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := DetectXML([]byte(tt.input)); got != tt.want {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}
