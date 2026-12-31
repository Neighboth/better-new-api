package model

import (
	"errors"
	"math"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

// NormalizeVideoResolution uses the shorter side for landscape and portrait
// dimensions so both 1920x1080 and 1080x1920 select the same price.
func NormalizeVideoResolution(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "4k" {
		return "2160p"
	}
	if value == "2k" {
		return "1440p"
	}
	parts := strings.Split(value, "x")
	if len(parts) == 2 {
		w, e1 := strconv.Atoi(parts[0])
		h, e2 := strconv.Atoi(parts[1])
		if e1 == nil && e2 == nil && w > 0 && h > 0 {
			return strconv.Itoa(min(w, h)) + "p"
		}
	}
	return value
}

func validateVideoSecondPrices(prices map[string]float64) error {
	if len(prices) > 5 {
		return errors.New("too many video resolution prices")
	}
	for resolution, price := range prices {
		if resolution != "480p" && resolution != "720p" && resolution != "1080p" && resolution != "1440p" && resolution != "2160p" {
			return errors.New("unsupported video price resolution")
		}
		if math.IsNaN(price) || math.IsInf(price, 0) || price < 0 || price > 1000 {
			return errors.New("invalid video per-second price")
		}
	}
	return nil
}

func GetVideoSecondPrices(name string) (map[string]float64, error) {
	if DB == nil {
		return nil, nil
	}
	var row Model
	err := DB.Select("video_second_prices").Where("model_name = ?", name).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return row.VideoSecondPrices, validateVideoSecondPrices(row.VideoSecondPrices)
}
