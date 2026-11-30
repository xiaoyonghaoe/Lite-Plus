package routetest

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoadSRSStrictRepoUnconfiguredFailsWithoutUpstreamFallback(t *testing.T) {
	ClearSRSCache()
	_, err := loadSRSRuleSet(context.Background(), nil, "geosite", "cn")
	require.Error(t, err)
	require.Contains(t, err.Error(), "not configured")
}
