package billing

import (
	"context"
	"testing"
	"time"

	"github.com/nuomiiiii/lite/database/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetRenewalPlanDefaultNextMonthAndProjection(t *testing.T) {
	db := billingTestDB(t)
	now := beijingTime(2026, time.December, 8, 12, 0).UTC()
	saveFX(t, db, now, "7.2", "1.35")

	expDirectAnnual := beijingTime(2027, time.January, 10, 0, 0).UTC()
	expMonthlyThisMonth := beijingTime(2026, time.December, 20, 8, 0).UTC()
	expQuarterlyThisMonth := beijingTime(2026, time.December, 20, 8, 0).UTC()
	expShortCycle := beijingTime(2027, time.January, 5, 0, 0).UTC()
	expOldAbandoned := beijingTime(2026, time.October, 1, 0, 0).UTC()
	expLongTerm := beijingTime(2226, time.January, 1, 0, 0).UTC()
	expAlreadyDec := beijingTime(2026, time.December, 3, 0, 0).UTC()

	// 1. Annual server expiring directly in Jan 2027 ($10 => ¥72.00)
	saveClient(t, db, models.Client{
		UUID: "c-annual", Name: "US Annual", Region: "🇺🇸", Group: "Prod",
		Price: 10, Currency: "USD", BillingCycle: 365, ExpiredAt: &expDirectAnnual, AutoRenewal: true,
	})
	// 2. Monthly server expiring Dec 20, 2026 -> projected to Jan 20, 2027 (¥50.00)
	saveClient(t, db, models.Client{
		UUID: "c-monthly-proj", Name: "HK Monthly", Region: "🇭🇰", Group: "Edge",
		Price: 50, Currency: "CNY", BillingCycle: 30, ExpiredAt: &expMonthlyThisMonth,
	})
	// 3. Quarterly server expiring Dec 20, 2026 -> next due Mar 20, 2027 (NOT in Jan 2027)
	saveClient(t, db, models.Client{
		UUID: "c-quarterly", Name: "JP Quarterly", Region: "🇯🇵",
		Price: 20, Currency: "USD", BillingCycle: 90, ExpiredAt: &expQuarterlyThisMonth,
	})
	// 4. Short 14-day cycle expiring Jan 5, 2027 -> renews Jan 5 and Jan 19 (2x $5 => ¥72.00)
	saveClient(t, db, models.Client{
		UUID: "c-biweekly", Name: "SG Biweekly", Region: "🇸🇬",
		Price: 5, Currency: "USD", BillingCycle: 14, ExpiredAt: &expShortCycle,
	})
	// 5. Free / one-time / abandoned-expired / long-term -> excluded
	saveClient(t, db, models.Client{
		UUID: "c-free", Name: "Free Box", Price: -1, Currency: "USD", BillingCycle: 30, ExpiredAt: &expDirectAnnual,
	})
	saveClient(t, db, models.Client{
		UUID: "c-onetime", Name: "OneTime Box", Price: 99, Currency: "USD", BillingCycle: -1, ExpiredAt: &expDirectAnnual,
	})
	saveClient(t, db, models.Client{
		UUID: "c-abandoned", Name: "Old Expired", Price: 15, Currency: "USD", BillingCycle: 30, ExpiredAt: &expOldAbandoned,
	})
	saveClient(t, db, models.Client{
		UUID: "c-longterm", Name: "Permanent Box", Price: 15, Currency: "USD", BillingCycle: 30, ExpiredAt: &expLongTerm,
	})
	// 6. Expired earlier this month (Dec 3) -> excluded from Jan 2027, included as overdue in Dec 2026
	saveClient(t, db, models.Client{
		UUID: "c-dec-overdue", Name: "Dec Overdue", Price: 30, Currency: "CNY", BillingCycle: 30, ExpiredAt: &expAlreadyDec,
	})

	require.NoError(t, EnsureInitialPriceVersions(db, now.AddDate(0, -2, 0)))

	// Default month should be next month: 2027-01
	plan, err := GetRenewalPlan(context.Background(), db, RenewalPlanQuery{
		Currency: "CNY",
		Now:      now,
	})
	require.NoError(t, err)
	assert.Equal(t, "2027-01", plan.Month)
	assert.Equal(t, "CNY", plan.Currency)
	assert.Equal(t, 3, plan.ServerCount)
	assert.Equal(t, 4, plan.RenewalCount) // 2 (biweekly) + 1 (annual) + 1 (monthly-proj)
	assert.Equal(t, 0, plan.PendingFXCount)
	// Total: 72 + 72 + 50 = 194.000000 CNY
	assert.Equal(t, "194.000000", plan.TotalAmount)

	// Sorted by due_at ascending: Jan 5 (biweekly), Jan 10 (annual), Jan 20 (monthly-proj)
	require.Len(t, plan.Items, 3)

	assert.Equal(t, "c-biweekly", plan.Items[0].Client)
	assert.Equal(t, 2, plan.Items[0].RenewalCount)
	assert.False(t, plan.Items[0].Projected)
	assert.Equal(t, "36.000000", *plan.Items[0].UnitConvertedAmount)
	assert.Equal(t, "72.000000", *plan.Items[0].TotalConvertedAmount)

	assert.Equal(t, "c-annual", plan.Items[1].Client)
	assert.Equal(t, 1, plan.Items[1].RenewalCount)
	assert.True(t, plan.Items[1].AutoRenewal)
	assert.False(t, plan.Items[1].Projected)
	assert.Equal(t, "72.000000", *plan.Items[1].TotalConvertedAmount)

	assert.Equal(t, "c-monthly-proj", plan.Items[2].Client)
	assert.Equal(t, 1, plan.Items[2].RenewalCount)
	assert.True(t, plan.Items[2].Projected)
	assert.Equal(t, "2027-01-20", plan.Items[2].DueAt.In(BeijingLocation).Format("2006-01-02"))
	assert.Equal(t, "50.000000", *plan.Items[2].TotalConvertedAmount)

	// Querying current month (2026-12) should include Dec overdue, Dec monthly, and Dec quarterly.
	decPlan, err := GetRenewalPlan(context.Background(), db, RenewalPlanQuery{
		Currency: "CNY",
		Month:    "2026-12",
		Now:      now,
	})
	require.NoError(t, err)
	assert.Equal(t, "2026-12", decPlan.Month)
	require.Len(t, decPlan.Items, 3)
	assert.Equal(t, "c-dec-overdue", decPlan.Items[0].Client)
	assert.True(t, decPlan.Items[0].Overdue)
	assert.False(t, decPlan.Items[0].Projected)

	// Invalid month rejected.
	_, err = GetRenewalPlan(context.Background(), db, RenewalPlanQuery{
		Currency: "CNY",
		Month:    "2027/01",
		Now:      now,
	})
	require.Error(t, err)
}

func TestGetRenewalPlanMonthEndClampingPreservesAnchorDay(t *testing.T) {
	db := billingTestDB(t)
	now := beijingTime(2026, time.December, 8, 12, 0).UTC()
	saveFX(t, db, now, "7.0", "1.35")

	exp29 := beijingTime(2026, time.December, 29, 0, 0).UTC()
	exp31 := beijingTime(2026, time.December, 31, 0, 0).UTC()
	saveClient(t, db, models.Client{
		UUID: "c-29", Name: "Day29 Monthly", Price: 6, Currency: "USD", BillingCycle: 30, ExpiredAt: &exp29,
	})
	saveClient(t, db, models.Client{
		UUID: "c-31", Name: "Day31 Monthly", Price: 10, Currency: "USD", BillingCycle: 30, ExpiredAt: &exp31,
	})
	require.NoError(t, EnsureInitialPriceVersions(db, now.AddDate(0, -1, 0)))

	cases := []struct {
		month  string
		want29 string
		want31 string
	}{
		{"2027-01", "2027-01-29", "2027-01-31"},
		{"2027-02", "2027-02-28", "2027-02-28"}, // non-leap Feb clamps 29 & 31 -> Feb 28
		{"2027-03", "2027-03-29", "2027-03-31"}, // anchor day restored in March
		{"2027-04", "2027-04-29", "2027-04-30"}, // 30-day April clamps 31 -> Apr 30
		{"2028-02", "2028-02-29", "2028-02-29"}, // leap-year Feb preserves 29 and clamps 31 -> Feb 29
	}

	for _, tc := range cases {
		plan, err := GetRenewalPlan(context.Background(), db, RenewalPlanQuery{
			Currency: "USD",
			Month:    tc.month,
			Now:      now,
		})
		require.NoError(t, err, tc.month)
		require.Equal(t, 2, plan.ServerCount, "month %s must include both servers", tc.month)
		require.Equal(t, "16.000000", plan.TotalAmount, tc.month)

		gotByClient := map[string]string{}
		for _, item := range plan.Items {
			gotByClient[item.Client] = item.DueAt.In(BeijingLocation).Format("2006-01-02")
		}
		assert.Equal(t, tc.want29, gotByClient["c-29"], "month %s c-29", tc.month)
		assert.Equal(t, tc.want31, gotByClient["c-31"], "month %s c-31", tc.month)
	}
}
