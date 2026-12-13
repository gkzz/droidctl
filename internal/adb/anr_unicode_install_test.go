package adb

import (
	"regexp"
	"strings"
)

type anrInstallEvidence struct {
	mode, response, code, first, state         string
	exception, cause, operation, stage, detail string
	storage                                    string
}

var anrInstallException = regexp.MustCompile(`^([a-zA-Z0-9_$]+\.)+[a-zA-Z0-9_$]*(Exception|Error)(:|$)`)
var anrInstallOperation = regexp.MustCompile(`Exception occurred while executing '([a-z-]+)':`)
var anrInstallFailure = regexp.MustCompile(`^(adb: .*: )?Failure \[`)
var anrInstallCode = regexp.MustCompile(`Failure \[(INSTALL_FAILED_(INSUFFICIENT_STORAGE|INVALID_APK|NO_MATCHING_ABIS|OLDER_SDK|UPDATE_INCOMPATIBLE|USER_RESTRICTED|VERSION_DOWNGRADE|INTERNAL_ERROR|DEXOPT|TEST_ONLY|CPU_ABI_INCOMPATIBLE)|INSTALL_PARSE_FAILED_NO_CERTIFICATES)[:\]]`)
var anrInstallENOSPC = regexp.MustCompile(`(^|[^[:alnum:]_])enospc([^[:alnum:]_]|$)`)
var anrInstallAllocation = regexp.MustCompile(`requested internal only, but not enough space|no special requests, but no room (on allowed volumes|anywhere)|not enough space on existing volume`)

var anrInstallErrors = []struct {
	marker *regexp.Regexp
	label  string
}{
	{regexp.MustCompile(`broken pipe`), "broken_pipe"},
	{regexp.MustCompile(`connection reset by peer`), "connection_reset"},
	{regexp.MustCompile(`no space left on device|(^|[^[:alnum:]_])enospc([^[:alnum:]_]|$)`), "no_space"},
	{regexp.MustCompile(`connect error for (write|create)|failed to connect`), "adb_connect_error"},
	{regexp.MustCompile(`copy_to_file|failed to (copy|write)`), "adb_copy_failed"},
	{regexp.MustCompile(`failed to (read|open|stat)`), "adb_read_failed"},
	{regexp.MustCompile(`device offline`), "device_offline"},
	{regexp.MustCompile(`^adb: .*device.*not found`), "device_not_found"},
	{regexp.MustCompile(`can.t find service: package`), "pm_service_unavailable"},
}

var anrInstallDetails = []struct {
	marker *regexp.Regexp
	label  string
}{
	{regexp.MustCompile(`not enough (free )?space|insufficient storage|no space left on device|enospc`), "no_space"},
	{regexp.MustCompile(`permission denied|does not have permission|neither user .* nor current process`), "permission_denied"},
	{regexp.MustCompile(`deadobjectexception|dead_object|binder has died`), "binder_dead_object"},
	{regexp.MustCompile(`broken pipe`), "broken_pipe"},
	{regexp.MustCompile(`can.t find service: package`), "package_service_unavailable"},
}

var anrInstallClasses = map[string]string{
	"java.io.IOException":                     "io",
	"java.lang.IllegalArgumentException":      "illegal_argument",
	"java.lang.IllegalStateException":         "illegal_state",
	"java.lang.SecurityException":             "security",
	"java.lang.NullPointerException":          "null_pointer",
	"java.lang.UnsupportedOperationException": "unsupported_operation",
	"android.os.DeadObjectException":          "dead_object",
	"android.os.ParcelableException":          "parcelable",
	"android.os.RemoteException":              "remote",
	"android.os.ServiceSpecificException":     "service_specific",
}

func classifyANRInstall(raw string) anrInstallEvidence {
	const unknown = "unknown"
	result := anrInstallEvidence{
		mode: unknown, response: "unobserved", code: unknown, first: "unclassified", state: "empty",
		exception: unknown, cause: unknown, operation: unknown, stage: unknown, detail: unknown, storage: unknown,
	}
	if raw == "" {
		return result
	}
	result.state = "nonempty"
	remember := func(label string) {
		if result.first == "unclassified" {
			result.first = label
		}
	}
	var enospc, allocation, exceptionSeen bool
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSuffix(line, "\r")
		lower := strings.ToLower(line)
		switch line {
		case "Performing Streamed Install":
			result.mode = "streamed"
		case "Performing Push Install":
			result.mode = "push"
		case "Performing Incremental Install":
			result.mode = "incremental"
		case "Success":
			result.response, result.code = "success", unknown
		}
		for _, marker := range anrInstallErrors {
			if marker.marker.MatchString(lower) {
				remember(marker.label)
			}
		}
		enospc = enospc || strings.Contains(lower, "no space left on device") || anrInstallENOSPC.MatchString(lower)
		if strings.Contains(line, "Exception occurred while executing") {
			result.response, result.code = "exception", unknown
			remember("pm_exception")
			if match := anrInstallOperation.FindStringSubmatch(line); match != nil {
				switch match[1] {
				case "install", "install-create", "install-write", "install-commit":
					result.operation = strings.ReplaceAll(match[1], "-", "_")
				}
			}
		}
		if result.response == "exception" {
			payload := strings.TrimSpace(line)
			caused := strings.HasPrefix(payload, "Caused by: ")
			payload = strings.TrimPrefix(payload, "Caused by: ")
			for name := anrInstallException.FindString(payload); name != ""; name = anrInstallException.FindString(payload) {
				payload = strings.TrimLeft(payload[len(name):], "\t ")
				label, known := anrInstallClasses[strings.TrimSuffix(name, ":")]
				if !known {
					label = unknown
				}
				if caused || exceptionSeen {
					if known {
						result.cause = label
					}
				} else {
					result.exception, exceptionSeen = label, true
				}
			}
			if result.stage == unknown {
				result.stage = anrPMInstallStage(line)
			}
			allocation = allocation || anrInstallAllocation.MatchString(lower)
			if result.detail == unknown {
				if allocation {
					result.detail = "no_space"
				}
				for _, marker := range anrInstallDetails {
					if result.detail == unknown && marker.marker.MatchString(lower) {
						result.detail = marker.label
					}
				}
			}
		}
		if anrInstallFailure.MatchString(line) {
			result.response, result.code = "failure", unknown
			if match := anrInstallCode.FindStringSubmatch(line); match != nil {
				result.code = match[1]
				remember(result.code)
			} else {
				remember("pm_failure_other")
			}
		}
	}
	switch {
	case enospc && allocation:
		result.storage = "both"
	case enospc:
		result.storage = "enospc"
	case allocation:
		result.storage = "allocation"
	}
	return result
}

func anrPMInstallStage(line string) string {
	if !strings.HasPrefix(strings.TrimSpace(line), "at com.android.server.pm.") {
		return "unknown"
	}
	switch {
	case strings.Contains(line, ".runInstallCreate("), strings.Contains(line, ".doCreateSession("), strings.Contains(line, ".createSessionInternal("), strings.Contains(line, "PackageInstallerService.createSession("):
		return "create_session"
	case strings.Contains(line, ".runInstallWrite("), strings.Contains(line, ".doWriteSplit("):
		return "write_split"
	case strings.Contains(line, ".runInstallCommit("), strings.Contains(line, ".doCommitSession("):
		return "commit_session"
	default:
		return "unknown"
	}
}
