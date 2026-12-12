package adb

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

const anrGuestConfigurationCommand = `
for property in ro.build.id ro.build.fingerprint ro.build.version.sdk ro.kernel.qemu ro.product.locale persist.sys.locale; do
  printf '%s=%s\n' "$property" "$(getprop "$property")"
done
printf 'page_size=%s\n' "$(getconf PAGE_SIZE)"
wm size
wm density
`

func readANRGuestConfiguration(parent context.Context, transport uint64, evidence, expectedPageSize string) string {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	if verifyFrameworkTransport(ctx, transport) != nil {
		return formatANRGuestConfiguration("", expectedPageSize)
	}
	probe := runFrameworkProbe(ctx, transport, []string{anrGuestConfigurationCommand})
	rawStatus := "captured"
	if err := os.WriteFile(filepath.Join(evidence, "guest-configuration.stdout.log"), []byte(probe.Stdout), 0600); err != nil {
		rawStatus = "unavailable"
	}
	return fmt.Sprintf("%s probe_status=%s raw_capture=%s",
		formatANRGuestConfiguration(probe.Stdout, expectedPageSize), probe.Status, rawStatus)
}

var (
	anrPropertyValue   = regexp.MustCompile(`^[a-zA-Z0-9_./:+-]{1,256}$`)
	anrPositiveInteger = regexp.MustCompile(`^[1-9][0-9]{0,6}$`)
	anrDisplaySize     = regexp.MustCompile(`^[1-9][0-9]{0,4}x[1-9][0-9]{0,4}$`)
)

func formatANRGuestConfiguration(raw, expectedPageSize string) string {
	values := make(map[string]string)
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if key, value, ok := strings.Cut(line, "="); ok {
			values[key] = value
		} else if key, value, ok := strings.Cut(line, ": "); ok {
			values[key] = value
		}
	}
	valid := func(key string, pattern *regexp.Regexp) string {
		if value := values[key]; pattern.MatchString(value) {
			return value
		}
		return "unavailable"
	}
	preferOverride := func(field string, pattern *regexp.Regexp) string {
		if value := valid("Override "+field, pattern); value != "unavailable" {
			return value
		}
		return valid("Physical "+field, pattern)
	}
	pageSize, pageSizeCheck := valid("page_size", anrPositiveInteger), "unavailable"
	switch {
	case expectedPageSize != "4096" && expectedPageSize != "16384":
		expectedPageSize, pageSizeCheck = "unspecified", "not_requested"
	case pageSize == expectedPageSize:
		pageSizeCheck = "matches"
	case pageSize != "unavailable":
		pageSizeCheck = "mismatch"
	}
	qemu := values["ro.kernel.qemu"]
	if qemu != "0" && qemu != "1" {
		qemu = "unavailable"
	}
	return fmt.Sprintf("Guest configuration: build_id=%s fingerprint=%s api=%s qemu=%s page_size=%s expected_page_size=%s page_size_check=%s display=%s density=%s product_locale=%s persistent_locale=%s",
		valid("ro.build.id", anrPropertyValue), valid("ro.build.fingerprint", anrPropertyValue), valid("ro.build.version.sdk", anrPositiveInteger),
		qemu, pageSize, expectedPageSize, pageSizeCheck, preferOverride("size", anrDisplaySize), preferOverride("density", anrPositiveInteger),
		valid("ro.product.locale", anrPropertyValue), valid("persist.sys.locale", anrPropertyValue))
}

func TestANRGuestConfigurationRecordsEffectiveValues(t *testing.T) {
	input := `ro.build.id=ANDROID.TEST
ro.build.fingerprint=google/test/device:17/TEST/123:userdebug/dev-keys
ro.build.version.sdk=37
ro.kernel.qemu=1
page_size=4096
Physical size: 320x640
Override size: 1080x2400
Physical density: 160
Override density: 420
`
	got := formatANRGuestConfiguration(input, "16384")
	for _, field := range []string{
		"build_id=ANDROID.TEST", "fingerprint=google/test/device:17/TEST/123:userdebug/dev-keys",
		"api=37", "qemu=1", "page_size=4096", "expected_page_size=16384", "page_size_check=mismatch",
		"display=1080x2400", "density=420",
	} {
		if !strings.Contains(got, field) {
			t.Errorf("unexpected configuration %q, missing %q", got, field)
		}
	}
}

func TestANRGuestConfigurationKeepsInvalidOutputPrivate(t *testing.T) {
	input := "ro.build.id=private build\nro.build.fingerprint=private detail\npage_size=unknown\nPhysical size: 320x640\nOverride size: invalid\n"
	got := formatANRGuestConfiguration(input, "4096")
	for _, field := range []string{"build_id=unavailable", "fingerprint=unavailable", "page_size_check=unavailable", "display=320x640"} {
		if !strings.Contains(got, field) {
			t.Errorf("unexpected configuration %q, missing %q", got, field)
		}
	}
	if strings.Contains(got, "private") {
		t.Fatalf("unvalidated guest data in public metadata: %q", got)
	}
}
