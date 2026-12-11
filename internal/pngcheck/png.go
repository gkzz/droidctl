package pngcheck

import (
	"bufio"
	"image/png"
	"io"
)

// Valid checks dimensions, decodes the PNG, and rejects trailing data.
func Valid(src io.ReadSeeker) bool {
	const (
		maxPixels    = 16 * 1024 * 1024
		maxDimension = 16384
	)
	config, err := png.DecodeConfig(src)
	if err != nil || config.Width <= 0 || config.Height <= 0 ||
		config.Width > maxDimension || config.Height > maxDimension ||
		config.Width*config.Height > maxPixels {
		return false
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return false
	}
	reader := bufio.NewReader(src)
	if _, err := png.Decode(reader); err != nil {
		return false
	}
	_, err = reader.ReadByte()
	return err == io.EOF
}
