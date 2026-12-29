package service

import (
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// PublicProxyObservation is evidence of an egress check, NOT evidence that
// this endpoint can successfully serve a particular channel or model.
type PublicProxyObservation struct {
	ID              int      `json:"id"`
	SourceName      string   `json:"source_name"`
	Protocol        string   `json:"protocol"`
	Host            string   `json:"host"`
	Port            string   `json:"port"`
	EgressIP        string   `json:"egress_ip"`
	LatencyMs       int64    `json:"latency_ms"`
	LastTestedAt    int64    `json:"last_tested_at"`
	ThroughputMbps  *float64 `json:"throughput_mbps"`
	SpeedMeasuredAt int64    `json:"speed_measured_at,omitempty"`
}

type PublicProxyObservationPage struct {
	Items      []PublicProxyObservation `json:"items"`
	Total      int                      `json:"total"`
	Page       int                      `json:"page"`
	PageSize   int                      `json:"page_size"`
	CheckScope string                   `json:"check_scope"`
}

func ListPublicProxyObservations(page, pageSize int) (*PublicProxyObservationPage, error) {
	if page < 1 || page > 1_000_000 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	result := &PublicProxyObservationPage{Items: []PublicProxyObservation{}, Page: page, PageSize: pageSize, CheckScope: "egress_only"}
	_, interval, _ := proxyPoolSettings()
	now := time.Now()
	offsetTarget := (page - 1) * pageSize
	// Rows are filtered in the service (invalid egress/URL; 429 state no longer
	// hides rows) so the SQL offset cannot be used directly. Walk bounded pages
	// to compute the exact valid total and the requested window.
	const chunkSize = 512
	sqlOffset := 0
	validCount := 0
	for {
		batch, _, err := model.PublicProxyHealthPage(now.Add(-interval).Unix(), chunkSize, sqlOffset)
		if err != nil {
			return nil, err
		}
		if len(batch) == 0 {
			break
		}
		for _, p := range batch {
			if !proxyHealthyWithin(p, now, interval) {
				continue
			}
			u, err := common.ParseProxyURLStrict(p.URL)
			if err != nil || u == nil {
				continue
			}
			if validCount >= offsetTarget && len(result.Items) < pageSize {
				row := PublicProxyObservation{
					ID: p.Id, SourceName: p.SourceName, Protocol: p.ProxyProtocol,
					Host: u.Hostname(), Port: u.Port(), EgressIP: p.EgressIP,
					LatencyMs: p.LatencyMs, LastTestedAt: p.LastTestedAt,
				}
				if row.Port == "" && u.Scheme == "http" {
					row.Port = "80"
				}
				if row.Port == "" && u.Scheme == "https" {
					row.Port = "443"
				}
				proxyUsage.Lock()
				sample := proxyUsage.transfers[p.URL]
				proxyUsage.Unlock()
				if age := now.Sub(sample.observed); age >= 0 && age <= interval && sample.bytesPerSecond > 0 && sample.observed.Unix() >= p.LastTestedAt {
					mbps := sample.bytesPerSecond * 8 / 1_000_000
					row.ThroughputMbps, row.SpeedMeasuredAt = &mbps, sample.observed.Unix()
				}
				result.Items = append(result.Items, row)
			}
			validCount++
		}
		sqlOffset += len(batch)
		if len(batch) < chunkSize {
			break
		}
	}
	result.Total = validCount
	return result, nil
}
