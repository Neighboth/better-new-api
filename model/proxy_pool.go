package model

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"

	"gorm.io/gorm"
)

// ProxyPoolProxy is an admin-registered outbound proxy that can be bound to
// individual keys of a multi-key channel. The relay resolves the proxy per
// request through service.AcquireRelayProxy.
type ProxyPoolProxy struct {
	Id             int    `json:"id" gorm:"primaryKey;autoIncrement;index:idx_proxy_pool_source_id,priority:2"`
	Name           string `json:"name" gorm:"type:varchar(191);not null;default:''"`
	URL            string `json:"url" gorm:"type:text;not null"`
	ProxyType      string `json:"proxy_type" gorm:"type:varchar(32);default:'standard'"`
	ProxyProtocol  string `json:"proxy_protocol" gorm:"type:varchar(16);not null;default:''"`
	SourceName     string `json:"source_name,omitempty" gorm:"type:varchar(191);not null;default:'';index:idx_proxy_pool_source_id,priority:1"`
	SourceSeenAt   int64  `json:"source_seen_at,omitempty" gorm:"not null;default:0"`
	SourceSweep    string `json:"-" gorm:"type:varchar(64);not null;default:''"`
	Enabled        bool   `json:"enabled" gorm:"not null;index:idx_proxy_pool_health,priority:1"`
	AutoDisabled   bool   `json:"auto_disabled" gorm:"not null;default:false;index:idx_proxy_pool_health,priority:2"`
	LastTestStatus string `json:"last_test_status" gorm:"type:varchar(32);default:'';index:idx_proxy_pool_health,priority:3"`
	LastTestError  string `json:"last_test_error" gorm:"type:text"`
	LastTestedAt   int64  `json:"last_tested_at" gorm:"not null;default:0;index:idx_proxy_pool_health,priority:4"`
	LatencyMs      int64  `json:"latency_ms" gorm:"default:0"`
	EgressIP       string `json:"egress_ip" gorm:"type:varchar(64);default:''"`
	CountryCode    string `json:"country_code" gorm:"type:varchar(8);default:''"`
	CountryName    string `json:"country_name" gorm:"type:varchar(64);default:''"`
	City           string `json:"city" gorm:"type:varchar(64);default:''"`
	ISP            string `json:"isp" gorm:"type:varchar(128);default:''"`
	AssignedKeys   int    `json:"assigned_keys" gorm:"-"`
	IsBackup       bool   `json:"is_backup" gorm:"-"`
	CreatedAt      int64  `json:"created_at"`
	UpdatedAt      int64  `json:"updated_at"`
}

// ProxyPoolDailyUsage tracks daily traffic and request counts through a proxy.
type ProxyPoolDailyUsage struct {
	Id        int    `json:"id" gorm:"primaryKey;autoIncrement"`
	ProxyId   int    `json:"proxy_id" gorm:"not null;index;uniqueIndex:idx_proxy_date"`
	Date      string `json:"date" gorm:"type:varchar(10);not null;uniqueIndex:idx_proxy_date"` // YYYY-MM-DD
	Bytes     int64  `json:"bytes" gorm:"not null;default:0"`
	Requests  int64  `json:"requests" gorm:"not null;default:0"`
	UpdatedAt int64  `json:"updated_at"`
}

type ProxyDailyMBPoint struct {
	Date     string  `json:"date"`
	MB       float64 `json:"mb"`
	Requests int64   `json:"requests"`
}

// ProxyPoolAssignment binds one key (by index) of one multi-key channel to a
// proxy from the pool. The unique composite index guarantees one proxy per key.
type ProxyPoolAssignment struct {
	Id        int   `json:"id" gorm:"primaryKey;autoIncrement"`
	ChannelId int   `json:"channel_id" gorm:"not null;uniqueIndex:idx_proxy_pool_assignment_key"`
	KeyIndex  int   `json:"key_index" gorm:"not null;uniqueIndex:idx_proxy_pool_assignment_key"`
	ProxyId   int   `json:"proxy_id" gorm:"not null;index"`
	CreatedAt int64 `json:"created_at"`
	UpdatedAt int64 `json:"updated_at"`
}

// ProxyPoolChannelPsiphon tracks whether an OpenCode channel is bound to a
// managed psiphon-tunnel-core proxy instead of standard proxy-pool proxies.
type ProxyPoolChannelPsiphon struct {
	Id        int    `json:"id" gorm:"primaryKey;autoIncrement"`
	ChannelId int    `json:"channel_id" gorm:"not null;uniqueIndex"`
	Enabled   bool   `json:"enabled" gorm:"not null"`
	Region    string `json:"region" gorm:"type:varchar(16);default:''"`
	EgressIP  string `json:"egress_ip" gorm:"type:varchar(64);default:''"`
	Status    string `json:"status" gorm:"type:varchar(32);default:'stopped'"`
	LastError string `json:"last_error" gorm:"type:text"`
	UpdatedAt int64  `json:"updated_at"`
}

func GetChannelPsiphon(channelID int) (*ProxyPoolChannelPsiphon, error) {
	if DB == nil || channelID <= 0 {
		return nil, nil
	}
	var rec ProxyPoolChannelPsiphon
	if err := DB.Where("channel_id = ?", channelID).First(&rec).Error; err != nil {
		return nil, err
	}
	return &rec, nil
}

func IsChannelPsiphonEnabled(channelID int) bool {
	rec, err := GetChannelPsiphon(channelID)
	return err == nil && rec != nil && rec.Enabled
}

func SetChannelPsiphon(channelID int, enabled bool, region, status, egressIP, lastErr string) error {
	if DB == nil || channelID <= 0 {
		return nil
	}
	now := time.Now().Unix()
	var existing ProxyPoolChannelPsiphon
	err := DB.Where("channel_id = ?", channelID).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		rec := ProxyPoolChannelPsiphon{
			ChannelId: channelID,
			Enabled:   enabled,
			Region:    region,
			EgressIP:  egressIP,
			Status:    status,
			LastError: lastErr,
			UpdatedAt: now,
		}
		return DB.Create(&rec).Error
	}
	if err != nil {
		return err
	}
	existing.Enabled = enabled
	existing.Region = region
	existing.EgressIP = egressIP
	existing.Status = status
	existing.LastError = lastErr
	existing.UpdatedAt = now
	// Updates never recreates a record removed during this status write.
	return DB.Model(&ProxyPoolChannelPsiphon{}).Where("id = ?", existing.Id).
		Select("enabled", "region", "egress_ip", "status", "last_error", "updated_at").Updates(&existing).Error
}

func DeleteChannelPsiphon(channelID int) error {
	if DB == nil || channelID <= 0 {
		return nil
	}
	return DB.Where("channel_id = ?", channelID).Delete(&ProxyPoolChannelPsiphon{}).Error
}

type ProxyPoolListResult struct {
	Items        []ProxyPoolProxy `json:"items"`
	Total        int64            `json:"total"`
	Page         int              `json:"page"`
	PageSize     int              `json:"page_size"`
	TotalPages   int              `json:"total_pages"`
	EnabledCount int64            `json:"enabled_count"`
}

func ListProxyPoolProxiesPaged(page, pageSize int, keyword string, status string) (*ProxyPoolListResult, error) {
	if DB == nil {
		return &ProxyPoolListResult{Items: []ProxyPoolProxy{}, Total: 0, Page: page, PageSize: pageSize}, nil
	}
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}

	// The proxy admin table lists operator-managed proxies only. Public
	// inventory rows (source_name <> '') are exposed separately through the
	// Proxy Lists observation view and must not drown out manual proxies.
	query := DB.Model(&ProxyPoolProxy{}).Where("source_name = ?", "")
	if keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("name LIKE ? OR url LIKE ? OR egress_ip LIKE ?", like, like, like)
	}
	if status == "enabled" {
		query = query.Where("enabled = ?", true)
	} else if status == "disabled" {
		query = query.Where("enabled = ?", false)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, err
	}

	var enabledCount int64
	_ = DB.Model(&ProxyPoolProxy{}).Where("source_name = ? AND enabled = ?", "", true).Count(&enabledCount).Error

	offset := (page - 1) * pageSize
	var proxies []ProxyPoolProxy
	err := query.Order("id ASC").Limit(pageSize).Offset(offset).Find(&proxies).Error
	if err != nil {
		return nil, err
	}

	if len(proxies) > 0 {
		ids := make([]int, len(proxies))
		for i, p := range proxies {
			ids[i] = p.Id
		}
		var counts []struct {
			ProxyId int
			Count   int
		}
		_ = DB.Model(&ProxyPoolAssignment{}).
			Select("proxy_id, count(*) as count").
			Where("proxy_id IN ?", ids).
			Group("proxy_id").
			Scan(&counts).Error

		countMap := make(map[int]int, len(counts))
		for _, c := range counts {
			countMap[c.ProxyId] = c.Count
		}
		for i := range proxies {
			proxies[i].AssignedKeys = countMap[proxies[i].Id]
			if proxies[i].Enabled && proxies[i].AssignedKeys == 0 {
				proxies[i].IsBackup = true
			}
		}
	}

	totalPages := int(total) / pageSize
	if int(total)%pageSize != 0 {
		totalPages++
	}

	return &ProxyPoolListResult{
		Items:        proxies,
		Total:        total,
		Page:         page,
		PageSize:     pageSize,
		TotalPages:   totalPages,
		EnabledCount: enabledCount,
	}, nil
}

var proxyImportMu sync.Mutex

func BatchCreateProxyPoolProxies(proxies []ProxyPoolProxy) (int, error) {
	_, added, err := ImportProxySourceBatch(context.Background(), "", proxies)
	return added, err
}

// ImportProxySourceBatch uses a persistent sweep marker for bounded-memory
// cross-source deduplication. Empty sweep retains the manual import contract.
func ImportProxySourceBatch(ctx context.Context, sweep string, proxies []ProxyPoolProxy) (int, int, error) {
	if DB == nil || len(proxies) == 0 {
		return 0, 0, nil
	}
	if len(proxies) > 500 {
		return 0, 0, errors.New("proxy import batch limit exceeded")
	}
	proxyImportMu.Lock()
	defer proxyImportMu.Unlock()
	tx := DB.WithContext(ctx).Begin()
	if tx.Error != nil {
		return 0, 0, tx.Error
	}
	defer tx.Rollback()
	urls := make([]string, 0, len(proxies))
	for _, p := range proxies {
		urls = append(urls, p.URL)
	}
	var existing []ProxyPoolProxy
	if err := tx.Select("id", "url", "source_sweep").Where("url IN ?", urls).Find(&existing).Error; err != nil {
		return 0, 0, err
	}
	seen := make(map[string]bool, len(urls))
	existingIDs := make(map[string][]int, len(urls))
	counted := make(map[string]bool, len(urls))
	for _, p := range existing {
		seen[p.URL] = true
		existingIDs[p.URL] = append(existingIDs[p.URL], p.Id)
		counted[p.URL] = sweep != "" && p.SourceSweep == sweep
	}
	now := common.GetTimestamp()
	// Re-observation updates provenance only. Never re-enable a manually
	// disabled endpoint or overwrite its health/name/assignments on refresh.
	candidates := 0
	fresh := make([]ProxyPoolProxy, 0, len(proxies))
	for _, p := range proxies {
		if counted[p.URL] {
			continue
		}
		counted[p.URL] = true
		candidates++
		if seen[p.URL] && p.SourceName != "" {
			updates := map[string]any{
				"source_name": p.SourceName, "source_seen_at": now, "source_sweep": sweep,
			}
			if p.ProxyProtocol != "" {
				updates["proxy_protocol"] = p.ProxyProtocol
			}
			if err := tx.Model(&ProxyPoolProxy{}).Where("id IN ?", existingIDs[p.URL]).Updates(updates).Error; err != nil {
				return 0, 0, err
			}
		}
		if seen[p.URL] {
			continue
		}
		seen[p.URL] = true
		p.SourceSweep = sweep
		p.CreatedAt, p.UpdatedAt = now, now
		if p.SourceName != "" {
			p.SourceSeenAt = now
		}
		fresh = append(fresh, p)
	}
	if len(fresh) > 0 {
		if err := tx.CreateInBatches(fresh, 50).Error; err != nil {
			return 0, 0, err
		}
	}
	if err := tx.Commit().Error; err != nil {
		return 0, 0, err
	}
	return candidates, len(fresh), nil
}

// PublicProxyHealthBatch bounds memory while the service filters live cooldowns
// and paginates observations. Keyset iteration avoids loading the whole pool.
// PublicProxyHealthPage returns one SQL page of public inventory proxies whose
// last egress check is fresh. Pushing the filter and pagination into the query
// keeps the proxy-list popup fast even when the inventory has tens of thousands
// of rows.
func PublicProxyHealthPage(notBefore int64, limit, offset int) ([]ProxyPoolProxy, int64, error) {
	if DB == nil {
		return []ProxyPoolProxy{}, 0, nil
	}
	if limit <= 0 || limit > 2000 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	base := func() *gorm.DB {
		return DB.Model(&ProxyPoolProxy{}).Where(
			"source_name <> ? AND enabled = ? AND auto_disabled = ? AND last_test_status = ? AND last_tested_at >= ?",
			"", true, false, "ok", notBefore,
		)
	}
	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []ProxyPoolProxy{}
	if err := base().Order("last_tested_at DESC, id ASC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

func PublicProxyHealthBatch(afterID int, notBefore int64) ([]ProxyPoolProxy, error) {
	rows := []ProxyPoolProxy{}
	if DB == nil {
		return rows, nil
	}
	limit := 1024
	err := DB.Where("id > ? AND source_name <> ? AND enabled = ? AND auto_disabled = ? AND last_test_status = ? AND last_tested_at >= ?",
		afterID, "", true, false, "ok", notBefore).Order("id ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

// ListProxyPoolProxiesByIDs returns the proxies with the given ids, ordered
// by id. Unknown ids are simply absent from the result.
func ListProxyPoolProxiesByIDs(ids []int) ([]ProxyPoolProxy, error) {
	if DB == nil {
		return []ProxyPoolProxy{}, nil
	}
	if len(ids) == 0 {
		return []ProxyPoolProxy{}, nil
	}
	var proxies []ProxyPoolProxy
	err := DB.Where("id IN (?)", ids).Order("id ASC").Find(&proxies).Error
	if err != nil {
		return nil, err
	}
	return proxies, nil
}

func ListProxyPoolProxies() ([]ProxyPoolProxy, error) {
	if DB == nil {
		return []ProxyPoolProxy{}, nil
	}
	var proxies []ProxyPoolProxy
	// Legacy non-paged callers expose only bounded operator inventory.
	err := DB.Where("source_name = ?", "").Order("id ASC").Limit(1000).Find(&proxies).Error
	if err != nil {
		return nil, err
	}
	var counts []struct {
		ProxyId int
		Count   int
	}
	_ = DB.Model(&ProxyPoolAssignment{}).
		Select("proxy_id, count(*) as count").
		Group("proxy_id").
		Scan(&counts).Error
	countMap := make(map[int]int, len(counts))
	for _, c := range counts {
		countMap[c.ProxyId] = c.Count
	}
	for i := range proxies {
		proxies[i].AssignedKeys = countMap[proxies[i].Id]
		if proxies[i].Enabled && proxies[i].AssignedKeys == 0 {
			proxies[i].IsBackup = true
		}
	}
	return proxies, nil
}

// ProxyChannelAssignmentDetail is one row of the channel detail view: the
// bound proxy joined with its health state.
type ProxyChannelAssignmentDetail struct {
	KeyIndex       int    `json:"key_index"`
	ProxyID        int    `json:"proxy_id"`
	ProxyName      string `json:"proxy_name"`
	ProxyURL       string `json:"proxy_url"`
	ProxyEnabled   bool   `json:"proxy_enabled"`
	EgressIP       string `json:"egress_ip"`
	LatencyMs      int64  `json:"latency_ms"`
	LastTestStatus string `json:"last_test_status"`
	LastTestError  string `json:"last_test_error"`
	LastTestedAt   int64  `json:"last_tested_at"`
	CountryCode    string `json:"country_code"`
	CountryName    string `json:"country_name"`
}

// ListProxyPoolChannelAssignmentsDetail returns one page of the joined rows
// for the channel detail popup. Proxies can number in the tens of thousands
// for a single channel, so the endpoint paginates.
func ListProxyPoolChannelAssignmentsDetail(channelID int, limit int, offset int) ([]ProxyChannelAssignmentDetail, error) {
	out := []ProxyChannelAssignmentDetail{}
	if DB == nil {
		return out, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	err := DB.Table("proxy_pool_assignments as a").
		Select("a.key_index, p.id as proxy_id, p.name as proxy_name, p.url as proxy_url, p.enabled as proxy_enabled, p.egress_ip, p.latency_ms, p.last_test_status, p.last_test_error, p.last_tested_at, p.country_code, p.country_name").
		Joins("join proxy_pool_proxies as p on p.id = a.proxy_id").
		Where("a.channel_id = ?", channelID).
		Order("a.key_index ASC").
		Limit(limit).
		Offset(offset).
		Scan(&out).Error
	return out, err
}

// CountProxyPoolChannelAssignments returns the number of assignments bound to
// the channel (used to paginate the channel detail popup).
func CountProxyPoolChannelAssignments(channelID int) (int64, error) {
	if DB == nil {
		return 0, nil
	}
	var count int64
	err := DB.Table("proxy_pool_assignments").Where("channel_id = ?", channelID).Count(&count).Error
	return count, err
}

// ListProxyPoolAssignmentsForChannel returns the raw assignments of one
// channel (used by rebalance/assign flows).
func ListProxyPoolAssignmentsForChannel(channelID int) ([]ProxyPoolAssignment, error) {
	out := []ProxyPoolAssignment{}
	if DB == nil {
		return out, nil
	}
	err := DB.Where("channel_id = ?", channelID).Order("key_index ASC").Find(&out).Error
	return out, err
}

// ListProxyPoolProxiesForAutoTest returns the N proxies with the stalest test
// results, so each sweep covers a rotating slice of the pool instead of
// hammering every entry on every run (important with tens of thousands).
func ListProxyPoolProxiesForAutoTest(limit int) ([]ProxyPoolProxy, error) {
	if DB == nil {
		return []ProxyPoolProxy{}, nil
	}
	if limit <= 0 || limit > 64 {
		limit = 64
	}
	var proxies []ProxyPoolProxy
	err := DB.Where("enabled = ? OR auto_disabled = ?", true, true).Order("last_tested_at ASC, id ASC").Limit(limit).Find(&proxies).Error
	return proxies, err
}

// ProxyAutoTestBatch walks the due queue by keyset. Cooldown rows at the head
// must not hide later candidates, and database reads share the cycle deadline.
func ProxyAutoTestBatch(ctx context.Context, dueAt, afterTestedAt int64, afterID int) ([]ProxyPoolProxy, error) {
	rows := []ProxyPoolProxy{}
	if DB == nil {
		return rows, nil
	}
	err := DB.WithContext(ctx).Where("(enabled = ? OR auto_disabled = ?) AND last_tested_at <= ?", true, true, dueAt).
		Where("last_tested_at > ? OR (last_tested_at = ? AND id > ?)", afterTestedAt, afterTestedAt, afterID).
		Order("CASE WHEN source_name = '' THEN 0 ELSE 1 END ASC, last_tested_at ASC, id ASC").Limit(256).Find(&rows).Error
	return rows, err
}

func UnassignProxyPoolProxy(id int) error {
	return DB.Where("proxy_id = ?", id).Delete(&ProxyPoolAssignment{}).Error
}

func RecordProxyPoolUsage(proxyId int, bytes int64) {
	if DB == nil || proxyId <= 0 || bytes <= 0 {
		return
	}
	date := time.Now().Format("2006-01-02")
	now := time.Now().Unix()
	var usage ProxyPoolDailyUsage
	err := DB.Where("proxy_id = ? AND date = ?", proxyId, date).First(&usage).Error
	if err == nil {
		_ = DB.Model(&usage).Updates(map[string]interface{}{
			"bytes":      gorm.Expr("bytes + ?", bytes),
			"requests":   gorm.Expr("requests + 1"),
			"updated_at": now,
		}).Error
	} else {
		usage = ProxyPoolDailyUsage{
			ProxyId:   proxyId,
			Date:      date,
			Bytes:     bytes,
			Requests:  1,
			UpdatedAt: now,
		}
		_ = DB.Create(&usage).Error
	}
}

func GetProxyPoolDailyUsageHistory(proxyId int, days int) []ProxyDailyMBPoint {
	if days <= 0 {
		days = 30
	}
	now := time.Now()
	points := make([]ProxyDailyMBPoint, days)
	dateMap := make(map[string]int, days)
	for i := days - 1; i >= 0; i-- {
		d := now.AddDate(0, 0, -i).Format("2006-01-02")
		idx := days - 1 - i
		points[idx] = ProxyDailyMBPoint{Date: d, MB: 0, Requests: 0}
		dateMap[d] = idx
	}

	if DB == nil {
		return points
	}

	var rows []ProxyPoolDailyUsage
	query := DB.Model(&ProxyPoolDailyUsage{})
	if proxyId > 0 {
		query = query.Where("proxy_id = ?", proxyId)
	}
	startDate := now.AddDate(0, 0, -(days - 1)).Format("2006-01-02")
	_ = query.Where("date >= ?", startDate).Find(&rows).Error

	for _, r := range rows {
		if idx, ok := dateMap[r.Date]; ok {
			points[idx].MB += float64(r.Bytes) / (1024 * 1024)
			points[idx].Requests += r.Requests
		}
	}
	return points
}

func GetProxyPoolProxy(id int) (*ProxyPoolProxy, error) {
	var proxy ProxyPoolProxy
	err := DB.First(&proxy, id).Error
	if err != nil {
		return nil, err
	}
	return &proxy, nil
}

func CreateProxyPoolProxy(proxy *ProxyPoolProxy) error {
	proxyImportMu.Lock()
	defer proxyImportMu.Unlock()
	var count int64
	if err := DB.Model(&ProxyPoolProxy{}).Where("url = ?", proxy.URL).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return errors.New("proxy already registered")
	}
	now := common.GetTimestamp()
	proxy.CreatedAt = now
	proxy.UpdatedAt = now
	return DB.Create(proxy).Error
}

func UpdateProxyPoolProxy(proxy *ProxyPoolProxy) error {
	proxyImportMu.Lock()
	defer proxyImportMu.Unlock()
	return DB.Transaction(func(tx *gorm.DB) error {
		var current ProxyPoolProxy
		if err := lockForUpdate(tx).First(&current, proxy.Id).Error; err != nil {
			return err
		}
		fields := []string{"name", "enabled", "auto_disabled", "updated_at"}
		if proxy.URL != current.URL {
			var count int64
			if err := tx.Model(&ProxyPoolProxy{}).Where("id <> ? AND url = ?", proxy.Id, proxy.URL).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return errors.New("proxy already registered")
			}
			proxy.LastTestedAt, proxy.LatencyMs = 0, 0
			proxy.LastTestStatus, proxy.LastTestError, proxy.EgressIP = "", "", ""
			proxy.CountryName, proxy.CountryCode, proxy.City, proxy.ISP = "", "", "", ""
			fields = append(fields, "url", "last_tested_at", "last_test_status", "last_test_error", "latency_ms", "egress_ip", "country_name", "country_code", "city", "isp")
		}
		proxy.UpdatedAt = common.GetTimestamp()
		return tx.Model(proxy).Select(fields).Updates(proxy).Error
	})
}

// Commit only health fields, and only to the endpoint actually tested. Never
// recreate a removed row or undo an operator's mid-test disable or URL edit.
func SaveProxyHealth(p *ProxyPoolProxy, autoDisable bool) error {
	previousTestedAt, previousEnabled, previousAutoDisabled := p.LastTestedAt, p.Enabled, p.AutoDisabled
	p.LastTestedAt = common.GetTimestamp()
	if p.LastTestStatus == "ok" && p.AutoDisabled {
		p.Enabled, p.AutoDisabled = true, false
	}
	if p.LastTestStatus == "fail" && autoDisable && p.Enabled {
		p.Enabled, p.AutoDisabled = false, true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Compare-and-swap keeps health writes atomic without holding a row lock
	// while waiting for a competing source import or an administrator edit.
	result := DB.WithContext(ctx).Model(&ProxyPoolProxy{}).
		Where("id = ? AND url = ? AND proxy_type = ? AND last_tested_at = ? AND enabled = ? AND auto_disabled = ?",
			p.Id, p.URL, p.ProxyType, previousTestedAt, previousEnabled, previousAutoDisabled).
		Select("last_tested_at", "last_test_status", "last_test_error", "latency_ms", "egress_ip", "country_name", "country_code", "city", "isp", "enabled", "auto_disabled").Updates(p)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		// MySQL reports changed rows by default. An identical result within the
		// same timestamp second is still a successful, idempotent health write.
		var stored ProxyPoolProxy
		if err := DB.WithContext(ctx).First(&stored, p.Id).Error; err == nil &&
			stored.URL == p.URL && stored.ProxyType == p.ProxyType && stored.LastTestedAt == p.LastTestedAt &&
			stored.Enabled == p.Enabled && stored.AutoDisabled == p.AutoDisabled &&
			stored.LastTestStatus == p.LastTestStatus && stored.LastTestError == p.LastTestError &&
			stored.LatencyMs == p.LatencyMs && stored.EgressIP == p.EgressIP &&
			stored.CountryName == p.CountryName && stored.CountryCode == p.CountryCode && stored.City == p.City && stored.ISP == p.ISP {
			return nil
		}
		return errors.New("proxy changed during health check")
	}
	return nil
}

func DeleteProxyPoolProxy(id int) error {
	// Removing a proxy also drops every key bound to it so no key is left
	// silently routed through an unmanaged exit point.
	if err := DB.Where("proxy_id = ?", id).Delete(&ProxyPoolAssignment{}).Error; err != nil {
		return err
	}
	return DB.Delete(&ProxyPoolProxy{}, id).Error
}

const proxyPoolDeleteBatchSize = 500

// DeleteProxyPoolProxies removes the selected proxies and their assignments in
// bounded transactions. Deleting one row per request (or one statement over
// tens of thousands of rows) caused lock wait timeouts on large pools.
func DeleteProxyPoolProxies(ids []int) (int64, error) {
	if DB == nil || len(ids) == 0 {
		return 0, nil
	}
	seen := make(map[int]struct{}, len(ids))
	unique := make([]int, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	var deleted int64
	for start := 0; start < len(unique); start += proxyPoolDeleteBatchSize {
		end := start + proxyPoolDeleteBatchSize
		if end > len(unique) {
			end = len(unique)
		}
		chunk := unique[start:end]
		var count int64
		err := DB.Transaction(func(tx *gorm.DB) error {
			if err := tx.Where("proxy_id IN ?", chunk).Delete(&ProxyPoolAssignment{}).Error; err != nil {
				return err
			}
			result := tx.Where("id IN ?", chunk).Delete(&ProxyPoolProxy{})
			count = result.RowsAffected
			return result.Error
		})
		deleted += count
		if err != nil {
			return deleted, err
		}
	}
	return deleted, nil
}

// DeleteAllProxyPoolProxies clears the pool in chunks so a single large DELETE
// does not hold table locks long enough to time out concurrent health checks.
func DeleteAllProxyPoolProxies() (int64, error) {
	if DB == nil {
		return 0, nil
	}
	var deleted int64
	for {
		var ids []int
		if err := DB.Model(&ProxyPoolProxy{}).Order("id ASC").Limit(proxyPoolDeleteBatchSize).Pluck("id", &ids).Error; err != nil {
			return deleted, err
		}
		if len(ids) == 0 {
			return deleted, nil
		}
		count, err := DeleteProxyPoolProxies(ids)
		deleted += count
		if err != nil {
			return deleted, err
		}
		if count == 0 {
			return deleted, nil
		}
	}
}

// PruneProxySourceSweep removes unassigned rows from successfully refreshed
// public sources that disappeared from their current list. Rows bound to a
// channel are retained, and sources that were stale or failed are untouched.
func PruneProxySourceSweep(sweep string, freshSources []string) (int, error) {
	if DB == nil || sweep == "" || len(freshSources) == 0 {
		return 0, nil
	}
	removed := 0
	hasAssignments := DB.Migrator().HasTable(&ProxyPoolAssignment{})
	for {
		var ids []int
		query := DB.Model(&ProxyPoolProxy{}).
			Where("source_name IN ? AND source_sweep <> ?", freshSources, sweep)
		if hasAssignments {
			// Never prune a proxy still bound to a channel; only unassigned
			// rows that vanished from a fresh list are stale inventory.
			assigned := DB.Model(&ProxyPoolAssignment{}).Select("proxy_id")
			query = query.Where("id NOT IN (?)", assigned)
		}
		err := query.Order("id ASC").Limit(proxyPoolDeleteBatchSize).Pluck("id", &ids).Error
		if err != nil {
			return removed, err
		}
		if len(ids) == 0 {
			return removed, nil
		}
		var count int64
		err = DB.Transaction(func(tx *gorm.DB) error {
			result := tx.Where("id IN ?", ids).Delete(&ProxyPoolProxy{})
			count = result.RowsAffected
			return result.Error
		})
		removed += int(count)
		if err != nil {
			return removed, err
		}
		if count == 0 {
			return removed, nil
		}
	}
}

// UpsertTorPoolProxy registers the managed tor SOCKS endpoint as a single
// pool row keyed by URL, refreshing its health fields when it already exists.
func UpsertTorPoolProxy(socksPort int, egressIP string) (*ProxyPoolProxy, error) {
	if DB == nil {
		return nil, errors.New("proxy inventory unavailable")
	}
	rawURL := fmt.Sprintf("socks5://127.0.0.1:%d", socksPort)
	now := common.GetTimestamp()
	var existing ProxyPoolProxy
	err := DB.Where("url = ?", rawURL).First(&existing).Error
	if err == nil {
		existing.ProxyType = "tor"
		existing.Enabled = true
		existing.AutoDisabled = false
		existing.LastTestStatus = "ok"
		existing.LastTestError = ""
		existing.LastTestedAt = now
		existing.EgressIP = egressIP
		existing.UpdatedAt = now
		if saveErr := DB.Model(&existing).Updates(map[string]any{
			"proxy_type":       "tor",
			"enabled":          true,
			"auto_disabled":    false,
			"last_test_status": "ok",
			"last_test_error":  "",
			"last_tested_at":   now,
			"egress_ip":        egressIP,
			"updated_at":       now,
		}).Error; saveErr != nil {
			return nil, saveErr
		}
		return &existing, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	rec := ProxyPoolProxy{
		Name:           "Tor (managed)",
		URL:            rawURL,
		ProxyType:      "tor",
		Enabled:        true,
		LastTestStatus: "ok",
		LastTestedAt:   now,
		EgressIP:       egressIP,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := DB.Create(&rec).Error; err != nil {
		return nil, err
	}
	return &rec, nil
}

func ListProxyPoolAssignments(channelId int) ([]ProxyPoolAssignment, error) {
	var assignments []ProxyPoolAssignment
	query := DB.Model(&ProxyPoolAssignment{})
	if channelId > 0 {
		query = query.Where("channel_id = ?", channelId)
	}
	err := query.Order("channel_id ASC, key_index ASC").Find(&assignments).Error
	return assignments, err
}

func ReplaceProxyPoolAssignments(channelId int, mapping map[int]int) error {
	now := common.GetTimestamp()
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("channel_id = ?", channelId).Delete(&ProxyPoolAssignment{}).Error; err != nil {
			return err
		}
		if len(mapping) == 0 {
			return nil
		}
		assignments := make([]ProxyPoolAssignment, 0, len(mapping))
		for keyIndex, proxyId := range mapping {
			assignments = append(assignments, ProxyPoolAssignment{
				ChannelId: channelId,
				KeyIndex:  keyIndex,
				ProxyId:   proxyId,
				CreatedAt: now,
				UpdatedAt: now,
			})
		}
		// Bulk insert in batches: with 65k proxies a per-row insert exceeded
		// the server-side prepared-statement budget (ER_MAX_PREPARED_STMT_COUNT_REACHED).
		return tx.CreateInBatches(assignments, 500).Error
	})
}

func DeleteProxyPoolAssignments(channelId int) error {
	return DB.Where("channel_id = ?", channelId).Delete(&ProxyPoolAssignment{}).Error
}

// DeleteAllProxyPoolAssignments removes every assignment row across all
// channels. Used by the "delete all proxies" path so no channel is left
// with assignments pointing at proxies that no longer exist.
func DeleteAllProxyPoolAssignments() error {
	if DB == nil {
		return nil
	}
	return DB.Where("id > ?", 0).Delete(&ProxyPoolAssignment{}).Error
}

// Resolve even disabled assignments: absence permits the configured path,
// whereas a disabled or missing bound endpoint must fail closed.
// AnonymousChannelsForProxy returns the anonymous channels currently bound to
// a proxy. Their lightweight models endpoint is used by the scheduled health
// check to detect a per-exit 429 on the real target, not only on ipify.
func AnonymousChannelsForProxy(proxyID int) ([]Channel, error) {
	if DB == nil || proxyID <= 0 {
		return nil, nil
	}
	var assignments []ProxyPoolAssignment
	if err := DB.Where("proxy_id = ?", proxyID).Find(&assignments).Error; err != nil {
		return nil, err
	}
	if len(assignments) == 0 {
		return nil, nil
	}
	ids := make([]int, 0, len(assignments))
	seen := map[int]struct{}{}
	for _, a := range assignments {
		if _, dup := seen[a.ChannelId]; dup {
			continue
		}
		seen[a.ChannelId] = struct{}{}
		ids = append(ids, a.ChannelId)
	}
	var channels []Channel
	if err := DB.Where("id IN ?", ids).Find(&channels).Error; err != nil {
		return nil, err
	}
	anonymous := make([]Channel, 0, len(channels))
	for _, ch := range channels {
		if ch.Type == constant.ChannelTypeOpenCode || ch.Type == constant.ChannelTypeKiloCodeAnon || ch.Type == constant.ChannelTypeOHVCloudAnon {
			anonymous = append(anonymous, ch)
		}
	}
	return anonymous, nil
}

// AssignedRelayProxies returns every proxy bound to the channel. Anonymous
// channels may bind many proxies and rotate between them on 429/transport
// failures instead of sticking to the first binding forever.
func AssignedRelayProxies(channelID int) ([]ProxyPoolProxy, error) {
	if DB == nil {
		return nil, errors.New("proxy inventory unavailable")
	}
	var assignments []ProxyPoolAssignment
	if err := DB.Where("channel_id = ?", channelID).Order("key_index ASC").Find(&assignments).Error; err != nil {
		return nil, err
	}
	if len(assignments) == 0 {
		return []ProxyPoolProxy{}, nil
	}
	ids := make([]int, 0, len(assignments))
	seen := map[int]struct{}{}
	for _, a := range assignments {
		if _, dup := seen[a.ProxyId]; dup {
			continue
		}
		seen[a.ProxyId] = struct{}{}
		ids = append(ids, a.ProxyId)
	}
	proxies, err := ListProxyPoolProxiesByIDs(ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[int]ProxyPoolProxy, len(proxies))
	for _, p := range proxies {
		byID[p.Id] = p
	}
	ordered := make([]ProxyPoolProxy, 0, len(ids))
	for _, id := range ids {
		if p, ok := byID[id]; ok {
			ordered = append(ordered, p)
		}
	}
	return ordered, nil
}

func AssignedRelayProxy(channelID, keyIndex int) (ProxyPoolProxy, error) {
	var a ProxyPoolAssignment
	if DB == nil {
		return ProxyPoolProxy{}, errors.New("proxy inventory unavailable")
	}
	q := DB.Where("channel_id = ?", channelID)
	if keyIndex >= 0 {
		q = q.Where("key_index = ?", keyIndex)
	}
	// Anonymous assignments have no API key index. Keep the first explicit
	// binding even if the operator has removed a preceding slot.
	q = q.Order("key_index ASC").Limit(1).Find(&a)
	if q.Error != nil || q.RowsAffected == 0 {
		return ProxyPoolProxy{}, q.Error
	}
	p, err := GetProxyPoolProxy(a.ProxyId)
	if err != nil {
		return ProxyPoolProxy{}, err
	}
	return *p, nil
}

// MultiKeyChannelSummary is the safe projection the Proxy Pool admin page
// lists: identity plus key count and current per-key assignment state. Keys
// themselves are never exposed.
type MultiKeyChannelSummary struct {
	Id           int    `json:"id"`
	Name         string `json:"name"`
	Type         int    `json:"type"`
	Status       int    `json:"status"`
	Group        string `json:"group"`
	MultiKeySize int    `json:"multi_key_size"`
}

// ListMultiKeyChannels lists anonymous pools and ordinary channels with multiple keys.
func ListMultiKeyChannels() ([]MultiKeyChannelSummary, error) {
	var channels []Channel
	if err := DB.Order("id ASC").Find(&channels).Error; err != nil {
		return nil, err
	}
	summaries := make([]MultiKeyChannelSummary, 0, len(channels))
	for _, ch := range channels {
		isPoolEligible := ch.Type == constant.ChannelTypeOpenCode || ch.Type == constant.ChannelTypeKiloCodeAnon || ch.Type == constant.ChannelTypeOHVCloudAnon
		if !isPoolEligible && !ch.ChannelInfo.IsMultiKey {
			continue
		}
		keyCount := ch.ChannelInfo.MultiKeySize
		if keyCount <= 0 {
			keyCount = 1
		}
		summaries = append(summaries, MultiKeyChannelSummary{
			Id:           ch.Id,
			Name:         ch.Name,
			Type:         ch.Type,
			Status:       ch.Status,
			Group:        ch.Group,
			MultiKeySize: keyCount,
		})
	}
	return summaries, nil
}
