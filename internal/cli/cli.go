package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

const (
	exitSuccess = 0
	exitUsage   = 2
	exitIO      = 3
)

const rootHelp = `Manage, diagnose, and recover Android devices.

Usage:
  droidctl [--output text|json] version
  droidctl help [version]
  droidctl --help

Commands:
  help      Show help for droidctl or version
  version   Show the droidctl version

Options:
  -h, --help            Show plain-text help
  --output text|json    Set the output format (default text)
`

const versionHelp = `Show the droidctl version.

Usage:
  droidctl version [--output text|json]

Options:
  -h, --help            Show plain-text help
  --output text|json    Set the output format (default text)
`

type response struct {
	SchemaVersion int            `json:"schema_version"`
	Status        string         `json:"status"`
	Version       string         `json:"version,omitempty"`
	Error         *responseError `json:"error,omitempty"`
}

type responseError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Run executes a CLI invocation and returns its process exit status.
func Run(args []string, stdout, stderr io.Writer, version string) int {
	output, help, words, invalid := parseArgs(args)
	if invalid == "" {
		switch {
		case len(words) == 0, len(words) == 1 && words[0] == "help":
			return writeText(stdout, stderr, rootHelp)
		case len(words) == 2 && words[0] == "help" && words[1] == "version":
			return writeText(stdout, stderr, versionHelp)
		case len(words) == 1 && words[0] == "version":
			if help {
				return writeText(stdout, stderr, versionHelp)
			}
			if output == "json" {
				return writeJSON(stdout, stderr, response{Status: "success", Version: version}, exitSuccess)
			}
			return writeText(stdout, stderr, fmt.Sprintf("droidctl version %s\n", version))
		default:
			invalid = fmt.Sprintf("unexpected command or arguments: %q", words)
		}
	}

	if output == "json" {
		result := response{Status: "error", Error: &responseError{Code: "invalid_arguments", Message: invalid}}
		return writeJSON(stdout, stderr, result, exitUsage)
	}
	_, _ = fmt.Fprintf(stderr, "droidctl: %s\nRun 'droidctl --help' for usage.\n", invalid)
	return exitUsage
}

// Read the whole option list so a valid output request also applies to usage errors.
func parseArgs(args []string) (output string, help bool, words []string, invalid string) {
	output = "text"
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		name, value, hasValue := strings.Cut(arg, "=")
		switch {
		case arg == "--":
			return output, help, append(words, args...), invalid
		case name == "--output":
			if !hasValue && len(args) > 0 {
				value, args = args[0], args[1:]
			}
			if value != "text" && value != "json" {
				return "text", false, nil, "option --output requires text or json"
			}
			output = value
		case arg == "-h" || arg == "--help":
			help = true
		case strings.HasPrefix(arg, "-"):
			if invalid == "" {
				invalid = fmt.Sprintf("unknown option %q", arg)
			}
		default:
			words = append(words, arg)
		}
	}
	return output, help, words, invalid
}

func writeText(stdout, stderr io.Writer, value string) int {
	_, err := io.WriteString(stdout, value)
	return outputStatus(stderr, err, exitSuccess)
}

func writeJSON(stdout, stderr io.Writer, result response, status int) int {
	result.SchemaVersion = 1
	err := json.NewEncoder(stdout).Encode(result)
	return outputStatus(stderr, err, status)
}

func outputStatus(stderr io.Writer, err error, status int) int {
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "droidctl: write stdout: %v\n", err)
		return exitIO
	}
	return status
}
