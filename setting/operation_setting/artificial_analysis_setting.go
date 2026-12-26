package operation_setting

import (
	"strings"

	"github.com/QuantumNous/new-api/setting/config"
)

// ArtificialAnalysisSetting configures the Artificial Analysis benchmark
// source. The API key is optional; when it is empty the scheduler and the
// model detail section stay disabled. DailyLimit is capped at 90 requests per
// UTC day by the scheduler.
type ArtificialAnalysisSetting struct {
	ApiKey              string `json:"api_key"`
	SyncIntervalMinutes int    `json:"sync_interval_minutes"`
	DailyLimit          int    `json:"daily_limit"`
}

var artificialAnalysisSetting = ArtificialAnalysisSetting{
	ApiKey:              "",
	SyncIntervalMinutes: 30,
	DailyLimit:          90,
}

func init() {
	config.GlobalConfig.Register("artificial_analysis_setting", &artificialAnalysisSetting)
}

func GetArtificialAnalysisSetting() *ArtificialAnalysisSetting {
	return &artificialAnalysisSetting
}

func (s *ArtificialAnalysisSetting) Configured() bool {
	return s != nil && strings.TrimSpace(s.ApiKey) != ""
}
