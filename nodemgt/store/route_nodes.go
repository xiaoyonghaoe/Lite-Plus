package store

import (
	"encoding/json"
	"strings"

	"github.com/nuomiiiii/lite/nodemgt/models"
)

// NormalizeRouteNodeUUIDs returns trimmed, deduplicated node UUIDs.
// When nodeUUIDs is non-empty, its order is preserved; otherwise primary is used.
func NormalizeRouteNodeUUIDs(primary string, nodeUUIDs []string) []string {
	seen := make(map[string]struct{}, len(nodeUUIDs)+1)
	out := make([]string, 0, len(nodeUUIDs)+1)
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	for _, id := range nodeUUIDs {
		add(id)
	}
	if len(out) == 0 {
		add(primary)
	}
	return out
}

// RouteNodeUUIDs returns all target node UUIDs for a route.
func RouteNodeUUIDs(row models.Route) []string {
	var parsed struct {
		NodeUUIDs []string `json:"node_uuids"`
	}
	if strings.TrimSpace(row.RuleJSON) != "" {
		_ = json.Unmarshal([]byte(row.RuleJSON), &parsed)
	}
	return NormalizeRouteNodeUUIDs(row.NodeUUID, parsed.NodeUUIDs)
}

// RouteAppliesToNode reports whether a route targets nodeUUID.
func RouteAppliesToNode(row models.Route, nodeUUID string) bool {
	nodeUUID = strings.TrimSpace(nodeUUID)
	if nodeUUID == "" {
		return true
	}
	for _, id := range RouteNodeUUIDs(row) {
		if id == nodeUUID {
			return true
		}
	}
	return false
}

// RemoveNodeFromRoute strips dropUUID from a route. It returns keep=false when
// the route has no remaining target nodes and should be deleted.
func RemoveNodeFromRoute(row *models.Route, dropUUID string) (keep bool, changed bool) {
	dropUUID = strings.TrimSpace(dropUUID)
	if row == nil || dropUUID == "" {
		return true, false
	}
	ids := RouteNodeUUIDs(*row)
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
	rule := routeRuleMap(row.RuleJSON)
	if len(remaining) > 1 {
		rule["node_uuids"] = remaining
	} else {
		delete(rule, "node_uuids")
	}
	row.RuleJSON = marshalRouteRule(rule)
	return true, true
}
