package main

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"os"

	"github.com/gkzz/droidctl/internal/researchanr"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, in io.Reader, out, errOut io.Writer) int {
	if len(args) != 0 {
		_, _ = fmt.Fprintln(errOut, "Usage: anr-check < hierarchy.json")
		return 2
	}
	const limit = 4 << 20
	data, err := io.ReadAll(io.LimitReader(in, limit+1))
	result := struct {
		Status      string   `json:"status"`
		Title       string   `json:"title,omitempty"`
		ResourceIDs []string `json:"resource_ids,omitempty"`
	}{Status: "indeterminate"}
	code := 3
	if err == nil && len(data) <= limit {
		finding := researchanr.DetectPixelLauncher(data)
		switch finding.Status {
		case "detected":
			code = 1
			result.Status = finding.Status
			result.Title = finding.Title
			result.ResourceIDs = finding.ResourceIDs[:]
		case "not_detected":
			code = 0
			result.Status = finding.Status
		}
	}
	line, err := json.Marshal(result)
	if err != nil {
		return 3
	}
	if _, err := out.Write(append(line, '\n')); err != nil {
		return 3
	}
	return code
}
