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
