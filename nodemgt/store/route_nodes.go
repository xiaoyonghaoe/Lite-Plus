package store

import (
	"encoding/json"
	"strings"

	"github.com/nuomiiiii/lite/nodemgt/inboundcfg"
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

// NormalizeRouteInboundIDs returns trimmed, deduplicated inbound IDs (supporting
// virtual inbound IDs like "baseID#tag"). When inboundIDs is non-empty, its
// order is preserved; otherwise primary is used.
func NormalizeRouteInboundIDs(primary string, inboundIDs []string) []string {
	seen := make(map[string]struct{}, len(inboundIDs)+1)
	out := make([]string, 0, len(inboundIDs)+1)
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
	for _, id := range inboundIDs {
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

// RouteInboundIDs returns all target inbound IDs (including virtual IDs) for a route.
func RouteInboundIDs(row models.Route) []string {
	var parsed struct {
		InboundID  string   `json:"inbound_id"`
		InboundIDs []string `json:"inbound_ids"`
	}
	if strings.TrimSpace(row.RuleJSON) != "" {
		_ = json.Unmarshal([]byte(row.RuleJSON), &parsed)
	}
	return NormalizeRouteInboundIDs(parsed.InboundID, parsed.InboundIDs)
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

// ExpandRoutesForSnapshot expands multi-inbound routes into per-inbound Route
// records filtered to the inbounds present on the target node. Existing agent
// binaries (both sing-box and xray) compile each expanded route natively,
// including mixed normal + virtual inbounds.
func ExpandRoutesForSnapshot(routes []models.Route, validInboundIDs map[string]struct{}) []models.Route {
	out := make([]models.Route, 0, len(routes))
	for _, row := range routes {
		inbIDs := RouteInboundIDs(row)
		if len(inbIDs) == 0 {
			out = append(out, row)
			continue
		}
		matched := make([]string, 0, len(inbIDs))
		for _, id := range inbIDs {
			if _, ok := validInboundIDs[id]; ok {
				matched = append(matched, id)
			}
		}
		if len(matched) == 0 {
			continue
		}
		if len(matched) == 1 && len(inbIDs) == 1 && routeRuleInboundID(row.RuleJSON) == matched[0] {
			out = append(out, row)
			continue
		}
		baseRule := routeRuleMap(row.RuleJSON)
		delete(baseRule, "inbound_ids")
		delete(baseRule, "node_uuids")
		for idx, id := range matched {
			clonedRule := make(map[string]any, len(baseRule)+1)
			for k, v := range baseRule {
				clonedRule[k] = v
			}
			clonedRule["inbound_id"] = id
			item := row
			if idx > 0 {
				item.ID = row.ID + "::" + id
			}
			item.RuleJSON = marshalRouteRule(clonedRule)
			out = append(out, item)
		}
	}
	return out
}

// RemoveNodeFromRoute strips dropUUID (and any inbounds listed in dropInboundBaseIDs)
// from a route. It returns keep=false when the route has no remaining target nodes
// (or had explicit inbounds and none remain) and should be deleted.
func RemoveNodeFromRoute(row *models.Route, dropUUID string, dropInboundBaseIDs map[string]struct{}) (keep bool, changed bool) {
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
	inbIDs := RouteInboundIDs(*row)
	hadExplicitInbounds := len(inbIDs) > 0
	remainingInbs := make([]string, 0, len(inbIDs))
	for _, inbID := range inbIDs {
		baseID, _ := inboundcfg.SplitVirtualInboundID(inbID)
		if _, drop := dropInboundBaseIDs[baseID]; drop {
			changed = true
			continue
		}
		remainingInbs = append(remainingInbs, inbID)
	}
	if !changed {
		return true, false
	}
	if len(remaining) == 0 || (hadExplicitInbounds && len(remainingInbs) == 0) {
		return false, true
	}
	row.NodeUUID = remaining[0]
	rule := routeRuleMap(row.RuleJSON)
	if len(remaining) > 1 {
		rule["node_uuids"] = remaining
	} else {
		delete(rule, "node_uuids")
	}
	if hadExplicitInbounds {
		rule["inbound_id"] = remainingInbs[0]
		if len(remainingInbs) > 1 {
			rule["inbound_ids"] = remainingInbs
		} else {
			delete(rule, "inbound_ids")
		}
	}
	row.RuleJSON = marshalRouteRule(rule)
	return true, true
}

// RemoveInboundFromRoute strips dropBaseID (and any virtual tags "dropBaseID#*")
// from a route. Returns keep=false if the route had explicit inbound_ids and none remain.
func RemoveInboundFromRoute(row *models.Route, dropBaseID string) (keep bool, changed bool, remainingInbounds []string) {
	dropBaseID = strings.TrimSpace(dropBaseID)
	if row == nil || dropBaseID == "" {
		return true, false, nil
	}
	inbIDs := RouteInboundIDs(*row)
	if len(inbIDs) == 0 {
		return true, false, nil
	}
	remaining := make([]string, 0, len(inbIDs))
	for _, id := range inbIDs {
		baseID, _ := inboundcfg.SplitVirtualInboundID(id)
		if baseID == dropBaseID {
			changed = true
			continue
		}
		remaining = append(remaining, id)
	}
	if !changed {
		return true, false, inbIDs
	}
	if len(remaining) == 0 {
		return false, true, nil
	}
	rule := routeRuleMap(row.RuleJSON)
	rule["inbound_id"] = remaining[0]
	if len(remaining) > 1 {
		rule["inbound_ids"] = remaining
	} else {
		delete(rule, "inbound_ids")
	}
	row.RuleJSON = marshalRouteRule(rule)
	return true, true, remaining
}
