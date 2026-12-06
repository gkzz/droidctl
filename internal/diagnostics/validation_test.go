//go:build linux || darwin

package diagnostics

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"io"
	"os"
	"testing"
)

func TestCollectRejectsInvalidArtifacts(t *testing.T) {
	original := syntheticPNG(t)
	huge := bytes.Clone(original)
	binary.BigEndian.PutUint32(huge[16:20], 1<<30)
	binary.BigEndian.PutUint32(huge[29:33], crc32.ChecksumIEEE(huge[12:29]))
	badData := bytes.Clone(original)
	for offset := 8; offset < len(badData); {
		length := int(binary.BigEndian.Uint32(badData[offset:]))
		if string(badData[offset+4:offset+8]) == "IDAT" {
			badData[offset+8] = 0
			end := offset + 8 + length
			binary.BigEndian.PutUint32(badData[end:end+4], crc32.ChecksumIEEE(badData[offset+4:end]))
			break
		}
		offset += length + 12
	}
	for _, tc := range []struct {
		name    string
		payload []byte
		kind    Artifact
	}{
		{"PNG signature only", original[:8], Screenshot},
		{"PNG truncated", original[:len(original)-1], Screenshot},
		{"PNG invalid compressed data", badData, Screenshot},
		{"PNG oversized dimensions", huge, Screenshot},
		{"PNG trailing bytes", append(bytes.Clone(original), 1), Screenshot},
		{"XML wrong root", []byte("<node/>"), Hierarchy},
		{"XML multiple roots", []byte("<hierarchy/><hierarchy/>"), Hierarchy},
		{"XML truncated", []byte("<hierarchy><node>"), Hierarchy},
		{"XML mismatched tags", []byte("<hierarchy></node>"), Hierarchy},
		{"XML duplicate attribute", []byte("<hierarchy a='1' a='2'/>"), Hierarchy},
		{"XML trailing text", []byte("<hierarchy/>secret"), Hierarchy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := outputPath(t)
			s, err := reserve(dir)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = s.dir.Close() })
			for _, spec := range artifacts {
				if spec.name != tc.kind {
					continue
				}
				outcome, _ := collectArtifact(context.Background(), s, spec, sourceFunc(func(_ context.Context, _ Artifact, dst io.Writer) error {
					_, err := dst.Write(tc.payload)
					return err
				}))
				if outcome.Error == nil || outcome.Error.Code != "invalid_artifact" || outcome.Path != "" {
					t.Fatalf("outcome = %+v", outcome)
				}
				entries, err := os.ReadDir(dir)
				if err != nil || len(entries) != 0 {
					t.Fatalf("invalid output left files: %v, %v", entries, err)
				}
			}
		})
	}
}
