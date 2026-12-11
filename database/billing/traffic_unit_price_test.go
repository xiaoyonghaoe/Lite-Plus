package billing

import (
	"context"
	"testing"
	"time"

	"github.com/nuomiiiii/lite/database/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPricePerTBCNY(t *testing.T) {
	const gib int64 = 1024 * 1024 * 1024
	rates := map[string]string{
		"USD": "1",
		"CNY": "7.2",
		"EUR": "0.9",
	}

	// Monthly USD: $5.49 / 500 GiB * 1024 * 7.2 = 80.953344 CNY/T
	got := PricePerTBCNY(5.49, "$", 30, 500*gib, rates)
	require.NotNil(t, got)
	assert.Equal(t, "80.953344", *got)

	// Monthly CNY: ¥148 / 2048 GiB * 1024 = 74.000000 CNY/T (works even without rates)
	got = PricePerTBCNY(148, "¥", 30, 2048*gib, nil)
	require.NotNil(t, got)
	assert.Equal(t, "74.000000", *got)

	// Annual USD: ($66.99 / 12) / 1000 GiB * 1024 * 7.2 = 41.158656 CNY/T
	got = PricePerTBCNY(66.99, "USD", 365, 1000*gib, rates)
	require.NotNil(t, got)
	assert.Equal(t, "41.158656", *got)

	// Quarterly EUR: (€30 / 3) / 1024 GiB * 1024 * (7.2 / 0.9) = 80.000000 CNY/T
	got = PricePerTBCNY(30, "€", 90, 1024*gib, rates)
	require.NotNil(t, got)
	assert.Equal(t, "80.000000", *got)

	// Edge cases returning nil
	assert.Nil(t, PricePerTBCNY(10.99, "$", 30, 0, rates))
	assert.Nil(t, PricePerTBCNY(-1, "$", 30, 500*gib, rates))
	assert.Nil(t, PricePerTBCNY(0, "$", 30, 500*gib, rates))
	assert.Nil(t, PricePerTBCNY(50, "$", -1, 500*gib, rates))
	assert.Nil(t, PricePerTBCNY(10, "$", 30, 500*gib, nil))
}

func TestPopulateClientsAndGetServersPricePerTBCNY(t *testing.T) {
	const gib int64 = 1024 * 1024 * 1024
	db := billingTestDB(t)
	now := beijingTime(2026, time.December, 11, 10, 0).UTC()
	saveFX(t, db, now, "7.2", "1.35")

	exp := now.AddDate(0, 1, 0)
	c1 := saveClient(t, db, models.Client{
		UUID: "c-tb-usd", Name: "US Node", Price: 6, Currency: "$",
		BillingCycle: 30, TrafficLimit: 500 * gib, ExpiredAt: &exp,
	})
	c2 := saveClient(t, db, models.Client{
		UUID: "c-tb-cny", Name: "CN Node", Price: 148, Currency: "¥",
		BillingCycle: 30, TrafficLimit: 2048 * gib, ExpiredAt: &exp,
	})
	c3 := saveClient(t, db, models.Client{
		UUID: "c-tb-nolimit", Name: "Unlimited", Price: 10, Currency: "$",
		BillingCycle: 30, TrafficLimit: 0, ExpiredAt: &exp,
	})
	require.NoError(t, EnsureInitialPriceVersions(db, now.AddDate(0, -1, 0)))

	list := []models.Client{c1, c2, c3}
	PopulateClientsPricePerTBCNY(context.Background(), db, list)
	require.NotNil(t, list[0].PricePerTBCNY)
	assert.Equal(t, "88.473600", *list[0].PricePerTBCNY)
	require.NotNil(t, list[1].PricePerTBCNY)
	assert.Equal(t, "74.000000", *list[1].PricePerTBCNY)
	assert.Nil(t, list[2].PricePerTBCNY)

	page, err := GetServers(context.Background(), db, ServerQuery{
		Currency: "USD",
		Now:      now,
	})
	require.NoError(t, err)
	byID := map[string]BillingServerRow{}
	for _, row := range page.Items {
		byID[row.Client] = row
	}
	require.NotNil(t, byID["c-tb-usd"].PricePerTBCNY)
	assert.Equal(t, "88.473600", *byID["c-tb-usd"].PricePerTBCNY)
	require.NotNil(t, byID["c-tb-cny"].PricePerTBCNY)
	assert.Equal(t, "74.000000", *byID["c-tb-cny"].PricePerTBCNY)
	assert.Nil(t, byID["c-tb-nolimit"].PricePerTBCNY)
}
