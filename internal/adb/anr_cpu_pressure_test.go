package adb

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var cpuAverage = regexp.MustCompile(`^[0-9]{1,3}([.][0-9]{1,2})?$`)

func anrCPUPressureAvg10(raw string) (string, bool) {
	var value string
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != "some" {
			continue
		}
		if value != "" {
			return "", false
		}
		for _, field := range fields[1:] {
			key, candidate, ok := strings.Cut(field, "=")
			if !ok || key != "avg10" {
				continue
			}
			if value != "" || !cpuAverage.MatchString(candidate) {
				return "", false
			}
			parsed, err := strconv.ParseFloat(candidate, 64)
			if err != nil || parsed > 100 {
				return "", false
			}
			value = strconv.FormatFloat(parsed, 'f', 2, 64)
		}
	}
	return value, value != ""
}

func TestANRCPUPressureAvg10(t *testing.T) {
	for _, tc := range []struct {
		name, input, want string
		ok                bool
	}{
		{"valid", "some avg10=12.34 avg60=3.21 avg300=0.00 total=42\nfull avg10=0.00 avg60=0.00 avg300=0.00 total=0\n", "12.34", true},
		{"zero", "some avg10=0.00 avg60=0.00 avg300=0.00 total=0\n", "0.00", true},
		{"hundred", "some avg10=100.00 avg60=100.00 avg300=100.00 total=1\n", "100.00", true},
		{"above range", "some avg10=100.01 avg60=0 avg300=0 total=1", "", false},
		{"negative", "some avg10=-0.01 avg60=0 avg300=0 total=1", "", false},
		{"exponent", "some avg10=1e1", "", false},
		{"nan", "some avg10=NaN avg60=0 avg300=0 total=1", "", false},
		{"missing some", "full avg10=1.00 avg60=0 avg300=0 total=1", "", false},
		{"duplicate some", "some avg10=1 avg60=0 avg300=0 total=1\nsome avg10=2 avg60=0 avg300=0 total=2", "", false},
		{"malformed", "some avg10=bad avg60=0 avg300=0 total=1", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := anrCPUPressureAvg10(tc.input)
			if got != tc.want || ok != tc.ok {
				t.Fatalf("anrCPUPressureAvg10() = %q, %v, want %q, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}
