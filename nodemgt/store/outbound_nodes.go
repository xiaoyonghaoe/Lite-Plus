package store

import (
	"encoding/json"
	"strings"

	"github.com/nuomiiiii/lite/nodemgt/models"
)

// OutboundNodeUUIDs returns all target node UUIDs for an outbound.
func OutboundNodeUUIDs(row models.Outbound) []string {
	var parsed struct {
		NodeUUIDs []string `json:"node_uuids"`
	}
	if strings.TrimSpace(row.SettingsJSON) != "" {
		_ = json.Unmarshal([]byte(row.SettingsJSON), &parsed)
	}
	return NormalizeRouteNodeUUIDs(row.NodeUUID, parsed.NodeUUIDs)
}

// OutboundAppliesToNode reports whether an outbound targets nodeUUID.
func OutboundAppliesToNode(row models.Outbound, nodeUUID string) bool {
	nodeUUID = strings.TrimSpace(nodeUUID)
	if nodeUUID == "" {
		return true
	}
	for _, id := range OutboundNodeUUIDs(row) {
		if id == nodeUUID {
			return true
		}
	}
	return false
}

// OutboundCoversAllNodes reports whether row is deployed on every node in nodeUUIDs.
func OutboundCoversAllNodes(row models.Outbound, nodeUUIDs []string) bool {
	if len(nodeUUIDs) == 0 {
		return false
	}
	have := make(map[string]struct{})
	for _, id := range OutboundNodeUUIDs(row) {
		have[id] = struct{}{}
	}
	for _, need := range nodeUUIDs {
		need = strings.TrimSpace(need)
		if need == "" {
			continue
		}
		if _, ok := have[need]; !ok {
			return false
		}
	}
	return true
}

// OutboundNodesOverlap reports whether two node lists share at least one node UUID.
func OutboundNodesOverlap(a, b []string) bool {
	set := make(map[string]struct{}, len(a))
	for _, id := range a {
		id = strings.TrimSpace(id)
		if id != "" {
			set[id] = struct{}{}
		}
	}
	for _, id := range b {
		id = strings.TrimSpace(id)
		if _, ok := set[id]; ok {
			return true
		}
	}
	return false
}

// RemoveNodeFromOutbound strips dropUUID from an outbound. It returns keep=false
// when the outbound has no remaining target nodes and should be deleted.
func RemoveNodeFromOutbound(row *models.Outbound, dropUUID string) (keep bool, changed bool) {
	dropUUID = strings.TrimSpace(dropUUID)
	if row == nil || dropUUID == "" {
		return true, false
	}
	ids := OutboundNodeUUIDs(*row)
	remaining := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == dropUUID {
			changed = true
			continue
		}
		remaining = append(remaining, id)
	}
	if !changed {
		return true, false
	}
	if len(remaining) == 0 {
		return false, true
	}
	row.NodeUUID = remaining[0]
	var m map[string]any
	if err := json.Unmarshal([]byte(row.SettingsJSON), &m); err != nil || m == nil {
		m = map[string]any{}
	}
	if len(remaining) > 1 {
		m["node_uuids"] = remaining
	} else {
		delete(m, "node_uuids")
	}
	if b, err := json.Marshal(m); err == nil {
		row.SettingsJSON = string(b)
	}
	return true, true
}
