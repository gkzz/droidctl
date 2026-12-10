//go:build linux || darwin

package diagnostics

import (
	"bufio"
	"bytes"
	"encoding/xml"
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
