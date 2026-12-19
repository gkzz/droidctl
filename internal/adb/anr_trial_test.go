package adb

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestANRSetupFailureDiagnostic(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the ANR research trial requires Linux")
	}
	bin := t.TempDir()
	for name, script := range map[string]string{
		"git": `if [ "$TEST_INSTALL_CASE" = wikipedia-install ]; then echo 8ec7a86df33604d76b356e55182bd778aa93ff1b; else echo 2798268c9468b14be320d7a1126c7cee7eaf3bc3; fi`,
		"adb": `if [ "$1" = devices ]; then
  id=1
  if { [ "$TEST_INSTALL_CASE" = metadata-transport-replaced ] && [ -f "$DROIDCTL_ANR_EVIDENCE/metadata-failure-ran" ]; } ||
    { [ "$TEST_INSTALL_CASE" = install-transport-replaced ] && [ -f "$DROIDCTL_ANR_EVIDENCE/install.log" ]; }; then
    id=2
  fi
  if [ "$TEST_INSTALL_CASE" = metadata-transport-lost ] && [ -f "$DROIDCTL_ANR_EVIDENCE/metadata-failure-ran" ]; then
    printf 'List of devices attached\n'
  else
    printf 'List of devices attached\nemulator-5554 device transport_id:%s\n' "$id"
  fi
elif [ "${3:-}" = install ]; then
  apk=demo_app.apk
  if [ "$TEST_INSTALL_CASE" = wikipedia-install ]; then apk=wikipedia.apk; fi
  if [ "$#" -ne 5 ] || [ "$1" != -t ] || [ "$2" != 1 ] || [ "$4" != -r ] || [ "$5" != "e2e/apps/$apk" ]; then
    exit 99
  fi
  install_count=0
  if [ -f "$DROIDCTL_ANR_EVIDENCE/install-invocation-count" ]; then
    read -r install_count < "$DROIDCTL_ANR_EVIDENCE/install-invocation-count"
  fi
  install_count=$((install_count + 1))
  printf '%s\n' "$install_count" > "$DROIDCTL_ANR_EVIDENCE/install-invocation-count"
  printf '%s' "$TEST_INSTALL_OUTPUT" >&2
  exit "$TEST_INSTALL_STATUS"
elif [ "${3:-}" = shell ]; then
  case "$4:${5:-}" in
    am:get-config) stage=am_get_config ;;
    getprop:persist.sys.locale) stage=getprop_persist.sys.locale ;;
    wm:size) stage=wm_size ;;
    wm:density) stage=wm_density ;;
    *) stage= ;;
  esac
  fail_metadata=0
  case "$TEST_INSTALL_CASE:$stage" in
    metadata-multiple:wm_size|metadata-multiple:wm_density|metadata-multiple:getprop_persist.sys.locale)
      fail_metadata=1
      ;;
    metadata-am_get_config:am_get_config|metadata-wm_size:wm_size|metadata-wm_density:wm_density|metadata-transport-replaced:am_get_config|metadata-transport-lost:am_get_config|metadata-diagnostic-failed:wm_size|metadata-system-server-changed:wm_size)
      if [ ! -f "$DROIDCTL_ANR_EVIDENCE/metadata-failure-ran" ]; then
        fail_metadata=1
        : > "$DROIDCTL_ANR_EVIDENCE/metadata-failure-ran"
      fi
      ;;
  esac
  if [ "$fail_metadata" = 1 ]; then
    if [ "$stage" = am_get_config ]; then
      printf 'config: private partial output\n'
      printf 'cmd: Failure calling service activity: Broken pipe (32)\n'
    else
      printf 'cmd: Failure calling service window: Broken pipe (32)\n'
    fi
    printf 'private metadata error\n' >&2
    exit "${TEST_METADATA_FAILURE_STATUS:-224}"
  fi
  if [ "$TEST_INSTALL_CASE" = metadata-diagnostic-failed ] &&
    { [ "$4" = service ] || [ "$4" = logcat ]; }; then
    printf 'private diagnostic error\n' >&2
    exit 73
  fi
  case "$4" in
    *MEMINFO_BEGIN*)
      if [ "$TEST_INSTALL_CASE" = malformed-memory ]; then
        printf 'PID=4242\nPM=package:/system/framework/framework-res.apk\nMEMINFO_BEGIN\nMemTotal: private detail kB\nMemAvailable: -1 kB\nMemFree: 12 kB\nSwapTotal: 65536 kB\nSwapFree: 32768 kB\nMEMINFO_END\nPSI_BEGIN\nsome avg10=private avg60=1.00 avg300=1.00 total=5\nPSI_END\nZYGOTE=running\nSERVICEMANAGER=running\n'
      else
        printf 'PID=4242\nPM=package:/system/framework/framework-res.apk\nMEMINFO_BEGIN\nMemTotal: 2097152 kB\nMemAvailable: 123456 kB\nMemFree: 65432 kB\nSwapTotal: 65536 kB\nSwapFree: 32768 kB\nMEMINFO_END\nPSI_BEGIN\nsome avg10=0.10 avg60=0.20 avg300=0.30 total=12345\nfull avg10=0.01 avg60=0.02 avg300=0.03 total=6789\nPSI_END\nZYGOTE=running\nSERVICEMANAGER=running\n'
      fi
      ;;
    'service check activity') printf 'Service activity: found\n' ;;
    'service check package') printf 'Service package: found\n' ;;
    'service check window') printf 'Service window: found\n' ;;
    'pm path android') printf 'package:/system/framework/framework-res.apk\n' ;;
    'dmesg | tail -n 500')
      if [ "$TEST_INSTALL_CASE" = kernel-unavailable ]; then
        printf 'private dmesg denied\n' >&2
        exit 1
      fi
      printf 'Out of memory: Killed process 5252 (system_server) score 900 or sacrifice child\n'
      ;;
    'logcat -b kernel -d -t 500 -v brief')
      printf 'private kernel fallback detail\n' >&2
      exit 1
      ;;
    'logcat -b system -d -t 500 -v brief') printf 'E/lmkd: Kill private process detail\n' ;;
    'logcat -b crash -d -t 500 -v brief') printf 'FATAL EXCEPTION IN SYSTEM PROCESS private crash detail\n' ;;
    'logcat -b events -d -t 500 -v brief'|'logcat -b main -d -t 500 -v brief') printf 'private harmless log detail\n' ;;
  esac
  case "$4" in
    pidof)
      if [ "$TEST_INSTALL_CASE" = metadata-system-server-changed ] &&
        [ -f "$DROIDCTL_ANR_EVIDENCE/metadata-failure-ran" ]; then
        printf '5252\n'
      else
        printf '4242\n'
      fi
      ;;
    service) printf 'Service %s: found\n' "$6" ;;
    cat)
      case "$5" in
        /proc/pressure/cpu)
          printf 'some avg10=12.34 avg60=9.87 avg300=1.00 total=12345\n'
          ;;
        /proc/meminfo)
          if [ "$TEST_INSTALL_CASE" = malformed-memory ]; then
            printf 'MemTotal: private detail kB\nMemAvailable: -1 kB\nMemFree: 12 kB\nSwapTotal: 4 kB\nSwapFree: 5 kB\n'
          else
            printf 'MemTotal: 2097152 kB\nMemAvailable: 123456 kB\nMemFree: 65432 kB\nSwapTotal: 65536 kB\nSwapFree: 32768 kB\n'
          fi
          ;;
        /proc/pressure/memory)
          if [ "$TEST_INSTALL_CASE" = malformed-memory ]; then
            printf 'some avg10=private avg60=1.00 avg300=1.00 total=5\n'
          else
            printf 'some avg10=0.10 avg60=0.20 avg300=0.30 total=12345\nfull avg10=0.01 avg60=0.02 avg300=0.03 total=6789\n'
          fi
          ;;
      esac
      ;;
    am) printf 'config: en-rUS-v37\n' ;;
    getprop)
      case "$5" in
        ro.build.id) echo BUILD ;;
        ro.build.fingerprint) echo synthetic/product/device:17/build/1:user/test-keys ;;
        ro.product.locale) echo en-US ;;
        sys.boot_completed) printf '1\n' ;;
        init.svc.zygote|init.svc.servicemanager) printf 'running\n' ;;
      esac
      ;;
    wm)
      case "$5" in
        size) printf 'Physical size: 320x640\n' ;;
        density) printf 'Physical density: 160\n' ;;
      esac
      ;;
    "stat -f -c '%a %S %s %b %f %c %d' /data")
      [ "$#" -eq 4 ] || exit 99
      case "$TEST_INSTALL_CASE" in
        offline) printf 'private stat error\n' >&2; exit 81 ;;
        df-command-failed) printf '0 4096 16384 2000000 0 10000 9000\n'; exit 73 ;;
        df-parse-failed) printf '0 0 16384 2000000 0 10000 9000\n'; exit 0 ;;
        pm-storage) printf '0 4096 16384 2000000 0 10000 0\n'; exit 0 ;;
      esac
      printf '8192 4096 16384 2000000 10000 10000 9000\r\n'
      ;;
    df|pm|getconf)
      if [ "$TEST_INSTALL_CASE" = offline ] && [ "$4" = pm ] && [ -f "$DROIDCTL_ANR_EVIDENCE/install.log" ]; then
        printf 'package:/system/framework/framework-res.apk\n'
        exit 0
      fi
      if [ "$TEST_INSTALL_CASE" = offline ]; then
        printf 'private guest diagnostic error\n' >&2
        exit 81
      fi
      case "$4" in
        df)
          case "$TEST_INSTALL_CASE" in
            df-timeout) printf 'private df timeout\n' >&2; exit 124 ;;
            df-command-failed) printf 'private df failure\n' >&2; exit 73 ;;
            df-parse-failed) printf 'unexpected private df format\n'; exit 0 ;;
            pm-storage) exit 124 ;;
          esac
          printf 'Filesystem 1K-blocks Used Available Use%% Mounted on\n/private/device 123456 10000 113456 9%% /data\n'
          ;;
        pm) printf 'package:/private/framework.apk\n' ;;
        getconf) printf '16384\n' ;;
      esac
      ;;
  esac
elif [ "${3:-}" = logcat ]; then
  if [ "${5:-}" = crash ]; then
    printf 'FATAL EXCEPTION IN SYSTEM PROCESS: private crash detail\n'
  elif [ "${5:-}" = system ]; then
    printf 'E/PackageInstallerSession( 42): private session detail\nE/installd( 42): private install detail\nE/StorageManager( 42): no space left on device private detail\nE/system_server( 42): private framework detail\n'
  fi
fi`,
		"make": "exit 2",
		"mise": `if [ "${TEST_INSTALL_CASE:-}" = android-16-install ] && [ "${ANDROID_VERSION:-}" = 16 ]; then exit 43; fi
exit 42`,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name, output, want, evidence string
		status                       int
		override, missing            bool
	}{
		{"wikipedia-install", "Success", "Maestro version verification failed.", "", 42, false, false},
		{"install-succeeded", "Success", "Maestro version verification failed.", "", 42, false, false},
		{"android-16-install", "Success", "Maestro version verification failed.", "", 43, false, false},
		{"malformed-memory", "synthetic install error", "APK installation failed (adb install, exit=1, reason=unclassified).", "", 1, false, false},
		{"kernel-unavailable", "synthetic install error", "APK installation failed (adb install, exit=1, reason=unclassified).", "", 1, false, false},
		{"package-manager", "adb: failed to install /private/example.apk: Failure [INSTALL_FAILED_NO_MATCHING_ABIS: private message]", "APK installation failed (adb install, exit=1, reason=INSTALL_FAILED_NO_MATCHING_ABIS).", "mode=unknown pm_response=failure pm_code=INSTALL_FAILED_NO_MATCHING_ABIS log_state=nonempty", 1, false, false},
		{"unknown-code", "adb: failed to install /private/example.apk: Failure [INSTALL_FAILED_PRIVATE_MESSAGE]", "APK installation failed (adb install, exit=1, reason=pm_failure_other).", "mode=unknown pm_response=failure pm_code=unknown log_state=nonempty", 1, false, false},
		{"unrecognized", "private unrecognized text", "APK installation failed (adb install, exit=1, reason=unclassified).", "mode=unknown pm_response=unobserved pm_code=unknown log_state=nonempty", 1, false, false},
		{"broken-pipe", "Performing Streamed Install\nadb: error: Broken pipe\nFailure [INSTALL_FAILED_INTERNAL_ERROR: private detail]", "APK installation failed (adb install, exit=1, reason=broken_pipe).", "mode=streamed pm_response=failure pm_code=INSTALL_FAILED_INTERNAL_ERROR log_state=nonempty", 1, false, false},
		{"pm-storage", "Performing Streamed Install\r\nadb: failed to install /private/example.apk: \r\nException occurred while executing 'install':\r\njava.lang.IllegalStateException: java.io.IOException: Requested internal only, but not enough space for private app\r\n\tat com.android.server.pm.PackageInstallerService.createSessionInternal(PackageInstallerService.java:123)\r\nCaused by: java.io.IOException: no space left on device private path\r\n", "APK installation failed (adb install, exit=1, reason=pm_exception).", "pm_operation=install pm_exception_class=illegal_state pm_install_stage=create_session pm_cause=no_space pm_cause_class=io", 1, false, false},
		{"pm-allocation", "Exception occurred while executing 'install':\nandroid.os.ParcelableException: java.io.IOException: No special requests, but no room on allowed volumes. private detail\n\tat com.android.server.pm.PackageInstallerService.createSessionInternal(PackageInstallerService.java:123)\n", "APK installation failed (adb install, exit=1, reason=pm_exception).", "storage_signal=allocation", 1, false, false},
		{"enospc", "adb: failed to write: ENOSPC private detail\n", "APK installation failed (adb install, exit=1, reason=no_space).", "storage_signal=enospc", 1, false, false},
		{"pm-security", "Exception occurred while executing 'install-write':\njava.lang.SecurityException: Neither user 1234 nor current process has private permission\n\tat com.android.server.pm.PackageManagerShellCommand.runInstallWrite(PackageManagerShellCommand.java:67)", "APK installation failed (adb install, exit=1, reason=pm_exception).", "pm_operation=install_write pm_exception_class=security pm_install_stage=write_split pm_cause=permission_denied pm_cause_class=unknown", 1, false, false},
		{"pm-unknown", "Exception occurred while executing 'install-commit':\r\ncom.example.PrivateFailure: private detail\r\n\tat private.Stack.frame(Private.java:1)\r\nCaused by: private.UnknownCause: private cause\r\n", "APK installation failed (adb install, exit=1, reason=pm_exception).", "pm_operation=install_commit pm_exception_class=unknown pm_install_stage=unknown pm_cause=unknown pm_cause_class=unknown", 1, false, false},
		{"offline", "adb: error: device offline", "APK installation failed (adb install, exit=1, reason=device_offline).", "mode=unknown pm_response=unobserved pm_code=unknown log_state=nonempty", 1, false, false},
		{"timeout", "", "APK installation failed (adb install, exit=124, reason=timeout).", "mode=unknown pm_response=unobserved pm_code=unknown log_state=empty", 124, false, false},
		{"df-timeout", "install failed", "APK installation failed (adb install, exit=1, reason=unclassified).", "mode=unknown pm_response=unobserved pm_code=unknown log_state=nonempty", 1, false, false},
		{"df-command-failed", "install failed", "APK installation failed (adb install, exit=1, reason=unclassified).", "mode=unknown pm_response=unobserved pm_code=unknown log_state=nonempty", 1, false, false},
		{"df-parse-failed", "install failed", "APK installation failed (adb install, exit=1, reason=unclassified).", "mode=unknown pm_response=unobserved pm_code=unknown log_state=nonempty", 1, false, false},
		{"install-transport-replaced", "synthetic install error", "APK installation failed (adb install, exit=1, reason=unclassified).", "mode=unknown pm_response=unobserved pm_code=unknown log_state=nonempty", 1, false, false},
		{"local-override", "", "APK installation blocked by local/android.env.", "", 1, true, false},
		{"missing-apk", "", "APK installation blocked: demo_app.apk is missing, empty, or unreadable.", "", 1, false, true},
		{"metadata-am_get_config", "synthetic install error", "APK installation failed (adb install, exit=1, reason=unclassified).", "metadata_status=partial metadata_failure_count=1 metadata_first_failure=am_get_config", 1, false, false},
		{"metadata-transport-replaced", "synthetic install error", "Dedicated AVD transport verification failed before installation.", "", 1, false, false},
		{"metadata-transport-lost", "synthetic install error", "Dedicated AVD transport verification failed before installation.", "", 1, false, false},
		{"metadata-wm_size", "install error after metadata", "APK installation failed (adb install, exit=1, reason=unclassified).", "metadata_status=partial metadata_failure_count=1 metadata_first_failure=wm_size", 1, false, false},
		{"metadata-wm_density", "install error after metadata", "APK installation failed (adb install, exit=1, reason=unclassified).", "metadata_status=partial metadata_failure_count=1 metadata_first_failure=wm_density", 1, false, false},
		{"metadata-multiple", "install error after metadata", "APK installation failed (adb install, exit=1, reason=unclassified).", "metadata_status=partial metadata_failure_count=3 metadata_first_failure=getprop_persist.sys.locale", 1, false, false},
		{"metadata-diagnostic-failed", "install error after metadata", "APK installation failed (adb install, exit=1, reason=unclassified).", "Framework after metadata_failure:", 1, false, false},
		{"metadata-system-server-changed", "install error after metadata", "APK installation failed (adb install, exit=1, reason=unclassified).", "System server: phase=metadata_failure pid=5252 pid_state=changed", 1, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkout, evidence := t.TempDir(), t.TempDir()
			apk := "demo_app.apk"
			t.Setenv("DROIDCTL_ANR_FLOW", "")
			if tc.name == "wikipedia-install" {
				apk = "wikipedia.apk"
				t.Setenv("DROIDCTL_ANR_FLOW", "wikipedia")
			}
			if !tc.missing {
				apps := filepath.Join(checkout, "e2e", "apps")
				if err := os.MkdirAll(apps, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(apps, apk), []byte("synthetic APK"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.override {
				if err := os.Mkdir(filepath.Join(checkout, "local"), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(checkout, "local/android.env"), nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			installStatus := tc.status
			if tc.name == "wikipedia-install" || tc.name == "install-succeeded" || tc.name == "android-16-install" {
				installStatus = 0
			}
			t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
			t.Setenv("ADB_SERVER_SOCKET", "tcp:127.0.0.1:5037")
			t.Setenv("ANDROID_SERIAL", researchSerial)
			t.Setenv("DROIDCTL_ANR_EVIDENCE", evidence)
			t.Setenv("TEST_INSTALL_OUTPUT", tc.output)
			t.Setenv("TEST_INSTALL_STATUS", strconv.Itoa(installStatus))
			t.Setenv("TEST_INSTALL_CASE", tc.name)
			t.Setenv("DROIDCTL_ANR_ANDROID_VERSION", "17")
			if tc.name == "android-16-install" {
				t.Setenv("DROIDCTL_ANR_ANDROID_VERSION", "16")
			}
			var captured bytes.Buffer
			trial := anrUnicodeTrial{
				endpoint: "127.0.0.1:5037", checkout: checkout, evidence: evidence,
				transport: 1, output: &captured,
			}
			status := trial.run(ctx)
			out := captured.Bytes()
			if tc.name == "wikipedia-install" {
				if trial.cpuPressure.value != "12.34" || trial.cpuPressure.status != "success" {
					t.Errorf("CPU pressure = status:%q value:%q", trial.cpuPressure.status, trial.cpuPressure.value)
				}
				if !strings.Contains(string(out), "CPU pressure before_install: status=success some_avg10=12.34") {
					t.Errorf("missing CPU pressure log line in %q", out)
				}
			}
			if trial.firstAttemptTiming != "" || strings.Contains(string(out), "maestro_first_attempt_ms=") {
				t.Fatal("reported a flow duration before starting Maestro")
			}
			if status != tc.status {
				t.Fatalf("want exit code %d, got %d, output %q", tc.status, status, out)
			}
			if !strings.Contains(string(out), tc.want) || strings.Contains(strings.ToLower(string(out)), "private") {
				t.Errorf("want safe diagnostic %q, got %q", tc.want, out)
			}
			raw, err := os.ReadFile(filepath.Join(evidence, "install.log"))
			if tc.name == "install-succeeded" {
				for _, want := range []string{
					"APK installation completed.",
					"Storage install_success: stat_exit=0 stat_state=parsed total_kib=8000000 available_kib=32768",
					"Host storage install_success:",
					"Memory before_install: MemTotal_kib=2097152 MemAvailable_kib=123456 MemFree_kib=65432 SwapTotal_kib=65536 SwapFree_kib=32768",
					"Memory install_success: MemTotal_kib=2097152 MemAvailable_kib=123456 MemFree_kib=65432 SwapTotal_kib=65536 SwapFree_kib=32768",
				} {
					if !strings.Contains(string(out), want) {
						t.Errorf("missing storage evidence %q", want)
					}
				}
			}
			if tc.name == "broken-pipe" {
				for _, want := range []string{
					"Memory before_install: MemTotal_kib=2097152 MemAvailable_kib=123456 MemFree_kib=65432 SwapTotal_kib=65536 SwapFree_kib=32768",
					"Memory install_failure: MemTotal_kib=2097152 MemAvailable_kib=123456 MemFree_kib=65432 SwapTotal_kib=65536 SwapFree_kib=32768",
					"Framework recovery: attempts=1",
					"pm_failures=0",
					"result=observed",
					"Framework recovery-01 PM: status=responded",
					"kernel_log_source=dmesg kernel_oom=present",
				} {
					if !strings.Contains(string(out), want) {
						t.Errorf("missing post-failure framework evidence %q in %q", want, out)
					}
				}
				if strings.Contains(string(out), "private") {
					t.Errorf("raw framework diagnostics escaped into job output: %q", out)
				}
				count, err := os.ReadFile(filepath.Join(evidence, "install-invocation-count"))
				if err != nil || string(count) != "1\n" {
					t.Errorf("APK install should run exactly once, count=%q err=%v", count, err)
				}
				for _, name := range []string{
					"framework-before_install-guest.stdout.log",
					"framework-install_failure-guest.stdout.log",
					"framework-install_failure-kernel-dmesg.stdout.log",
				} {
					if _, err := os.Stat(filepath.Join(evidence, name)); err != nil {
						t.Errorf("missing private framework evidence %s: %v", name, err)
					}
				}
			}
			if tc.name == "kernel-unavailable" {
				if !strings.Contains(string(out), "kernel_log_source=unavailable kernel_oom=unavailable") {
					t.Errorf("unavailable kernel evidence should be distinguished from no marker: %q", out)
				}
				for _, name := range []string{
					"framework-install_failure-kernel-dmesg.stderr.log",
					"framework-install_failure-kernel-logcat.stderr.log",
				} {
					if raw, err := os.ReadFile(filepath.Join(evidence, name)); err != nil || !strings.Contains(string(raw), "private") {
						t.Errorf("kernel diagnostics should remain in private evidence %s: %v", name, err)
					}
				}
				if strings.Contains(string(out), "private") {
					t.Errorf("kernel diagnostic detail escaped into job output: %q", out)
				}
			}
			if tc.name == "malformed-memory" {
				for _, want := range []string{
					"MemTotal_kib=unavailable",
					"MemAvailable_kib=unavailable",
					"SwapTotal_kib=65536",
				} {
					if !strings.Contains(string(out), want) {
						t.Errorf("malformed guest memory value should be unavailable, missing %q in %q", want, out)
					}
				}
				if strings.Contains(string(out), "private detail") || strings.Contains(string(out), "avg10=private") {
					t.Errorf("malformed private framework data escaped into job output: %q", out)
				}
			}
			metadataFailure := strings.HasPrefix(tc.name, "metadata-")
			transportFailure := tc.name == "metadata-transport-replaced" || tc.name == "metadata-transport-lost"
			if tc.override || tc.missing || transportFailure {
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("installer ran after transport revalidation failed: %v", err)
				}
			} else if err != nil || !strings.Contains(string(raw), tc.output) {
				t.Fatalf("private install log lost the original output: %v", err)
			}
			if metadataFailure {
				if tc.name != "metadata-transport-replaced" && tc.name != "metadata-transport-lost" {
					for _, probe := range metadataProbeNames(tc.name) {
						for _, suffix := range []string{"stdout", "stderr"} {
							raw, err = os.ReadFile(filepath.Join(evidence, "metadata-"+probe+"."+suffix+".log"))
							if err != nil {
								t.Fatalf("missing private metadata %s evidence for %s: %v", suffix, probe, err)
							}
							if suffix == "stderr" && !strings.Contains(string(raw), "private metadata error") {
								t.Errorf("private metadata stderr lost the original error for %s", probe)
							}
							if strings.Contains(string(out), "private metadata error") || strings.Contains(string(out), "Broken pipe (32)") {
								t.Errorf("raw metadata error escaped to job output: %q", out)
							}
						}
					}
				}
			}
			if tc.name == "metadata-am_get_config" {
				if !strings.Contains(string(out), "Effective Android resource configuration: unavailable") {
					t.Errorf("want unavailable resource configuration, got %q", out)
				}
				raw, err = os.ReadFile(filepath.Join(evidence, "metadata-am_get_config.stdout.log"))
				if err != nil || !strings.Contains(string(raw), "cmd: Failure calling service activity: Broken pipe (32)") {
					t.Fatalf("private configuration log lost the original stdout: %v", err)
				}
				if !strings.Contains(string(out), "metadata_probe=am_get_config state=unavailable exit=224 binder_error=activity_binder_error") {
					t.Errorf("want sanitized activity binder label, got %q", out)
				}
			}
			if metadataFailure && !transportFailure {
				status, err := os.ReadFile(filepath.Join(evidence, "metadata-status"))
				if err != nil || string(status) != "partial\n" {
					t.Errorf("metadata status evidence should be partial: %q, %v", status, err)
				}
				status, err = os.ReadFile(filepath.Join(evidence, "apk-install-status"))
				if err != nil || string(status) != "failed\n" {
					t.Errorf("metadata failure should not replace the APK install failure status: %q, %v", status, err)
				}
				if !strings.Contains(string(out), "metadata_status=partial") || !strings.Contains(string(out), "metadata_failure_count=") {
					t.Errorf("metadata status summary missing: %q", out)
				}
			}
			if !metadataFailure && !tc.override && !tc.missing && tc.name != "install-transport-replaced" {
				metadataStatus, err := os.ReadFile(filepath.Join(evidence, "metadata-status"))
				if err != nil || string(metadataStatus) != "complete\n" {
					t.Errorf("successful metadata probes should be recorded independently: %q, %v", metadataStatus, err)
				}
				apkStatus, err := os.ReadFile(filepath.Join(evidence, "apk-install-status"))
				wantStatus := "failed\n"
				if installStatus == 0 {
					wantStatus = "succeeded\n"
				}
				if err != nil || string(apkStatus) != wantStatus {
					t.Errorf("APK install status should be %q: %q, %v", wantStatus, apkStatus, err)
				}
			}
			if tc.name == "metadata-transport-replaced" || tc.name == "metadata-transport-lost" {
				if !strings.Contains(string(out), "metadata_status=partial") || !strings.Contains(string(out), "Dedicated AVD transport verification failed before installation.") {
					t.Errorf("metadata status should be retained while refusing an invalid transport: %q", out)
				}
				metadataStatus, err := os.ReadFile(filepath.Join(evidence, "metadata-status"))
				if err != nil || string(metadataStatus) != "partial\n" {
					t.Errorf("transport failure should preserve partial metadata status: %q, %v", metadataStatus, err)
				}
			}
			for name, prefix := range map[string]string{
				"df-command-failed": "Storage install_failure: stat_exit=73 stat_state=command_failed total_kib=unavailable available_kib=unavailable",
				"df-parse-failed":   "Storage install_failure: stat_exit=0 stat_state=parse_failed total_kib=unavailable available_kib=unavailable",
				"df-timeout":        "Storage install_failure: stat_exit=0 stat_state=parsed total_kib=8000000 available_kib=32768",
			} {
				if tc.name == name && !strings.Contains(string(out), prefix) {
					t.Errorf("missing storage evidence %q", prefix)
				}
			}
			if tc.name == "pm-storage" {
				for _, want := range []string{
					"Storage before_install: stat_exit=0 stat_state=parsed total_kib=8000000 available_kib=0 free_kib=0 free_inodes=0 block_bytes=4096 transfer_bytes=16384",
					"Storage install_failure: stat_exit=0 stat_state=parsed total_kib=8000000 available_kib=0 free_kib=0 free_inodes=0",
					"apk_bytes=13",
					"storage_signal=both",
				} {
					if !strings.Contains(string(out), want) {
						t.Errorf("missing storage evidence %q", want)
					}
				}
			}
			if tc.evidence != "" {
				if !strings.Contains(string(out), "APK install evidence: elapsed_ms=") ||
					!strings.Contains(string(out), "first_error=") || !strings.Contains(string(out), tc.evidence) {
					t.Errorf("want install evidence %q, got %q", tc.evidence, out)
				}
				guest := "Guest after install failure: data_df_exit=0 data_df_state=parsed data_available_kib=113456 data_source=df page_size=16384"
				if tc.name == "offline" {
					guest = "Guest after install failure: data_df_exit=81 data_df_state=command_failed data_available_kib=unavailable data_source=unavailable page_size=unavailable"
				} else if tc.name == "pm-storage" {
					guest = "Guest after install failure: data_df_exit=124 data_df_state=timeout data_available_kib=0 data_source=stat page_size=16384"
				} else if tc.name == "df-timeout" {
					guest = "Guest after install failure: data_df_exit=124 data_df_state=timeout data_available_kib=32768 data_source=stat page_size=16384"
				} else if tc.name == "df-command-failed" {
					guest = "Guest after install failure: data_df_exit=73 data_df_state=command_failed data_available_kib=unavailable data_source=unavailable page_size=16384"
				} else if tc.name == "df-parse-failed" {
					guest = "Guest after install failure: data_df_exit=0 data_df_state=parse_failed data_available_kib=unavailable data_source=unavailable page_size=16384"
				} else if tc.name == "install-transport-replaced" {
					guest = "Guest after install failure: data_df_exit=unavailable data_df_state=transport_unavailable data_available_kib=unavailable data_source=unavailable page_size=unavailable"
				}
				if !strings.Contains(string(out), guest) {
					t.Errorf("want guest diagnostics %q, got %q", guest, out)
				}
				if tc.name == "install-transport-replaced" {
					if !strings.Contains(string(out), "Framework after install_failure: transport=unavailable") {
						t.Errorf("want transport revalidation before framework probes, got %q", out)
					}
					if _, err := os.Stat(filepath.Join(evidence, "framework-install_failure-system-server.log")); !errors.Is(err, os.ErrNotExist) {
						t.Errorf("framework probes ran against a replaced transport: %v", err)
					}
					if _, err := os.Stat(filepath.Join(evidence, "framework-recovery-01-guest.stdout.log")); !errors.Is(err, os.ErrNotExist) {
						t.Errorf("recovery probes ran after the transport changed: %v, %q", err, out)
					}
					if !strings.Contains(string(out), "Framework recovery: attempts=0") {
						t.Errorf("transport loss should leave recovery unavailable: %q", out)
					}
				}
				if tc.name == "pm-storage" {
					for _, name := range []string{"install-data-df.stdout.log", "install-data-df.stderr.log", "framework-install_failure-system-server.log", "framework-install_failure-system.log", "framework-install_failure-crash.log"} {
						if _, err := os.Stat(filepath.Join(evidence, name)); err != nil {
							t.Errorf("want phase-specific private evidence %s: %v", name, err)
						}
					}
					if !strings.Contains(string(out), "Framework after install_failure:") ||
						!strings.Contains(string(out), "System log after install_failure: system_server=present package_installer=present installd=present storage=present") {
						t.Errorf("want sanitized install-failure framework state, got %q", out)
					}
					raw, err := os.ReadFile(filepath.Join(evidence, "framework-install_failure-system.log"))
					if err != nil || !strings.Contains(string(raw), "private") || strings.Contains(string(out), "private") {
						t.Errorf("want system log details confined to private evidence: %v", err)
					}
				}
				if strings.HasPrefix(tc.name, "df-") || tc.name == "offline" {
					dfErr, err := os.ReadFile(filepath.Join(evidence, "install-data-df.stderr.log"))
					wantPrivateErr := tc.name != "df-parse-failed"
					if err != nil || (wantPrivateErr && !strings.Contains(string(dfErr), "private")) || strings.Contains(string(out), "private df") {
						t.Errorf("want bounded df stderr confined to private evidence: %v", err)
					}
					dfOut, err := os.ReadFile(filepath.Join(evidence, "install-data-df.stdout.log"))
					if err != nil || strings.Contains(string(out), "unexpected private df format") {
						t.Errorf("want df stdout confined to private evidence: %v", err)
					}
					if tc.name == "df-parse-failed" && !strings.Contains(string(dfOut), "unexpected private df format") {
						t.Errorf("want unparseable df output in private evidence, got %q", dfOut)
					}
				}
			}
		})
	}
}

func metadataProbeNames(testCase string) []string {
	switch testCase {
	case "metadata-am_get_config":
		return []string{"am_get_config"}
	case "metadata-wm_size", "metadata-diagnostic-failed", "metadata-system-server-changed":
		return []string{"wm_size"}
	case "metadata-wm_density":
		return []string{"wm_density"}
	case "metadata-multiple":
		return []string{"getprop_persist.sys.locale", "wm_size", "wm_density"}
	default:
		return nil
	}
}

func TestANRTrialSummaryZeroDuration(t *testing.T) {
	trial := anrUnicodeTrial{evidence: t.TempDir(), firstAttemptTiming: "maestro_first_attempt_ms=0"}
	if err := trial.writeSummary("completed", ""); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(trial.evidence, "trial-summary.md"))
	if err != nil || !strings.Contains(string(data), "`maestro_first_attempt_ms=0`") {
		t.Fatalf("expected measured zero in summary: %q, %v", data, err)
	}
}

func TestANRTrialSummary(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"maestro-exit-code": "37\n",
		"hierarchy.xml":     "private UI text",
		"screenshot.png":    "private screenshot",
		"maestro.log":       "private debug message",
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	artifacts := filepath.Join(dir, "maestro-artifacts")
	if err := os.Mkdir(artifacts, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"android-unicode-field-en-baseline.png", "android-unicode-field-en-baseline-state.txt"} {
		if err := os.WriteFile(filepath.Join(artifacts, name), []byte("baseline"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	framework := frameworkReadiness{attempts: 2, failures: 1, pidChanged: true}.logLine("false", 2*time.Second)
	if err := writeANRTrialSummary(dir, "failed", anrMetadataResult{}, framework); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "trial-summary.md"))
	if err != nil {
		t.Fatal(err)
	}
	summary := string(data)
	for _, line := range []string{
		"- Framework readiness: `framework_ready=false framework_wait_ms=2000 framework_probe_attempts=2 framework_probe_failures=1 system_server_pid_changed=true`",
		"Trial: failed",
		"Maestro flow exit code: 37",
		"UI hierarchy: collected",
		"Logcat: unavailable",
		"Maestro-generated artifacts: unavailable",
	} {
		if !strings.Contains(summary, line+"\n") {
			t.Errorf("missing %q: %s", line, summary)
		}
	}
	if strings.Contains(summary, "private") || strings.Contains(summary, dir) {
		t.Fatalf("summary contains raw evidence or its path: %s", summary)
	}
	if err := os.WriteFile(filepath.Join(artifacts, "maestro.log"), []byte("private debug output"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := writeANRTrialSummary(dir, "failed", anrMetadataResult{}, framework); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(filepath.Join(dir, "trial-summary.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "Maestro-generated artifacts: collected\n") || strings.Contains(string(data), "private") {
		t.Fatalf("summary should report artifact presence without its contents: %s", data)
	}
}

func TestANRProcessCleansUpDescendants(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("uses Linux procfs to check descendant state")
	}
	for _, tc := range []struct {
		name     string
		deadline time.Duration
		end      string
	}{
		{name: "failure", deadline: 5 * time.Second, end: "exit 37"},
		{name: "deadline", deadline: time.Second, end: "wait"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pidFile := filepath.Join(t.TempDir(), "pid")
			ctx, cancel := context.WithTimeout(t.Context(), tc.deadline)
			defer cancel()
			cmd := exec.CommandContext(ctx, "sh", "-c", `trap '' TERM; sleep 60 & echo "$!" > "$1"; `+tc.end, "sh", pidFile)
			err := runANRProcess(cmd, 100*time.Millisecond)
			if err == nil {
				t.Fatal("expected trial subprocess to fail")
			}
			if tc.name == "failure" {
				var exit *exec.ExitError
				if !errors.As(err, &exit) || exit.ExitCode() != 37 {
					t.Fatalf("original exit 37 was lost: %v", err)
				}
			} else if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
				t.Fatalf("expected deadline expiry: %v", err)
			}
			pidBytes, err := os.ReadFile(pidFile)
			if err != nil {
				t.Fatal(err)
			}
			pid, err := strconv.Atoi(strings.TrimSpace(string(pidBytes)))
			if err != nil {
				t.Fatal(err)
			}
			for until := time.Now().Add(time.Second); time.Now().Before(until); {
				state, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
				if errors.Is(err, os.ErrNotExist) || strings.Contains(string(state), ") Z ") {
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			t.Fatalf("descendant %d is still running", pid)
		})
	}
}

func TestANRWikipediaFlow(t *testing.T) {
	t.Setenv("DROIDCTL_ANR_FLOW", "wikipedia")
	for _, status := range []int{0, 37} {
		t.Run(strconv.Itoa(status), func(t *testing.T) { testANRFlowAttempt(t, status, "emulator-5554 device transport_id:1", false) })
	}
}

func TestANRUnicodeFlowRetainsOriginalExitAndEvidence(t *testing.T) {
	t.Setenv("DROIDCTL_ANR_FLOW", "unicode")
	const online = "emulator-5554 device transport_id:1"
	for _, status := range []int{0, 37} {
		t.Run("exit-"+strconv.Itoa(status), func(t *testing.T) {
			testANRFlowAttempt(t, status, online, false)
		})
	}
	t.Run("start-failure", func(t *testing.T) {
		testANRFlowAttempt(t, 1, online, true)
	})
	for _, tc := range []struct{ name, rows string }{
		{"ambiguous", "emulator-5554 device transport_id:1\nemulator-5556 device transport_id:2"},
		{"replaced", "emulator-5554 device transport_id:2"},
	} {
		t.Run(tc.name, func(t *testing.T) { testANRFlowAttempt(t, 0, tc.rows, false) })
	}
}

func testANRFlowAttempt(t *testing.T, status int, rows string, failStart bool) {
	t.Helper()
	t.Setenv("ANR_TEST_FLOW_STATUS", strconv.Itoa(status))
	t.Setenv("ANR_TEST_DEVICES", rows)
	t.Setenv("ANR_TEST_FAIL_START", strconv.FormatBool(failStart))
	bin, checkout, evidence := t.TempDir(), t.TempDir(), t.TempDir()
	files := []string{".maestro/unicode/android.yml", "e2e/baselines/android-17-unicode-field-en.png"}
	if os.Getenv("DROIDCTL_ANR_FLOW") == "wikipedia" {
		files = []string{".maestro/wikipedia/android.yml", "e2e/android_env.sh"}
	}
	for _, name := range files {
		path := filepath.Join(checkout, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("synthetic fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for tool, script := range map[string]string{
		"mise": `set -eu
if [ "$1" = exec ]; then
  if [ "$ANR_TEST_FAIL_START" = true ]; then
    printf '#!%s/missing-interpreter\n' "$PWD" > "$0"
  fi
  if [ "${DROIDCTL_ANR_FLOW:-}" = wikipedia ]; then echo 2.13.0; else echo 2.12.1; fi
  exit 0
fi
[ "$1" = run ] && [ "$2" = maestro:test-android ]
[ "$ANDROID_VERSION" = 17 ] && [ "$E2E_LOCALE" = en ] || exit 99
if [ "${DROIDCTL_ANR_FLOW:-}" = wikipedia ]; then
  [ "$E2E_FLOW" = wikipedia ]
  [ "$E2E_REQUIRE_SCREENSHOT_BASELINE" = false ]
  test -f "$GITHUB_WORKSPACE/.maestro/wikipedia/android.yml"
  test -f "$GITHUB_WORKSPACE/e2e/android_env.sh"
else
[ "$E2E_FLOW" = unicode ]
[ "$E2E_LOCALE" = en ] && [ "$E2E_REQUIRE_SCREENSHOT_BASELINE" = true ] || exit 99
if [ -n "${E2E_SCREENSHOT_BASELINE:-}" ]; then exit 99; fi
test -f "$GITHUB_WORKSPACE/.maestro/unicode/android.yml"
test -f "$GITHUB_WORKSPACE/e2e/baselines/android-17-unicode-field-en.png"
fi
dir="$GITHUB_WORKSPACE/artifacts/maestro/android/$E2E_FLOW"
mkdir -p "$dir"
printf 'fixture debug output\n' > "$dir/maestro.log"
printf 'first run\n' >> "$ANR_TEST_FLOW_CALLS"
if [ "$ANR_TEST_FLOW_STATUS" != 0 ]; then printf 'Element not found: Text matching regex: Input/Keyboard\n'; fi
exit "$ANR_TEST_FLOW_STATUS"`,
		"adb": `set -eu
if [ "$1" = devices ]; then
  printf 'List of devices attached\n%s\n' "$ANR_TEST_DEVICES"
  exit 0
fi
[ "$1" = -t ] && [ "$2" = 1 ] || exit 99
case "$3:$4" in
  exec-out:screencap) printf 'screenshot fixture' ;;
  shell:uiautomator)
    printf '%s\n' "$6" > "$ANR_TEST_REMOTE_PATH" ;;
  exec-out:cat)
    if [ "$ANR_TEST_FLOW_STATUS" = 0 ]; then printf '<hierarchy/>'; else printf '<hierarchy><node'; fi ;;
  shell:rm)
    read -r remote < "$ANR_TEST_REMOTE_PATH"
    [ "$remote" = "$6" ] && printf 'removed\n' >> "$ANR_TEST_REMOTE_PATH" ;;
  logcat:-d) printf 'logcat fixture' ;;
  *) exit 99 ;;
esac`,
	} {
		if err := os.WriteFile(filepath.Join(bin, tool), []byte("#!/bin/sh\n"+script+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("E2E_SCREENSHOT_BASELINE", "ignored")
	t.Setenv("ANR_TEST_FLOW_CALLS", filepath.Join(evidence, "flow-calls"))
	t.Setenv("ANR_TEST_REMOTE_PATH", filepath.Join(evidence, "remote-path"))
	var output bytes.Buffer
	trial := anrUnicodeTrial{checkout: checkout, evidence: evidence, transport: 1, output: &output}
	// Advance the clock only when the corresponding phase has run.
	now := func() time.Time {
		var elapsed time.Duration
		for name, delta := range map[string]time.Duration{
			"maestro-version.log": time.Second,
			"flow-calls":          1234 * time.Millisecond,
			"remote-path":         2 * time.Second,
		} {
			if _, err := os.Stat(filepath.Join(evidence, name)); err == nil {
				elapsed += delta
			}
		}
		return time.Time{}.Add(elapsed)
	}
	code := trial.runFlow(t.Context(), "17", now)
	result := "failed"
	if code == 0 {
		result = "completed"
	}
	if err := trial.writeSummary(result, ""); err != nil {
		t.Fatal(err)
	}
	summary, err := os.ReadFile(filepath.Join(evidence, "trial-summary.md"))
	if err != nil {
		t.Fatal(err)
	}
	if failStart || rows != "emulator-5554 device transport_id:1" {
		if strings.Contains(output.String()+string(summary), "maestro_first_attempt_ms=") || trial.firstAttemptTiming != "" {
			t.Fatal("reported duration for a task that never started")
		}
		if failStart {
			exit, err := os.ReadFile(filepath.Join(evidence, "maestro-exit-code"))
			if code != 1 || err != nil || string(exit) != "1\n" || !strings.Contains(output.String(), "Maestro 2.12.1") {
				t.Fatalf("start failure: code %d, exit file %q (%v), output %s", code, exit, err, &output)
			}
		} else if code != 1 || !strings.Contains(output.String(), "transport verification failed before the flow") {
			t.Fatalf("unverified target: exit %d, output %q", code, output.String())
		}
		if _, err := os.Stat(filepath.Join(evidence, "flow-calls")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unexpected flow call: %v", err)
		}
		return
	}
	if code != status {
		t.Fatalf("original Maestro exit = %d, want %d. Output: %s", code, status, &output)
	}
	const want = "maestro_first_attempt_ms=1234"
	if strings.Count(output.String(), "maestro_first_attempt_ms=") != 1 || !strings.Contains(output.String(), want+"\n") {
		t.Errorf("expected one %s in log: %q", want, output.String())
	}
	if strings.Count(string(summary), "maestro_first_attempt_ms=") != 1 || !strings.Contains(string(summary), "`"+want+"`") {
		t.Errorf("expected one %s in summary: %q", want, summary)
	}
	hierarchy, content := "hierarchy.xml.partial", "<hierarchy><node"
	if status == 0 {
		hierarchy, content = "hierarchy.xml", "<hierarchy/>"
	}
	for name, want := range map[string]string{
		"flow-calls":                    "first run\n",
		"maestro-exit-code":             strconv.Itoa(status) + "\n",
		"maestro-artifacts/maestro.log": "fixture debug output\n",
		hierarchy:                       content,
		"logcat.txt":                    "logcat fixture",
	} {
		got, err := os.ReadFile(filepath.Join(evidence, name))
		if err != nil || string(got) != want {
			t.Errorf("%s = %q, %v, want %q", name, got, err, want)
		}
	}
	if status != 0 {
		if _, err := os.Stat(filepath.Join(evidence, "hierarchy.xml")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("incomplete hierarchy was published: %v", err)
		}
		if marker := postFlowANR(evidence).marker("Pixel Launcher"); marker != "unknown" {
			t.Errorf("unavailable hierarchy classified as %q", marker)
		}
	}
	remote, err := os.ReadFile(filepath.Join(evidence, "remote-path"))
	if err != nil || !strings.HasSuffix(string(remote), "\nremoved\n") {
		t.Errorf("temporary hierarchy path was not cleaned up: %q, %v", remote, err)
	}
}

func TestMetadataValidatesValuesAndReportsStorageFailures(t *testing.T) {
	const script = `#!/bin/sh
if [ "$BUILD_VALUE" = all-empty ]; then exit 0; fi
case "$4:$5" in
  am:get-config) printf 'config: en-rUS-v37\nabi: ignored\n' ;;
  getprop:ro.build.id) printf '%s\n' "$BUILD_VALUE" ;;
  getprop:ro.build.fingerprint) echo synthetic/product/device:17/build/1:user/test-keys ;;
  getprop:ro.product.locale) echo en-US ;;
  getprop:persist.sys.locale) echo ;;
  wm:size) printf '%s\n' "$SIZE_VALUE" ;;
  wm:density) echo 'Physical density: 420' ;;
esac
`
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "adb"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	for _, tc := range []struct{ name, build, size, blocked, want string }{
		{"no usable values", "all-empty", "", "", "metadata_status=unavailable metadata_failure_count=6"},
		{"unset override", "BUILD", "Physical size: 1080x2424", "", "metadata_status=complete metadata_failure_count=0"},
		{"empty required", "", "Physical size: 1080x2424", "", "metadata_status=partial metadata_failure_count=1 metadata_first_failure=getprop_ro.build.id"},
		{"invalid values", "private value", "private size", "", "metadata_status=partial metadata_failure_count=2 metadata_first_failure=getprop_ro.build.id"},
		{"status write", "BUILD", "Physical size: 1080x2424", "metadata-status", "metadata_status=complete metadata_failure_count=0"},
		{"probe write", "BUILD", "Physical size: 1080x2424", "metadata-wm_size.stdout.log", "metadata_status=complete metadata_failure_count=0"},
		{"environment write", "BUILD", "Physical size: 1080x2424", "environment.txt", "metadata_status=complete metadata_failure_count=0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("BUILD_VALUE", tc.build)
			t.Setenv("SIZE_VALUE", tc.size)
			dir := t.TempDir()
			if tc.blocked != "" {
				if err := os.Mkdir(filepath.Join(dir, tc.blocked), 0700); err != nil {
					t.Fatal(err)
				}
			}
			var out bytes.Buffer
			trial := anrUnicodeTrial{transport: 1, evidence: dir, output: &out}
			trial.metadata(t.Context())
			got := out.String()
			for _, want := range []string{tc.want, "metadata_probe=getprop_persist.sys.locale state=unset exit=0"} {
				if !strings.Contains(got, want) {
					t.Errorf("missing %q", want)
				}
			}
			if strings.Contains(got, "private") || strings.Contains(got, dir) {
				t.Error("private data in metadata")
			}
			if strings.Contains(got, "metadata_evidence_save=failed") != (tc.blocked != "") {
				t.Error("incorrect save status")
			}
			if tc.blocked == "metadata-status" {
				if err := writeANRTrialSummary(dir, "failed", trial.metadataResult, ""); err != nil {
					t.Fatal(err)
				}
				summary, err := os.ReadFile(filepath.Join(dir, "trial-summary.md"))
				if err != nil || !strings.Contains(string(summary), "Metadata completeness: complete") || !strings.Contains(string(summary), "Metadata evidence save: failed") {
					t.Errorf("missing metadata outcome after a status write failure: %s, %v", summary, err)
				}
			}
			if tc.blocked == "metadata-wm_size.stdout.log" {
				if _, err := os.Stat(filepath.Join(dir, "metadata-wm_size.stderr.log")); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
