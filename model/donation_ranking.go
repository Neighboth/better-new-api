package model

import (
	"github.com/shopspring/decimal"
	"sort"
)

type DonationRank struct {
	UserID    int    `json:"user_id"`
	Name      string `json:"name"`
	AmountUSD string `json:"amount_usd"`
}

// Rank only settled production receipts. Pending invoices and unverified
// external links are never counted as donations.
func GetDonationRanking(start, end int64, limit int) ([]DonationRank, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	query := DB.Model(&PaymentOrder{}).Where("purpose = ? AND environment = ? AND accounted_usd <> ?", PaymentPurposeDonation, "production", "0")
	if start > 0 {
		query = query.Where("updated_at >= ?", start)
	}
	if end > 0 {
		query = query.Where("updated_at <= ?", end)
	}
	rows, err := query.Select("user_id, accounted_usd").Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	totals := map[int]decimal.Decimal{}
	for rows.Next() {
		var userID int
		var amount string
		if err := rows.Scan(&userID, &amount); err != nil {
			return nil, err
		}
		value, err := ParsePaymentDecimal(amount)
		if err != nil || !value.IsPositive() {
			continue
		}
		totals[userID] = totals[userID].Add(value)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	result := make([]DonationRank, 0, len(totals))
	for id, amount := range totals {
		result = append(result, DonationRank{UserID: id, AmountUSD: amount.StringFixed(2)})
	}
	sort.Slice(result, func(i, j int) bool {
		a, _ := decimal.NewFromString(result[i].AmountUSD)
		b, _ := decimal.NewFromString(result[j].AmountUSD)
		if a.Equal(b) {
			return result[i].UserID < result[j].UserID
		}
		return a.GreaterThan(b)
	})
	if len(result) > limit {
		result = result[:limit]
	}
	ids := make([]int, 0, len(result))
	for _, row := range result {
		if row.UserID > 0 {
			ids = append(ids, row.UserID)
		}
	}
	var users []User
	if len(ids) > 0 {
		if err := DB.Unscoped().Select("id,username,display_name").Where("id IN ?", ids).Find(&users).Error; err != nil {
			return nil, err
		}
	}
	names := map[int]string{}
	for _, user := range users {
		name := user.DisplayName
		if name == "" {
			name = user.Username
		}
		names[user.Id] = name
	}
	for i := range result {
		result[i].Name = names[result[i].UserID]
	}
	return result, nil
}
