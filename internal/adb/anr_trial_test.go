package adb

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestANRSetupFailureDiagnostic(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the ANR research trial requires Linux")
	}
	bin := t.TempDir()
	for name, script := range map[string]string{
		"git": "printf '%s\\n' 2798268c9468b14be320d7a1126c7cee7eaf3bc3",
		"adb": `if [ "$1" = devices ]; then
  id=1
  if { [ "$TEST_INSTALL_CASE" = metadata-transport-replaced ] && [ -f "$DROIDCTL_ANR_EVIDENCE/config-probe-ran" ]; } ||
    { [ "$TEST_INSTALL_CASE" = install-transport-replaced ] && [ -f "$DROIDCTL_ANR_EVIDENCE/install.log" ]; }; then
    id=2
  fi
  printf 'List of devices attached\nemulator-5554 device transport_id:%s\n' "$id"
elif [ "${3:-}" = install ]; then
  if [ "$#" -ne 5 ] || [ "$1" != -t ] || [ "$2" != 1 ] || [ "$4" != -r ] || [ "$5" != e2e/apps/demo_app.apk ]; then
    exit 99
  fi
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
  if [ "$stage" = am_get_config ] &&
    { [ "$TEST_INSTALL_CASE" = metadata-am_get_config ] || [ "$TEST_INSTALL_CASE" = metadata-transport-replaced ]; }; then
    if [ -f "$DROIDCTL_ANR_EVIDENCE/config-probe-ran" ]; then
      printf 'config: private retry output\n'
      exit 0
    fi
    : > "$DROIDCTL_ANR_EVIDENCE/config-probe-ran"
    printf 'config: private partial output\n'
    printf 'cmd: Failure calling service activity: Broken pipe (32)\n'
    printf 'private metadata error\n' >&2
    exit 224
  fi
  if [ -n "$stage" ] && [ "$TEST_INSTALL_CASE" = "metadata-$stage" ]; then
    printf 'private metadata error\n' >&2
    exit "$TEST_INSTALL_STATUS"
  fi
  case "$4" in
    pidof) printf '4242\n' ;;
    service) printf 'Service %s: found\n' "$6" ;;
    cat) printf 'MemTotal: 2097152 kB\nMemAvailable: 123456 kB\n' ;;
    getprop) [ "$5" != sys.boot_completed ] || printf '1\n' ;;
    df|stat|pm|getconf)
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
        stat) printf '8192:4096\n' ;;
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
		"timeout": `shift
if [ "$1" = -k ]; then shift 2; fi
shift
exec "$@"`,
		"make": "exit 2",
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
		{"package-manager", "adb: failed to install /private/example.apk: Failure [INSTALL_FAILED_NO_MATCHING_ABIS: private message]", "APK installation failed (adb install, exit=1, reason=INSTALL_FAILED_NO_MATCHING_ABIS).", "mode=unknown pm_response=failure pm_code=INSTALL_FAILED_NO_MATCHING_ABIS log_state=nonempty", 1, false, false},
		{"unknown-code", "adb: failed to install /private/example.apk: Failure [INSTALL_FAILED_PRIVATE_MESSAGE]", "APK installation failed (adb install, exit=1, reason=pm_failure_other).", "mode=unknown pm_response=failure pm_code=unknown log_state=nonempty", 1, false, false},
		{"unrecognized", "private unrecognized text", "APK installation failed (adb install, exit=1, reason=unclassified).", "mode=unknown pm_response=unobserved pm_code=unknown log_state=nonempty", 1, false, false},
		{"broken-pipe", "Performing Streamed Install\nadb: error: Broken pipe\nFailure [INSTALL_FAILED_INTERNAL_ERROR: private detail]", "APK installation failed (adb install, exit=1, reason=broken_pipe).", "mode=streamed pm_response=failure pm_code=INSTALL_FAILED_INTERNAL_ERROR log_state=nonempty", 1, false, false},
		{"pm-storage", "Performing Streamed Install\r\nadb: failed to install /private/example.apk: \r\nException occurred while executing 'install':\r\njava.lang.IllegalStateException: java.io.IOException: Requested internal only, but not enough space for private app\r\n\tat com.android.server.pm.PackageInstallerService.createSessionInternal(PackageInstallerService.java:123)\r\nCaused by: java.io.IOException: no space left on device private path\r\n", "APK installation failed (adb install, exit=1, reason=pm_exception).", "pm_operation=install pm_exception_class=illegal_state pm_install_stage=create_session pm_cause=no_space pm_cause_class=io", 1, false, false},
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
		{"metadata-am_get_config", "synthetic install error", "Android metadata probe failed (probe=am_get_config, exit=224).", "mode=unknown pm_response=unobserved pm_code=unknown log_state=nonempty", 1, false, false},
		{"metadata-transport-replaced", "", "Dedicated AVD transport verification failed before installation.", "", 1, false, false},
		{"metadata-getprop_persist.sys.locale", "", "Android metadata probe failed (probe=getprop_persist.sys.locale, exit=73).", "", 73, false, false},
		{"metadata-wm_size", "", "Android metadata probe failed (probe=wm_size, exit=124).", "", 124, false, false},
		{"metadata-wm_density", "", "Android metadata probe failed (probe=wm_density, exit=42).", "", 42, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkout, evidence := t.TempDir(), t.TempDir()
			if !tc.missing {
				apps := filepath.Join(checkout, "e2e", "apps")
				if err := os.MkdirAll(apps, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(apps, "demo_app.apk"), []byte("synthetic APK"), 0600); err != nil {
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
			cmd := exec.CommandContext(ctx, "bash", "../../tests/research/pixel-launcher-anr.sh", "127.0.0.1:5037", "emulator-5554")
			cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"),
				"ADB_SERVER_SOCKET=tcp:127.0.0.1:5037", "ANDROID_SERIAL=emulator-5554",
				"DROIDCTL_ANR_TRANSPORT_ID=1", "DROIDCTL_ANR_EVIDENCE="+evidence,
				"DROIDCTL_MAESTRO_CHECKOUT="+checkout, "TEST_INSTALL_OUTPUT="+tc.output,
				"TEST_INSTALL_STATUS="+strconv.Itoa(tc.status), "TEST_INSTALL_CASE="+tc.name)
			out, err := cmd.CombinedOutput()
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ExitCode() != tc.status {
				t.Fatalf("want exit code %d, got %v, output %q", tc.status, err, out)
			}
			if !strings.Contains(string(out), tc.want) || strings.Contains(strings.ToLower(string(out)), "private") {
				t.Errorf("want safe diagnostic %q, got %q", tc.want, out)
			}
			raw, err := os.ReadFile(filepath.Join(evidence, "install.log"))
			metadataFailure := strings.HasPrefix(tc.name, "metadata-")
			if tc.override || tc.missing || (metadataFailure && tc.name != "metadata-am_get_config") {
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("installer ran after failed preflight: %v", err)
				}
			} else if err != nil || !strings.Contains(string(raw), tc.output) {
				t.Fatalf("private install log lost the original output: %v", err)
			}
			if metadataFailure {
				raw, err = os.ReadFile(filepath.Join(evidence, "environment-errors.log"))
				if err != nil || !strings.Contains(string(raw), "private metadata error") {
					t.Fatalf("private metadata log lost the original stderr: %v", err)
				}
			}
			if tc.name == "metadata-am_get_config" || tc.name == "metadata-transport-replaced" {
				if !strings.Contains(string(out), "Effective Android resource configuration: unavailable") {
					t.Errorf("want unavailable resource configuration, got %q", out)
				}
				raw, err = os.ReadFile(filepath.Join(evidence, "environment-config.log"))
				if err != nil || !strings.Contains(string(raw), "cmd: Failure calling service activity: Broken pipe (32)") {
					t.Fatalf("private configuration log lost the original stdout: %v", err)
				}
				want := "Framework after metadata_failure: transport=unavailable"
				serverLog := filepath.Join(evidence, "framework-metadata_failure-system-server.log")
				raw, err = os.ReadFile(serverLog)
				if tc.name == "metadata-am_get_config" {
					want = "Framework after metadata_failure: boot_completed=yes system_server=observed activity=found package=found pm_path=responded am_recheck=responded memory=captured crash=system_server_marker"
					if err != nil || string(raw) != "4242\n" || strings.Contains(string(out), "4242") {
						t.Errorf("system_server PID should only appear in the private log: %v", err)
					}
				} else if !errors.Is(err, os.ErrNotExist) {
					t.Errorf("framework probes ran after the transport changed: %v", err)
				}
				if !strings.Contains(string(out), "Android resource configuration error: activity_binder_error") ||
					!strings.Contains(string(out), want) || strings.Contains(string(out), "Broken pipe (32)") {
					t.Errorf("want safe framework diagnostics %q, got %q", want, out)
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
					guest = "Guest after install failure: data_df_exit=124 data_df_state=timeout data_available_kib=32768 data_source=stat page_size=16384"
				} else if tc.name == "df-timeout" {
					guest = "Guest after install failure: data_df_exit=124 data_df_state=timeout data_available_kib=32768 data_source=stat page_size=16384"
				} else if tc.name == "df-command-failed" {
					guest = "Guest after install failure: data_df_exit=73 data_df_state=command_failed data_available_kib=32768 data_source=stat page_size=16384"
				} else if tc.name == "df-parse-failed" {
					guest = "Guest after install failure: data_df_exit=0 data_df_state=parse_failed data_available_kib=32768 data_source=stat page_size=16384"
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
	if err := writeANRTrialSummary(dir, "failed"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "trial-summary.md"))
	if err != nil {
		t.Fatal(err)
	}
	summary := string(data)
	for _, line := range []string{"Trial: failed", "Maestro flow exit code: 37", "UI hierarchy: collected", "Logcat: unavailable", "Maestro-generated artifacts: unavailable"} {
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
	if err := writeANRTrialSummary(dir, "failed"); err != nil {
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
			err := runANRProcess(cmd, t.TempDir(), 100*time.Millisecond)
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

func TestANRProcessCleansUpFlowGroupAfterWrapperIsKilled(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("uses GNU timeout and Linux procfs")
	}
	if _, err := exec.LookPath("timeout"); err != nil {
		t.Skip("GNU timeout is required")
	}
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", "-c", `
		timeout 30s bash -c '
			printf "%s\n" "$PPID" > "$1/maestro-process-group"
			cp "$1/maestro-process-group" "$1/pid"
			kill -KILL "$2"
			exec sleep 30
		' flow "$1" "$$" &
		wait
	`, "trial", dir)
	if err := runANRProcess(cmd, dir, 100*time.Millisecond); err == nil {
		t.Fatal("expected the wrapper to be killed")
	}
	data, err := os.ReadFile(filepath.Join(dir, "pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 1 {
		t.Fatalf("invalid flow group %q", data)
	}
	t.Cleanup(func() { _ = syscall.Kill(-pid, syscall.SIGKILL) })
	for until := time.Now().Add(time.Second); time.Now().Before(until); {
		state, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
		if errors.Is(err, os.ErrNotExist) || strings.Contains(string(state), ") Z ") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("flow group leader %d is still running", pid)
}
