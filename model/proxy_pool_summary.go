package model

// ProxyPoolSummary is computed inside the database. Public source inventories
// can contain hundreds of thousands of rows and must never become a dashboard
// JSON array merely to calculate three counters.
type ProxyPoolSummary struct {
	Total        int64 `json:"total"`
	Enabled      int64 `json:"enabled"`
	AssignedKeys int64 `json:"assigned_keys"`
}

func GetProxyPoolSummary() (ProxyPoolSummary, error) {
	var result ProxyPoolSummary
	if DB == nil {
		return result, nil
	}
	if err := DB.Model(&ProxyPoolProxy{}).Select("COUNT(*) AS total, COALESCE(SUM(CASE WHEN enabled = ? THEN 1 ELSE 0 END), 0) AS enabled", true).Scan(&result).Error; err != nil {
		return result, err
	}
	err := DB.Model(&ProxyPoolAssignment{}).Count(&result.AssignedKeys).Error
	return result, err
}

func ListHealthyProxyPoolCandidates(notBefore int64) ([]ProxyPoolProxy, error) {
	rows := []ProxyPoolProxy{}
	if DB == nil {
		return rows, nil
	}
	err := DB.Where("enabled = ? AND auto_disabled = ? AND last_test_status = ? AND last_tested_at >= ?", true, false, "ok", notBefore).
		Order("latency_ms ASC, id ASC").Limit(4096).Find(&rows).Error
	return rows, err
}
