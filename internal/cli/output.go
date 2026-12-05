package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

const (
	exitArguments = 2
	exitExecution = 3
	exitTimeout   = 124
	exitCancelled = 130
)

type failure struct {
	exit    int
	Code    string   `json:"code"`
	Message string   `json:"message"`
	Serials []string `json:"serials,omitempty"`
}

func (f *failure) write(format string, stdout, stderr io.Writer) int {
	if format == "text" {
		_, _ = fmt.Fprintln(stderr, f.Message)
		if len(f.Serials) > 0 {
			_, _ = fmt.Fprintln(stderr, "Candidates: "+strings.Join(f.Serials, ", "))
		}
		return f.exit
	}

	response := struct {
		SchemaVersion int      `json:"schema_version"`
		Status        string   `json:"status"`
		Error         *failure `json:"error"`
	}{SchemaVersion: 1, Status: "error", Error: f}
	if err := json.NewEncoder(stdout).Encode(response); err != nil {
		_, _ = fmt.Fprintf(stderr, "write JSON response: %v\n", err)
		if f.exit != exitTimeout && f.exit != exitCancelled {
			return exitExecution
		}
	}
	return f.exit
}
