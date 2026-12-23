package anr

import (
	"bytes"
	"encoding/xml"
	"io"
	"strings"
)

// Finding separates the dialog owner's package from the displayed app label.
type Finding struct {
	Status   string
	Owner    string
	AppLabel string
}

type panel struct {
	owner    string
	hasTitle bool
}

type observation struct {
	usable         bool
	panel          *panel
	closeApp, wait bool
	label          string
}

// DetectXML classifies one foreground UI Automator hierarchy without device access.
func DetectXML(data []byte) Finding {
	unknown := Finding{Status: "indeterminate"}
	var seen observation
	var stack []*panel
	var root bool
	data = bytes.TrimPrefix(data, []byte("\uFEFF"))
	decoder := xml.NewDecoder(bytes.NewReader(data))
	for {
		offset := decoder.InputOffset()
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return unknown
		}
		switch t := token.(type) {
		case xml.StartElement:
			attrs := make(map[string]string, len(t.Attr))
			for _, a := range t.Attr {
				if _, dup := attrs[a.Name.Local]; dup || a.Name.Space != "" {
					return unknown
				}
				attrs[a.Name.Local] = a.Value
			}
			if len(stack) == 0 {
				if root || t.Name != (xml.Name{Local: "hierarchy"}) {
					return unknown
				}
				root = true
				stack = append(stack, nil)
				continue
			}
			if t.Name != (xml.Name{Local: "node"}) {
				return unknown
			}
			current := stack[len(stack)-1]
			if attrs["resource-id"] == "android:id/parentPanel" {
				current = &panel{owner: attrs["package"]}
			}
			if !seen.add(attrs, current) {
				return unknown
			}
			stack = append(stack, current)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(bytes.TrimSpace(t)) != 0 {
				return unknown
			}
		case xml.Directive:
			return unknown
		case xml.ProcInst:
			if offset != 0 || t.Target != "xml" {
				return unknown
			}
		}
	}
	if !seen.usable {
		return unknown
	}
	if seen.label == "" && !seen.closeApp && !seen.wait {
		return Finding{Status: "not_detected"}
	}
	if seen.label == "" || !seen.closeApp || !seen.wait {
		return unknown
	}
	return Finding{Status: "detected", Owner: seen.panel.owner, AppLabel: seen.label}
}

// add rejects incomplete nodes and evidence spread across dialogs.
func (o *observation) add(attrs map[string]string, current *panel) bool {
	pkg := attrs["package"]
	if strings.TrimSpace(pkg) == "" || attrs["visible-to-user"] == "false" {
		return false
	}
	o.usable = o.usable || strings.TrimSpace(attrs["class"]) != ""
	switch attrs["resource-id"] {
	case "android:id/alertTitle":
		text := strings.TrimSpace(attrs["text"])
		if text == "" {
			return false
		}
		label, matched := appLabel(text)
		if matched && label == "" {
			return false
		}
		if current == nil {
			return !matched
		}
		// Ordinary titles count toward panel uniqueness without selecting an ANR panel.
		if current.hasTitle {
			return false
		}
		current.hasTitle = true
		if !matched {
			return true
		}
		o.label = label
	case "android:id/aerr_close":
		if o.closeApp {
			return false
		}
		o.closeApp = true
	case "android:id/aerr_wait":
		if o.wait {
			return false
		}
		o.wait = true
	default:
		return true
	}
	if current == nil || current.owner != pkg || (o.panel != nil && o.panel != current) {
		return false
	}
	o.panel = current
	return true
}

// appLabel reports a matching ANR title even when the app name is missing.
func appLabel(title string) (string, bool) {
	for _, suffix := range []string{"isn't responding", "isn’t responding"} {
		if title == suffix {
			return "", true
		}
		if label, ok := strings.CutSuffix(title, " "+suffix); ok {
			return strings.TrimSpace(label), true
		}
	}
	if rest, ok := strings.CutPrefix(title, "「"); ok {
		if label, ok := strings.CutSuffix(rest, "」は応答していません"); ok {
			return strings.TrimSpace(label), true
		}
	}
	return "", false
}
