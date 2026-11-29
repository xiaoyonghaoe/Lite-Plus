package store

import (
	"testing"

	"github.com/nuomiiiii/lite/nodemgt/models"
	"github.com/stretchr/testify/require"
)

func TestMultiNodeRouteListAndDeleteNode(t *testing.T) {
	st := testDB(t)

	in1 := &models.Inbound{NodeUUID: "n1", Name: "in-1", Protocol: "anytls", Port: 443, Enabled: true, SettingsJSON: `{"virtual_tags":["home"]}`}
	in2 := &models.Inbound{NodeUUID: "n2", Name: "in-2", Protocol: "anytls", Port: 443, Enabled: true}
	require.NoError(t, st.UpsertInbound(in1))
	require.NoError(t, st.UpsertInbound(in2))

	rt := &models.Route{
		NodeUUID: "n1",
		Name:     "cn-direct",
		Enabled:  true,
		RuleJSON: `{"node_uuids":["n1","n2"],"inbound_id":"` + in1.ID + `","inbound_ids":["` + in1.ID + `","` + in1.ID + `#home","` + in2.ID + `"],"outbound_id":"direct","domain":"geosite:cn"}`,
	}
	require.NoError(t, st.UpsertUserRoute(rt))

	listN1, err := st.ListRoutes("n1")
	require.NoError(t, err)
	require.Len(t, listN1, 1)
	require.Equal(t, rt.ID, listN1[0].ID)

	// ExpandRoutesForSnapshot on n1 expands into 2 rules (in1 + in1#home) and drops in2.
	validN1 := map[string]struct{}{
		in1.ID:           {},
		in1.ID + "#home": {},
	}
	expandedN1 := ExpandRoutesForSnapshot(listN1, validN1)
	require.Len(t, expandedN1, 2)
	require.Equal(t, in1.ID, routeRuleInboundID(expandedN1[0].RuleJSON))
	require.Equal(t, in1.ID+"#home", routeRuleInboundID(expandedN1[1].RuleJSON))

	// ExpandRoutesForSnapshot on n2 expands into 1 rule (in2).
	listN2, err := st.ListRoutes("n2")
	require.NoError(t, err)
	require.Len(t, listN2, 1)
	validN2 := map[string]struct{}{in2.ID: {}}
	expandedN2 := ExpandRoutesForSnapshot(listN2, validN2)
	require.Len(t, expandedN2, 1)
	require.Equal(t, in2.ID, routeRuleInboundID(expandedN2[0].RuleJSON))

	// Deleting n1 keeps the route on n2 with only in2 remaining.
	require.NoError(t, st.DeleteNode("n1"))
	got, err := st.GetRoute(rt.ID)
	require.NoError(t, err)
	require.Equal(t, "n2", got.NodeUUID)
	require.Equal(t, []string{"n2"}, RouteNodeUUIDs(*got))
	require.Equal(t, []string{in2.ID}, RouteInboundIDs(*got))

	// Deleting in2 removes the route completely since no explicit inbounds remain.
	require.NoError(t, st.DeleteInbound(in2.ID))
	_, err = st.GetRoute(rt.ID)
	require.ErrorIs(t, err, ErrNotFound)
}

func TestMultiNodeRouteRejectsUncoveredOutboundAndAllowsSharedOutbound(t *testing.T) {
	st := testDB(t)

	// Outbound only on n1 cannot be used by a route on [n1, n2].
	singleOut := &models.Outbound{
		NodeUUID: "n1",
		Name:     "only-n1",
		Protocol: "socks",
		Enabled:  true,
	}
	require.NoError(t, st.UpsertOutbound(singleOut))
	badOut := &models.Route{
		NodeUUID: "n1",
		Name:     "bad-outbound",
		Enabled:  true,
		RuleJSON: `{"node_uuids":["n1","n2"],"outbound_id":"` + singleOut.ID + `"}`,
	}
	require.ErrorIs(t, st.UpsertUserRoute(badOut), ErrInvalid)

	// Outbound natively bound to [n1, n2] CAN be used by a route on [n1, n2].
	sharedOut := &models.Outbound{
		NodeUUID:     "n1",
		Name:         "shared-us",
		Protocol:     "socks",
		Enabled:      true,
		SettingsJSON: `{"node_uuids":["n1","n2"],"address":"1.2.3.4","port":1080}`,
	}
	require.NoError(t, st.UpsertOutbound(sharedOut))

	// Duplicate tag on overlapping node n2 is rejected; non-overlapping node n3 is allowed.
	require.ErrorIs(t, st.UpsertOutbound(&models.Outbound{
		NodeUUID: "n2",
		Name:     "shared-us",
		Protocol: "socks",
		Enabled:  true,
	}), ErrConflict)
	require.NoError(t, st.UpsertOutbound(&models.Outbound{
		NodeUUID: "n3",
		Name:     "shared-us",
		Protocol: "socks",
		Enabled:  true,
	}))

	// ListOutbounds returns sharedOut on both n1 and n2.
	outN1, err := st.ListOutbounds("n1")
	require.NoError(t, err)
	require.Len(t, outN1, 2)
	outN2, err := st.ListOutbounds("n2")
	require.NoError(t, err)
	require.Len(t, outN2, 1)
	require.Equal(t, sharedOut.ID, outN2[0].ID)

	goodRoute := &models.Route{
		NodeUUID: "n1",
		Name:     "use-shared",
		Enabled:  true,
		RuleJSON: `{"node_uuids":["n1","n2"],"outbound_id":"` + sharedOut.ID + `"}`,
	}
	require.NoError(t, st.UpsertUserRoute(goodRoute))

	// Deleting n1 keeps sharedOut on n2 with node_uuid promoted to n2.
	require.NoError(t, st.DeleteNode("n1"))
	gotOb, err := st.GetOutbound(sharedOut.ID)
	require.NoError(t, err)
	require.Equal(t, "n2", gotOb.NodeUUID)
	require.Equal(t, []string{"n2"}, OutboundNodeUUIDs(*gotOb))
}
