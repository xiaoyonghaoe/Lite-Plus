package store

import (
	"testing"

	"github.com/nuomiiiii/lite/nodemgt/models"
	"github.com/stretchr/testify/require"
)

func TestMultiNodeRouteListAndDeleteNode(t *testing.T) {
	st := testDB(t)

	rt := &models.Route{
		NodeUUID: "n1",
		Name:     "cn-direct",
		Enabled:  true,
		RuleJSON: `{"node_uuids":["n1","n2"],"outbound_id":"direct","domain":"geosite:cn"}`,
	}
	require.NoError(t, st.UpsertUserRoute(rt))

	listN1, err := st.ListRoutes("n1")
	require.NoError(t, err)
	require.Len(t, listN1, 1)
	require.Equal(t, rt.ID, listN1[0].ID)

	listN2, err := st.ListRoutes("n2")
	require.NoError(t, err)
	require.Len(t, listN2, 1)
	require.Equal(t, rt.ID, listN2[0].ID)

	listN3, err := st.ListRoutes("n3")
	require.NoError(t, err)
	require.Empty(t, listN3)

	// Deleting n1 should keep the route on n2 and promote n2 as primary node_uuid.
	require.NoError(t, st.DeleteNode("n1"))
	got, err := st.GetRoute(rt.ID)
	require.NoError(t, err)
	require.Equal(t, "n2", got.NodeUUID)
	require.Equal(t, []string{"n2"}, RouteNodeUUIDs(*got))

	// Deleting n2 removes the route completely.
	require.NoError(t, st.DeleteNode("n2"))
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
