package researchanr

import (
	"encoding/json/v2"
	"strings"
)

type Finding struct {
	Status      string
	Title       string
	ResourceIDs [3]string
}

type hierarchyNode struct {
	Attributes map[string]string `json:"attributes"`
	Children   []hierarchyNode   `json:"children"`
}

// DetectPixelLauncher examines a single saved Maestro hierarchy.
func DetectPixelLauncher(data []byte) Finding {
	unknown := Finding{Status: "indeterminate"}
	absent := Finding{Status: "not_detected"}
	var root hierarchyNode
	if json.Unmarshal(data, &root) != nil {
		return unknown
	}
	var found Finding
	var owner *hierarchyNode
	var visit func(*hierarchyNode, *hierarchyNode) bool
	visit = func(n, panel *hierarchyNode) bool {
		if len(n.Attributes) == 0 && len(n.Children) == 0 {
			return false
		}
		id := n.Attributes["resource-id"]
		if id == "android:id/parentPanel" {
			panel = n
		}
		for i, key := range [...]string{"android:id/alertTitle", "android:id/aerr_close", "android:id/aerr_wait"} {
			if id != key {
				continue
			}
			if found.ResourceIDs[i] != "" || panel == nil || (owner != nil && owner != panel) {
				return false
			}
			owner = panel
			found.ResourceIDs[i] = id
			if i == 0 {
				found.Title = n.Attributes["text"]
				if strings.TrimSpace(found.Title) == "" {
					return false
				}
			}
		}
		for i := range n.Children {
			if !visit(&n.Children[i], panel) {
				return false
			}
		}
		return true
	}
	if !visit(&root, nil) {
		return unknown
	}
	matches := strings.ReplaceAll(found.Title, "’", "'") == "Pixel Launcher isn't responding"
	if !matches && found.ResourceIDs[1] == "" && found.ResourceIDs[2] == "" {
		return absent
	}
	if found.ResourceIDs[0] == "" || found.ResourceIDs[1] == "" || found.ResourceIDs[2] == "" {
		return unknown
	}
	if !matches {
		return absent
	}
	found.Status = "detected"
	return found
}
