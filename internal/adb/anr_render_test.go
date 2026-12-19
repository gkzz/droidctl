package adb

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBootRenderEvidence(t *testing.T) {
	const raw = "2026-12-19 01:02:02.001 123 124 E ActivityManager: ANR in com.android.systemui\n" +
		"2026-12-19 01:02:03.004 123 124 I RenderEngine: Shader cache generated 122 shaders in 23913 ms\n" +
		"2026-12-19 01:02:04.005 123 124 I SurfaceFlinger: Boot is finished (24418 ms)\n" +
		"2026-12-19 01:02:02.003 123 124 I am_anr : [0,999,com.android.systemui,123,Process failed to complete startup private]\n"
	var data bytes.Buffer
	w := anrEventEvidenceWriter{destination: &splitEvidenceWriter{destination: &data, limit: 4096}}
	if _, err := w.Write([]byte(raw)); err != nil {
		t.Fatal(err)
	}
	if err := w.finish(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "events")
	if err := os.WriteFile(path, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	got := renderEvidence("reboot", true, path)
	for _, want := range []string{"phase=reboot", "source=partial", "shader_ms=23913", "shader_utc=2026-12-19T01:02:03.004Z", "sf_boot_ms=24418", "system_ui_anr_utc=2026-12-19T01:02:02.003Z", "reason=startup_timeout"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "private") {
		t.Fatal("raw details in summary")
	}
}

func TestBootRenderUnknown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events")
	if !strings.Contains(renderEvidence("cold-boot", false, path), "source=unavailable") {
		t.Fatal("missing source")
	}
	raw := "2026-12-19 01:02:02.003 123 124 E ActivityManager: ANR in com.android.systemui.other\n" +
		"2026-12-19 01:02:03.004 123 124 I Other: RenderEngine: Shader cache generated 122 shaders in 23913 ms\n"
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	got := renderEvidence("cold-boot", false, path)
	if !strings.Contains(got, "system_ui_anr_utc=unknown") || !strings.Contains(got, "shader_ms=unknown") {
		t.Fatal(got)
	}
}

func TestSystemUIDropBox(t *testing.T) {
	for _, tc := range []struct{ name, raw, want string }{
		{"main", "Process: com.android.systemui\nCmd line: com.android.systemui\n\"main\" prio=5 tid=1 Native\n  at android.view.SurfaceControl.getGPUContextPriority(Native method)\n  at com.android.systemui.SystemUIApplication.onCreate(private)\n", "present"},
		{"other process", "Process: com.example.private\n\"main\"\n at android.view.SurfaceControl.getGPUContextPriority(Native method)\n", "unknown"},
		{"other thread", "Process: com.android.systemui\n\"main\" prio=5\n\"worker\"\n at android.view.SurfaceControl.getGPUContextPriority(Native method)\n at com.android.systemui.SystemUIApplication.onCreate(private)\n", "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			useANRLogADB(t, `[ "$*" = "-t 17 shell dumpsys dropbox --print system_app_anr" ] || exit 99
cat <<'END'
`+tc.raw+"END\n")
			got := systemUIStack(t.Context(), 17, t.TempDir())
			if !strings.Contains(got, "gpu_priority_on_create="+tc.want) || !strings.Contains(got, "status=captured") || strings.Contains(got, "private") {
				t.Fatal(got)
			}
		})
	}
}

func TestBootRenderUTCAndCoverage(t *testing.T) {
	const prefix = "2026-12-19 01:02:03.004 +0000 123 124 I "
	const shader = "RenderEngine: Shader cache generated 122 shaders in 23913 ms"
	const boot = "SurfaceFlinger: Boot is finished (24418 ms)"
	for _, tc := range []struct {
		name, raw string
		want      []string
	}{
		{"UTC offset", prefix + shader + "\n" + prefix + boot + "\n" + prefix + "am_anr : [0,999,com.android.systemui,123,Input dispatching timed out private]", []string{"rows=3 parsed=3", "shader_candidates=1 shader_matches=1", "sf_boot_candidates=1 sf_boot_matches=1", "shader_ms=23913", "sf_boot_ms=24418", "system_ui_anr_utc=2026-12-19T01:02:03.004Z", "reason=input_timeout"}},
		{"no markers", prefix + "Watchdog: private", []string{"rows=1 parsed=1", "shader_candidates=0 shader_matches=0", "sf_boot_candidates=0 sf_boot_matches=0"}},
		{"unrecognized payload", prefix + "RenderEngine: Shader cache generated private\n" + prefix + "SurfaceFlinger: Boot is finished (private)", []string{"rows=2 parsed=2", "shader_candidates=1 shader_matches=0", "sf_boot_candidates=1 sf_boot_matches=0", "shader_ms=unknown", "sf_boot_ms=unknown"}},
		{"invalid clock", "2026-02-30 01:02:03.004 +0000 123 124 I " + shader + "\n" + strings.Replace(prefix, "+0000", "+0900", 1) + boot, []string{"rows=2 parsed=0", "shader_candidates=1 shader_matches=0", "sf_boot_candidates=1 sf_boot_matches=0", "sf_boot_ms=unknown"}},
		{"first match", prefix + shader + "\n" + prefix + strings.Replace(shader, "23913", "99999", 1), []string{"shader_candidates=2 shader_matches=2", "shader_ms=23913"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "events")
			if err := os.WriteFile(path, []byte(tc.raw), 0600); err != nil {
				t.Fatal(err)
			}
			got := renderEvidence("reboot", false, path)
			if strings.Contains(got, "private") {
				t.Fatal("published private input")
			}
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Fatalf("missing %q in %q", want, got)
				}
			}
		})
	}
}

func TestSystemUIANRReasonSource(t *testing.T) {
	const prefix = "2026-12-19 01:02:03.004 +0000 123 124 "
	const activity = prefix + "E ActivityManager: ANR in com.android.systemui\n"
	const event = prefix + "I am_anr : [0,999,com.android.systemui,-1,"
	for _, tc := range []struct{ name, raw, want string }{
		{"activity only", activity + prefix + "E ActivityManager: Reason: Input dispatching timed out private\n", "reason=unknown anr_source=activity_manager reason_status=no_event"},
		{"unrecognized", activity + event + "private]\n", "reason=unknown anr_source=am_anr reason_status=unrecognized"},
		{"missing reason", event + "]\n", "reason=unknown anr_source=am_anr reason_status=empty"},
		{"broadcast", event + "Broadcast of Intent { private }]\n", "reason=broadcast anr_source=am_anr reason_status=classified"},
		{"wrong app", prefix + "I am_anr : [0,999,com.example,-1,Input dispatching timed out private]\n", "reason=unknown anr_source=unknown reason_status=no_event"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "events")
			if err := os.WriteFile(path, []byte(tc.raw), 0600); err != nil {
				t.Fatal(err)
			}
			got := renderEvidence("reboot", false, path)
			if !strings.Contains(got, tc.want) || strings.Contains(got, "private") {
				t.Fatal(got)
			}
		})
	}
}
