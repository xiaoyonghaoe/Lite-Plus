package billing

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/nuomiiiii/lite/database/models"
	"github.com/nuomiiiii/lite/pkg/expiry"
	"gorm.io/gorm"
)

type RenewalPlanQuery struct {
	Currency string
	Month    string
	Now      time.Time
}

type RenewalPlanItem struct {
	Client                string      `json:"client"`
	Name                  string      `json:"name"`
	Region                string      `json:"region"`
	Group                 string      `json:"group"`
	OriginalAmount        string      `json:"original_amount"`
	OriginalCurrency      string      `json:"original_currency"`
	CurrencyValid         bool        `json:"currency_valid"`
	BillingCycleDays      int         `json:"billing_cycle_days"`
	AutoRenewal           bool        `json:"auto_renewal"`
	CurrentExpiredAt      time.Time   `json:"current_expired_at"`
	ExpiryTimezone        string      `json:"expiry_timezone"`
	DueAt                 time.Time   `json:"due_at"`
	DueDates              []time.Time `json:"due_dates"`
	RenewalCount          int         `json:"renewal_count"`
	Projected             bool        `json:"projected"`
	Overdue               bool        `json:"overdue"`
	UnitConvertedAmount   *string     `json:"unit_converted_amount"`
	TotalConvertedAmount  *string     `json:"total_converted_amount"`
	PendingFX             bool        `json:"pending_fx"`
}

type RenewalPlan struct {
	Currency       string            `json:"currency"`
	Month          string            `json:"month"`
	Timezone       string            `json:"timezone"`
	FX             FXState           `json:"fx"`
	TotalAmount    string            `json:"total_amount"`
	ServerCount    int               `json:"server_count"`
	RenewalCount   int               `json:"renewal_count"`
	PendingFXCount int               `json:"pending_fx_count"`
	Items          []RenewalPlanItem `json:"items"`
}

// GetRenewalPlan calculates all recurring servers requiring renewal in the target
// calendar month (defaulting to next month in Beijing time). Active servers expiring
// before the target month (e.g. a monthly server expiring later this month) are
// projected forward using expiry.Advance so next month's renewal bill is accurate.
func GetRenewalPlan(ctx context.Context, db *gorm.DB, query RenewalPlanQuery) (RenewalPlan, error) {
	now := normalizedNow(query.Now)
	currency, err := requireDisplayCurrency(query.Currency)
	if err != nil {
		return RenewalPlan{}, err
	}
	if err := BackfillPriceVersionFX(db.WithContext(ctx)); err != nil {
		return RenewalPlan{}, err
	}

	monthStart, monthEnd, monthKey, err := resolveRenewalMonthWindow(query.Month, now)
	if err != nil {
		return RenewalPlan{}, err
	}

	latestSnapshot, latestRates, latestErr := LatestFXSnapshot(db.WithContext(ctx))
	if latestErr != nil && latestErr != gorm.ErrRecordNotFound {
		return RenewalPlan{}, latestErr
	}

	var versions []models.BillingPriceVersion
	if err := db.WithContext(ctx).Where("effective_to IS NULL").Find(&versions).Error; err != nil {
		return RenewalPlan{}, err
	}
	var clients []models.Client
	if err := db.WithContext(ctx).
		Select("uuid", "name", "region", "region_override", "group", "auto_renewal", "weight", "created_at", "expiry_timezone").
		Find(&clients).Error; err != nil {
		return RenewalPlan{}, err
	}
	clientByID := make(map[string]models.Client, len(clients))
	for _, client := range clients {
		clientByID[client.UUID] = client
	}

	lockedRates, snapErr := loadVersionFXSnapshots(ctx, db, versions)
	if snapErr != nil {
		return RenewalPlan{}, snapErr
	}

	result := RenewalPlan{
		Currency: currency,
		Month:    monthKey,
		Timezone: BeijingLocation.String(),
		FX:       FXStatus(latestSnapshot, now),
		Items:    []RenewalPlanItem{},
	}

	var totalMicros int64
	for _, version := range versions {
		client, ok := clientByID[version.Client]
		if !ok {
			continue
		}
		if version.PriceMicros <= 0 || version.BillingCycleDays <= 0 {
			continue
		}
		if version.ExpiredAt == nil || expiry.IsLongTerm(version.ExpiredAt) {
			continue
		}

		zone := strings.TrimSpace(client.ExpiryTimezone)
		if zone == "" {
			zone = expiry.DefaultTimezone
		}
		dueDates, projected, overdue := renewalDatesInMonth(version.ExpiredAt.UTC(), zone, version.BillingCycleDays, now, monthStart, monthEnd)
		if len(dueDates) == 0 {
			continue
		}

		count := len(dueDates)
		item := RenewalPlanItem{
			Client:           version.Client,
			Name:             client.Name,
			Region:           billingDisplayRegion(client),
			Group:            client.Group,
			OriginalAmount:   FormatAmountMicros(version.PriceMicros),
			OriginalCurrency: version.Currency,
			CurrencyValid:    version.CurrencyValid,
			BillingCycleDays: version.BillingCycleDays,
			AutoRenewal:      client.AutoRenewal,
			CurrentExpiredAt: version.ExpiredAt.UTC(),
			ExpiryTimezone:   zone,
			DueAt:            dueDates[0],
			DueDates:         dueDates,
			RenewalCount:     count,
			Projected:        projected,
			Overdue:          overdue,
		}

		if version.CurrencyValid {
			unitMicros, unitOK := convertRenewalMicros(version.PriceMicros, version, currency, latestRates, lockedRates)
			totalNative := version.PriceMicros * int64(count)
			rowTotalMicros, totalOK := convertRenewalMicros(totalNative, version, currency, latestRates, lockedRates)
			if unitOK && totalOK {
				unitStr := FormatAmountMicros(unitMicros)
				totalStr := FormatAmountMicros(rowTotalMicros)
				item.UnitConvertedAmount = &unitStr
				item.TotalConvertedAmount = &totalStr
				totalMicros += rowTotalMicros
			} else {
				item.PendingFX = true
				result.PendingFXCount++
			}
		} else {
			item.PendingFX = true
			result.PendingFXCount++
		}

		result.Items = append(result.Items, item)
		result.RenewalCount += count
	}

	sort.SliceStable(result.Items, func(i, j int) bool {
		if !result.Items[i].DueAt.Equal(result.Items[j].DueAt) {
			return result.Items[i].DueAt.Before(result.Items[j].DueAt)
		}
		if result.Items[i].Name != result.Items[j].Name {
			return result.Items[i].Name < result.Items[j].Name
		}
		return result.Items[i].Client < result.Items[j].Client
	})

	result.ServerCount = len(result.Items)
	result.TotalAmount = FormatAmountMicros(totalMicros)
	return result, nil
}

func resolveRenewalMonthWindow(rawMonth string, now time.Time) (start, end time.Time, key string, err error) {
	trimmed := strings.TrimSpace(rawMonth)
	if trimmed == "" {
		local := BeijingDay(now)
		start = time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, BeijingLocation).AddDate(0, 1, 0)
		return start, start.AddDate(0, 1, 0), start.Format("2006-01"), nil
	}
	parsed, parseErr := time.ParseInLocation("2006-01", trimmed, BeijingLocation)
	if parseErr != nil {
		return time.Time{}, time.Time{}, "", invalidInputf("month must be YYYY-MM")
	}
	start = time.Date(parsed.Year(), parsed.Month(), 1, 0, 0, 0, 0, BeijingLocation)
	return start, start.AddDate(0, 1, 0), start.Format("2006-01"), nil
}

func renewalDatesInMonth(expiredAt time.Time, timezone string, cycleDays int, now, monthStart, monthEnd time.Time) (dates []time.Time, projected bool, overdue bool) {
	if cycleDays <= 0 || !monthStart.Before(monthEnd) {
		return nil, false, false
	}
	anchor := expiredAt.UTC()
	cur := anchor
	if !cur.Before(monthEnd) {
		return nil, false, false
	}

	step := 0
	if cur.Before(monthStart) {
		// Already expired prior to both today and the target month: do not invent
		// projected renewals for abandoned/unrenewed servers.
		if cur.Before(now) {
			return nil, false, false
		}
		// Active server expiring before the target month (e.g. a monthly server
		// expiring later this month): project renewals forward into the target month.
		projected = true
		const maxAdvance = 240
		for step < maxAdvance && cur.Before(monthStart) {
			step++
			next, err := advanceRenewalFromAnchor(anchor, step, timezone, cycleDays)
			if err != nil || !next.After(cur) {
				return nil, false, false
			}
			cur = next
		}
		if cur.Before(monthStart) || !cur.Before(monthEnd) {
			return nil, false, false
		}
	} else {
		overdue = cur.Before(now)
	}

	const maxInMonth = 31
	for i := 0; i < maxInMonth && !cur.Before(monthStart) && cur.Before(monthEnd); i++ {
		dates = append(dates, cur)
		step++
		next, err := advanceRenewalFromAnchor(anchor, step, timezone, cycleDays)
		if err != nil || !next.After(cur) {
			break
		}
		cur = next
	}
	return dates, projected, overdue
}

func calendarCycleMonths(cycleDays int) int {
	switch {
	case cycleDays >= 27 && cycleDays <= 32:
		return 1
	case cycleDays >= 87 && cycleDays <= 95:
		return 3
	case cycleDays >= 175 && cycleDays <= 185:
		return 6
	case cycleDays >= 360 && cycleDays <= 370:
		return 12
	case cycleDays >= 720 && cycleDays <= 750:
		return 24
	case cycleDays >= 1080 && cycleDays <= 1150:
		return 36
	case cycleDays >= 1800 && cycleDays <= 1850:
		return 60
	default:
		return 0
	}
}

// advanceRenewalFromAnchor advances anchor by `step` billing cycles while keeping
// the original anchor day-of-month and clamping to the target month's last day
// (e.g. Dec 29 -> Jan 29 -> Feb 28 -> Mar 29, instead of overflowing into Mar 1).
func advanceRenewalFromAnchor(anchor time.Time, step int, timezone string, cycleDays int) (time.Time, error) {
	if step <= 0 {
		return anchor.UTC(), nil
	}
	zone, err := expiry.NormalizeTimezone(timezone)
	if err != nil {
		zone = expiry.DefaultTimezone
	}
	loc := expiry.Location(zone)
	local := anchor.In(loc)
	year, month, day := local.Date()

	if stepMonths := calendarCycleMonths(cycleDays); stepMonths > 0 {
		totalMonths := year*12 + int(month) - 1 + step*stepMonths
		targetYear := totalMonths / 12
		targetMonth := time.Month(totalMonths%12 + 1)
		lastDay := time.Date(targetYear, targetMonth+1, 0, 0, 0, 0, 0, time.UTC).Day()
		targetDay := day
		if targetDay > lastDay {
			targetDay = lastDay
		}
		return expiry.KeepClockOnDate(anchor, zone, targetYear, targetMonth, targetDay)
	}

	target := time.Date(year, month, day, 12, 0, 0, 0, loc).AddDate(0, 0, step*cycleDays)
	ty, tm, td := target.Date()
	return expiry.KeepClockOnDate(anchor, zone, ty, tm, td)
}

func convertRenewalMicros(nativeAmount int64, version models.BillingPriceVersion, to string, latestRates map[string]string, lockedRates map[uint64]map[string]string) (int64, bool) {
	if version.Currency == to {
		return nativeAmount, true
	}
	if nativeAmount == 0 {
		return 0, true
	}
	if len(latestRates) > 0 {
		if converted, err := ConvertMicros(nativeAmount, version.Currency, to, latestRates); err == nil {
			return converted, true
		}
	}
	return convertLockedMicros(nativeAmount, version, to, lockedRates)
}
