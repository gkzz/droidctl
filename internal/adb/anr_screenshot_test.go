package adb

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestPublishANRScreenshot(t *testing.T) {
	for _, tc := range []struct {
		name         string
		malformed    bool
		blockPublish bool
	}{
		{name: "valid"},
		{name: "missing image data", malformed: true},
		{name: "rename fails", blockPublish: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			evidence := t.TempDir()
			dest := filepath.Join(evidence, "screenshot.png")
			staged := dest + ".unvalidated"
			if tc.malformed {
				if err := os.WriteFile(staged, []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x00IEND\xaeB\x60\x82"), 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				file, err := os.Create(staged)
				if err != nil {
					t.Fatal(err)
				}
				encodeErr := png.Encode(file, image.NewRGBA(image.Rect(0, 0, 1, 1)))
				if err := file.Close(); err != nil {
					t.Fatal(err)
				}
				if encodeErr != nil {
					t.Fatal(encodeErr)
				}
			}
			if tc.blockPublish {
				if err := os.Mkdir(dest, 0700); err != nil {
					t.Fatal(err)
				}
			}
			err := publishANRScreenshot(evidence)
			if tc.malformed || tc.blockPublish {
				if err == nil {
					t.Fatal("expected publishing to fail")
				}
				if _, err := os.Stat(staged); err != nil {
					t.Fatalf("staged evidence unavailable: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(dest); err != nil {
				t.Fatal(err)
			}
		})
	}
}
