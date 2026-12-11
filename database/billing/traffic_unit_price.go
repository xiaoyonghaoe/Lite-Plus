package billing

import (
	"context"
	"math/big"

	"github.com/nuomiiiii/lite/database/models"
	"gorm.io/gorm"
)

const bytesPerTiB int64 = 1024 * 1024 * 1024 * 1024 // 1024 GiB = 1 TiB

// PricePerTBCNY computes the monthly cost per 1 TiB (1024 GiB) of traffic in CNY.
// Formula: (monthlyPriceInCNY / trafficLimitGiB) * 1024
//        = (priceInCNY / billingCycleMonths) * 1024^4 / trafficLimitBytes
// Returns nil when price <= 0, billingCycleDays < 0 (one-time), trafficLimitBytes <= 0,
// currency is invalid, or CNY FX rate is unavailable.
func PricePerTBCNY(price float64, currency string, billingCycleDays int, trafficLimitBytes int64, rates map[string]string) *string {
	if price <= 0 || billingCycleDays < 0 || trafficLimitBytes <= 0 {
		return nil
	}
	priceMicros, err := MicrosFromFloat(price)
	if err != nil || priceMicros <= 0 {
		return nil
	}
	return PricePerTBCNYFromMicros(priceMicros, currency, billingCycleDays, trafficLimitBytes, rates)
}

func PricePerTBCNYFromMicros(priceMicros int64, currency string, billingCycleDays int, trafficLimitBytes int64, rates map[string]string) *string {
	if priceMicros <= 0 || billingCycleDays < 0 || trafficLimitBytes <= 0 {
		return nil
	}
	canonical, valid := NormalizeCurrency(currency)
	if !valid {
		return nil
	}
	months := int64(1)
	if billingCycleDays > 0 {
		months = int64(billingCycleMonths(billingCycleDays))
	}
	num := new(big.Int).Mul(big.NewInt(priceMicros), big.NewInt(bytesPerTiB))
	den := new(big.Int).Mul(big.NewInt(months), big.NewInt(trafficLimitBytes))
	if den.Sign() <= 0 {
		return nil
	}
	rat := new(big.Rat).SetFrac(num, den)
	if canonical != "CNY" {
		if len(rates) == 0 {
			return nil
		}
		fromRate, ok := new(big.Rat).SetString(rates[canonical])
		if !ok || fromRate.Sign() <= 0 {
			return nil
		}
		cnyRate, ok := new(big.Rat).SetString(rates["CNY"])
		if !ok || cnyRate.Sign() <= 0 {
			return nil
		}
		rat.Mul(rat, cnyRate)
		rat.Quo(rat, fromRate)
	}
	micros, err := roundRatToInt64(rat)
	if err != nil || micros <= 0 {
		return nil
	}
	formatted := FormatAmountMicros(micros)
	return &formatted
}

// PopulateClientsPricePerTBCNY populates the transient PricePerTBCNY field on clients
// using the latest FX snapshot stored in the database.
func PopulateClientsPricePerTBCNY(ctx context.Context, db *gorm.DB, clients []models.Client) {
	if db == nil || len(clients) == 0 {
		return
	}
	_, rates, err := LatestFXSnapshot(db.WithContext(ctx))
	if err != nil && err != gorm.ErrRecordNotFound {
		return
	}
	for i := range clients {
		limit := clients[i].TrafficLimit
		if limit <= 0 && clients[i].EffectiveTrafficLimit > 0 {
			limit = clients[i].EffectiveTrafficLimit
		}
		clients[i].PricePerTBCNY = PricePerTBCNY(
			clients[i].Price,
			clients[i].Currency,
			clients[i].BillingCycle,
			limit,
			rates,
		)
	}
}
