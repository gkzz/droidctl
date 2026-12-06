//go:build linux || darwin

package diagnostics

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"hash/crc32"
	"image/png"
	"io"
	"strings"
)

func validHierarchy(src io.ReadSeeker) bool {
	reader := bufio.NewReader(src)
	if prefix, _ := reader.Peek(3); bytes.Equal(prefix, []byte{0xef, 0xbb, 0xbf}) {
		_, _ = reader.Discard(3)
	}
	decoder := xml.NewDecoder(reader)
	depth, seenRoot := 0, false
	for {
		offset := decoder.InputOffset()
		token, err := decoder.Token()
		if err == io.EOF {
			return seenRoot && depth == 0
		}
		if err != nil {
			return false
		}
		switch token := token.(type) {
		case xml.StartElement:
			if depth == 0 {
				if seenRoot || token.Name != (xml.Name{Local: "hierarchy"}) {
					return false
				}
				seenRoot = true
			}
			attributes := make(map[xml.Name]struct{}, len(token.Attr))
			for _, attr := range token.Attr {
				if _, duplicate := attributes[attr.Name]; duplicate {
					return false
				}
				attributes[attr.Name] = struct{}{}
			}
			depth++
		case xml.EndElement:
			depth--
		case xml.CharData:
			if depth == 0 && len(bytes.Trim(token, " \t\r\n")) != 0 {
				return false
			}
		case xml.Directive:
			return false
		case xml.ProcInst:
			if strings.EqualFold(token.Target, "xml") && (token.Target != "xml" || offset != 0) {
				return false
			}
		}
	}
}

func validPNG(src io.ReadSeeker) bool {
	if !validPNGChunks(src) {
		return false
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return false
	}
	_, err := png.Decode(bufio.NewReader(src))
	return err == nil
}

// Check framing and dimensions before the decoder allocates pixel storage.
// The decoder checks the image data, including its compression and filters.
func validPNGChunks(input io.Reader) bool {
	const (
		maxPixels    = 16 * 1024 * 1024
		maxDimension = 16384
	)
	src := bufio.NewReader(input)
	crc := crc32.NewIEEE()
	buffer := make([]byte, 32<<10)
	var signature [8]byte
	if _, err := io.ReadFull(src, signature[:]); err != nil || string(signature[:]) != "\x89PNG\r\n\x1a\n" {
		return false
	}
	var haveData, endedData, havePalette bool
	var checksum [4]byte
	var header [8]byte
	for chunk := 0; ; chunk++ {
		if _, err := io.ReadFull(src, header[:]); err != nil {
			return false
		}
		length := int64(binary.BigEndian.Uint32(header[:4]))
		kind := string(header[4:])
		if !validChunkType(kind) || (chunk == 0) != (kind == "IHDR") {
			return false
		}
		if haveData && kind != "IDAT" {
			endedData = true
		}
		crc.Reset()
		_, _ = crc.Write(header[4:])
		switch kind {
		case "IHDR":
			var ihdr [13]byte
			if length != int64(len(ihdr)) {
				return false
			}
			if _, err := io.ReadFull(io.TeeReader(src, crc), ihdr[:]); err != nil {
				return false
			}
			width := uint64(binary.BigEndian.Uint32(ihdr[:4]))
			height := uint64(binary.BigEndian.Uint32(ihdr[4:8]))
			if width == 0 || height == 0 || width > maxDimension || height > maxDimension || width*height > maxPixels {
				return false
			}
			length = 0
		case "PLTE":
			if havePalette || haveData || length == 0 || length > 768 || length%3 != 0 {
				return false
			}
			havePalette = true
		case "IDAT":
			if endedData {
				return false
			}
			haveData = true
		case "IEND":
			if length != 0 || !haveData {
				return false
			}
		default:
			if kind[0] >= 'A' && kind[0] <= 'Z' {
				return false
			}
		}
		if n, err := io.CopyBuffer(crc, io.LimitReader(src, length), buffer); err != nil || n != length {
			return false
		}
		if _, err := io.ReadFull(src, checksum[:]); err != nil || binary.BigEndian.Uint32(checksum[:]) != crc.Sum32() {
			return false
		}
		if kind == "IEND" {
			var trailing [1]byte
			_, err := io.ReadFull(src, trailing[:])
			return err == io.EOF
		}
	}
}

func validChunkType(kind string) bool {
	for i := range len(kind) {
		c := kind[i]
		if (c < 'A' || c > 'Z') && (i == 2 || c < 'a' || c > 'z') {
			return false
		}
	}
	return true
}
