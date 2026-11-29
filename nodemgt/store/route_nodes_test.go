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

func TestMultiNodeRouteRejectsCustomOutboundAndFailover(t *testing.T) {
	st := testDB(t)

	badOut := &models.Route{
		NodeUUID: "n1",
		Name:     "bad-outbound",
		Enabled:  true,
		RuleJSON: `{"node_uuids":["n1","n2"],"outbound_id":"out-custom"}`,
	}
	require.ErrorIs(t, st.UpsertUserRoute(badOut), ErrInvalid)

	badFailover := &models.Route{
		NodeUUID: "n1",
		Name:     "bad-failover",
		Enabled:  true,
		RuleJSON: `{"node_uuids":["n1","n2"],"outbound_id":"direct","strategy":"failover","backup_outbound_id":"out-custom"}`,
	}
	require.ErrorIs(t, st.UpsertUserRoute(badFailover), ErrInvalid)
}
