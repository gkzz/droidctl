//go:build linux || darwin

package diagnostics

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type sourceFunc func(context.Context, Artifact, io.Writer) error

func (f sourceFunc) Capture(ctx context.Context, artifact Artifact, dst io.Writer) error {
	return f(ctx, artifact, dst)
}

func outputPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "capture")
}

func TestCollectPreservesPublishedEvidenceOnTransportLoss(t *testing.T) {
	dir := outputPath(t)
	var calls []Artifact
	result := Collect(context.Background(), dir, "synthetic", sourceFunc(func(_ context.Context, artifact Artifact, dst io.Writer) error {
		calls = append(calls, artifact)
		if artifact == Logcat {
			_, err := io.WriteString(dst, "synthetic log")
			return err
		}
		return errors.Join(ErrTransportLost, errors.New("private payload"))
	}))
	if result.Status != "partial" || len(calls) != 2 || len(result.Artifacts) != 3 {
		t.Fatalf("expected partial collection and two attempts, got %+v, %v", result, calls)
	}
	if result.Artifacts[1].Status != "failed" || result.Artifacts[2].Status != "skipped" {
		t.Fatalf("unexpected outcomes: %+v", result.Artifacts)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "logcat.txt")); err != nil || string(data) != "synthetic log" {
		t.Fatalf("published log = %q, %v", data, err)
	}
	if result.ManifestPath != filepath.Join(dir, "manifest.json") {
		t.Fatalf("manifest path = %q", result.ManifestPath)
	}
}

func syntheticPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(1, 0, color.RGBA{R: 255, G: 12, B: 34, A: 255})
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func TestCollectManifest(t *testing.T) {
	picture := syntheticPNG(t)
	payloads := map[Artifact][]byte{
		Logcat: []byte("synthetic evidence"), Hierarchy: []byte("<?xml version='1.0'?><hierarchy><node /></hierarchy>"), Screenshot: picture,
	}
	for _, tc := range []struct {
		name, status string
		accept       func(Artifact) bool
		count        int
	}{
		{"complete", "success", func(Artifact) bool { return true }, 3},
		{"some", "partial", func(a Artifact) bool { return a != Hierarchy }, 2},
		{"none", "failed", func(Artifact) bool { return false }, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := outputPath(t)
			result := Collect(context.Background(), dir, "synthetic", sourceFunc(func(_ context.Context, a Artifact, dst io.Writer) error {
				if _, err := dst.Write(payloads[a]); err != nil {
					return err
				}
				if !tc.accept(a) {
					return errors.New("synthetic evidence must stay private")
				}
				return nil
			}))
			if result.Status != tc.status || result.Error != nil || result.ManifestError != nil {
				t.Fatalf("result = %+v", result)
			}
			raw, err := os.ReadFile(result.ManifestPath)
			if err != nil {
				t.Fatal(err)
			}
			var manifest struct {
				Version   int                          `json:"schema_version"`
				Serial    string                       `json:"serial"`
				Status    string                       `json:"status"`
				Artifacts []map[string]json.RawMessage `json:"artifacts"`
			}
			if err := json.Unmarshal(raw, &manifest); err != nil {
				t.Fatal(err)
			}
			if manifest.Version != 1 || manifest.Serial != "synthetic" || manifest.Status != tc.status ||
				len(manifest.Artifacts) != 3 || bytes.Contains(raw, []byte("synthetic evidence")) {
				t.Fatalf("manifest = %s", raw)
			}
			cases := []struct {
				name Artifact
				path string
			}{{Logcat, "logcat.txt"}, {Hierarchy, "hierarchy.xml"}, {Screenshot, "screenshot.png"}}
			for i, expected := range cases {
				item := manifest.Artifacts[i]
				if string(item["name"]) != strconv.Quote(string(expected.name)) {
					t.Fatalf("item %d has wrong name: %s", i, raw)
				}
				if !tc.accept(expected.name) {
					if item["path"] != nil || string(item["status"]) != `"failed"` ||
						!bytes.Contains(item["error"], []byte(`"code":"adb_failed"`)) ||
						!bytes.Contains(item["error"], []byte(`"message":`)) {
						t.Fatalf("invalid failed item: %s", raw)
					}
					continue
				}
				if string(item["path"]) != strconv.Quote(expected.path) || item["error"] != nil || string(item["status"]) != `"success"` {
					t.Fatalf("invalid published item: %s", raw)
				}
				data, err := os.ReadFile(filepath.Join(dir, expected.path))
				if err != nil || !bytes.Equal(data, payloads[expected.name]) {
					t.Fatalf("%s did not preserve bytes: %v", expected.path, err)
				}
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 1+tc.count {
				t.Fatalf("unexpected output: %v, %v", entries, err)
			}
		})
	}
}

func TestCollectStepAndCommandDeadline(t *testing.T) {
	for _, commandTimeout := range []bool{false, true} {
		t.Run(strconv.FormatBool(commandTimeout), func(t *testing.T) {
			dir := outputPath(t)
			synctest.Test(t, func(t *testing.T) {
				ctx := context.Background()
				if commandTimeout {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, time.Second)
					defer cancel()
				}
				var calls []Artifact
				start := time.Now()
				result := Collect(ctx, dir, "synthetic", sourceFunc(func(step context.Context, a Artifact, dst io.Writer) error {
					calls = append(calls, a)
					switch a {
					case Hierarchy:
						<-step.Done()
						return step.Err()
					case Screenshot:
						_, err := dst.Write(syntheticPNG(t))
						return err
					default:
						return nil
					}
				}))
				if result.Status != "partial" || result.Artifacts[1].Error == nil || result.Artifacts[1].Error.Code != "timeout" ||
					result.ManifestPath == "" {
					t.Fatalf("result = %+v", result)
				}
				if commandTimeout {
					if len(calls) != 2 || result.Artifacts[2].Status != "skipped" || result.Artifacts[2].Error.Code != "timeout" ||
						result.Error == nil || result.Error.Code != "timeout" || time.Since(start) != time.Second {
						t.Fatalf("command deadline result = %+v, calls = %v", result, calls)
					}
				} else if len(calls) != 3 || result.Artifacts[2].Status != "success" || result.Error != nil ||
					time.Since(start) != 15*time.Second {
					t.Fatalf("step deadline result = %+v, calls = %v", result, calls)
				}
			})
		})
	}
}

func TestCollectStepTimeoutWithTransportUncertainty(t *testing.T) {
	dir := outputPath(t)
	synctest.Test(t, func(t *testing.T) {
		var calls []Artifact
		result := Collect(t.Context(), dir, "synthetic", sourceFunc(func(step context.Context, a Artifact, _ io.Writer) error {
			calls = append(calls, a)
			if a == Hierarchy {
				<-step.Done()
				return ErrTransportUncertain
			}
			return nil
		}))
		if len(calls) != 2 || result.Status != "partial" || result.Error == nil || result.Error.Code != "adb_failed" {
			t.Fatalf("result = %+v, calls = %v", result, calls)
		}
		failed, skipped := result.Artifacts[1], result.Artifacts[2]
		if failed.Status != "failed" || failed.Error == nil || failed.Error.Code != "timeout" ||
			skipped.Status != "skipped" || skipped.Error == nil || skipped.Error.Code != "adb_failed" {
			t.Fatalf("failed = %+v, skipped = %+v", failed, skipped)
		}
	})
}

func TestCollectInterruptedBeforeReservation(t *testing.T) {
	for _, code := range []string{"cancelled", "timeout"} {
		t.Run(code, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if code == "timeout" {
				ctx, cancel = context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
				defer cancel()
			}
			dir := outputPath(t)
			result := Collect(ctx, dir, "synthetic", sourceFunc(func(context.Context, Artifact, io.Writer) error {
				t.Fatal("capture started after interruption")
				return nil
			}))
			if result.Error == nil || result.Error.Code != code || result.Status != "failed" || result.ManifestPath != "" {
				t.Fatalf("result = %+v", result)
			}
			if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("output directory should remain absent: %v", err)
			}
		})
	}
}

func TestCollectCancellation(t *testing.T) {
	for _, collision := range []bool{false, true} {
		t.Run(fmt.Sprintf("collision=%v", collision), func(t *testing.T) {
			dir := outputPath(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			started := make(chan struct{})
			go func() {
				select {
				case <-started:
					cancel()
				case <-ctx.Done():
				}
			}()
			calls := 0
			result := Collect(ctx, dir, "synthetic", sourceFunc(func(step context.Context, a Artifact, dst io.Writer) error {
				calls++
				if a == Logcat {
					return nil
				}
				if a != Hierarchy {
					t.Fatal("unexpected capture after cancellation")
				}
				if collision {
					if err := os.Mkdir(filepath.Join(dir, "manifest.json"), 0o700); err != nil {
						t.Fatal(err)
					}
				}
				_, err := io.WriteString(dst, "<hierarchy>")
				if err != nil {
					t.Fatal(err)
				}
				close(started)
				<-step.Done()
				return step.Err()
			}))
			if result.Error == nil || result.Error.Code != "cancelled" || result.Artifacts[2].Status != "skipped" ||
				result.Artifacts[2].Error.Code != "cancelled" {
				t.Fatalf("result = %+v", result)
			}
			if collision {
				if result.ManifestPath != "" || result.ManifestError == nil || result.ManifestError.Code != "io_failed" {
					t.Fatalf("expected separate manifest error: %+v", result)
				}
			} else {
				data, err := os.ReadFile(result.ManifestPath)
				if err != nil || !bytes.Contains(data, []byte(`"code":"cancelled"`)) {
					t.Fatalf("cancelled manifest = %s, %v", data, err)
				}
			}
			if calls != 2 || result.Status != "partial" || result.Artifacts[1].Status != "failed" {
				t.Fatalf("interrupted result = %+v, calls = %v", result, calls)
			}
			if _, err := os.Stat(filepath.Join(dir, "logcat.txt")); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(dir, "hierarchy.xml.partial")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("partial file: %v", err)
			}
		})
	}
}

func TestCollectStopsOnIdentityUncertainty(t *testing.T) {
	dir := outputPath(t)
	var calls int
	result := Collect(context.Background(), dir, "synthetic", sourceFunc(func(_ context.Context, _ Artifact, dst io.Writer) error {
		calls++
		if _, err := io.WriteString(dst, "synthetic prefix"); err != nil {
			return err
		}
		return fmt.Errorf("wrapped source error: %w", ErrTransportUncertain)
	}))
	if calls != 1 || result.Status != "failed" || result.Error == nil || result.Error.Code != "adb_failed" ||
		result.Artifacts[0].Status != "failed" || result.Artifacts[1].Status != "skipped" || result.Artifacts[2].Status != "skipped" {
		t.Fatalf("result = %+v, calls = %d", result, calls)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "manifest.json" {
		t.Fatalf("unexpected output: %v, %v", entries, err)
	}
}

func TestManifestFailurePreservesTransportFailure(t *testing.T) {
	dir := outputPath(t)
	result := Collect(context.Background(), dir, "synthetic", sourceFunc(func(_ context.Context, _ Artifact, _ io.Writer) error {
		if err := os.Mkdir(filepath.Join(dir, "manifest.json"), 0o700); err != nil {
			t.Fatal(err)
		}
		return ErrTransportLost
	}))
	if result.Error == nil || result.Error.Code != "adb_failed" ||
		result.ManifestError == nil || result.ManifestError.Code != "io_failed" || result.ManifestPath != "" {
		t.Fatalf("result = %+v", result)
	}
}

func TestManifestFailureAfterAllArtifacts(t *testing.T) {
	dir := outputPath(t)
	result := Collect(context.Background(), dir, "synthetic", sourceFunc(func(_ context.Context, a Artifact, dst io.Writer) error {
		switch a {
		case Hierarchy:
			_, err := io.WriteString(dst, "<hierarchy/>")
			return err
		case Screenshot:
			if err := os.Symlink("missing", filepath.Join(dir, "manifest.json")); err != nil {
				t.Fatal(err)
			}
			_, err := dst.Write(syntheticPNG(t))
			return err
		default:
			return nil
		}
	}))
	if result.Status != "partial" || result.ManifestPath != "" || result.Error == nil || result.Error.Code != "io_failed" {
		t.Fatalf("result = %+v", result)
	}
	if result.ManifestError == nil || !strings.Contains(result.ManifestError.Message, ": link") ||
		!strings.Contains(result.ManifestError.Message, "file exists") ||
		strings.Contains(result.ManifestError.Message, dir) {
		t.Fatalf("manifest error = %+v", result.ManifestError)
	}
	for _, artifact := range result.Artifacts {
		if artifact.Status != "success" {
			t.Fatalf("artifact = %+v", artifact)
		}
		if _, err := os.Stat(filepath.Join(dir, artifact.Path)); err != nil {
			t.Fatal(err)
		}
	}
	if target, err := os.Readlink(filepath.Join(dir, "manifest.json")); target != "missing" || err != nil {
		t.Fatalf("existing manifest entry changed: %q, %v", target, err)
	}
}

func TestArtifactSizeBoundaries(t *testing.T) {
	for _, limit := range []int{4 << 20, 8 << 20, 32 << 20} {
		for _, extra := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/extra=%v", limit, extra), func(t *testing.T) {
				dir := outputPath(t)
				s, err := reserve(dir)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = s.dir.Close() })
				spec := artifactSpec{name: Logcat, filename: "test", maxBytes: limit}
				result, _ := collectArtifact(context.Background(), s, spec, sourceFunc(func(_ context.Context, _ Artifact, dst io.Writer) error {
					block := make([]byte, 64<<10)
					for range limit / len(block) {
						if _, err := dst.Write(block); err != nil {
							return err
						}
					}
					if extra {
						_, err := dst.Write([]byte{0})
						return err
					}
					return nil
				}))
				info, err := os.Stat(filepath.Join(dir, "test"))
				if extra {
					if result.Error == nil || result.Error.Code != "size_limit" || !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("overflow = %+v, file error = %v", result, err)
					}
				} else if result.Status != "success" || err != nil || info.Size() != int64(limit) {
					t.Fatalf("exact bound = %+v, file = %v, file error = %v", result, info, err)
				}
			})
		}
	}
}
