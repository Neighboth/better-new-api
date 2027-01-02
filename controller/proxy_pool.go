package controller

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

func ListProxyPoolProxies(c *gin.Context) {
	pageStr := c.Query("page")
	if pageStr == "" {
		pageStr = c.Query("p")
	}
	if pageStr != "" || c.Query("page_size") != "" {
		page, _ := strconv.Atoi(pageStr)
		if page < 1 {
			page = 1
		}
		pageSize, _ := strconv.Atoi(c.Query("page_size"))
		if pageSize <= 0 {
			pageSize = 20
		}
		keyword := strings.TrimSpace(c.Query("keyword"))
		status := strings.TrimSpace(c.Query("status"))
		result, err := model.ListProxyPoolProxiesPaged(page, pageSize, keyword, status)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		common.ApiSuccess(c, result)
		return
	}

	proxies, err := service.HealthyProxyPoolCandidates()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if proxies == nil {
		proxies = []model.ProxyPoolProxy{}
	}
	common.ApiSuccess(c, proxies)
}

type batchCreateProxyRequest struct {
	BaseName string                  `json:"base_name"`
	Enabled  *bool                   `json:"enabled"`
	Proxies  []proxyPoolProxyRequest `json:"proxies"`
}

func BatchCreateProxyPoolProxies(c *gin.Context) {
	var req batchCreateProxyRequest
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "invalid request body")
		return
	}
	if len(req.Proxies) == 0 || len(req.Proxies) > 500 {
		common.ApiErrorMsg(c, "provide 1 to 500 proxies")
		return
	}

	baseEnabled := true
	if req.Enabled != nil {
		baseEnabled = *req.Enabled
	}
	baseName := strings.TrimSpace(req.BaseName)
	if baseName == "" {
		baseName = "Proxy"
	}

	toCreate := make([]model.ProxyPoolProxy, 0, len(req.Proxies))
	for idx, item := range req.Proxies {
		rawURL := strings.TrimSpace(item.URL)
		if rawURL == "" {
			continue
		}
		normalized, err := proxyPoolURL(rawURL)
		if err != nil {
			continue
		}
		enabled := baseEnabled
		if item.Enabled != nil {
			enabled = *item.Enabled
		}
		name := strings.TrimSpace(item.Name)
		if name == "" {
			if len(req.Proxies) == 1 {
				name = baseName
			} else {
				name = fmt.Sprintf("%s-%d", baseName, idx+1)
			}
		}
		toCreate = append(toCreate, model.ProxyPoolProxy{
			Name:          name,
			URL:           normalized,
			ProxyType:     "standard",
			ProxyProtocol: proxyPoolKnownProtocol(rawURL),
			Enabled:       enabled,
		})
	}

	if len(toCreate) == 0 {
		common.ApiErrorMsg(c, "no valid proxies to add")
		return
	}

	count, err := model.BatchCreateProxyPoolProxies(toCreate)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	model.RecordProxyPoolEvent(0, -1, 0, "", "import", fmt.Sprintf("Imported %d proxy(ies) into the pool", count))
	common.ApiSuccess(c, gin.H{
		"count": count,
	})
}

type proxyPoolProxyRequest struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	Enabled *bool  `json:"enabled"`
}

func proxyPoolURL(raw string) (string, error) {
	u, err := common.ParseProxyURLStrict(raw)
	if err != nil || u == nil || len(raw) > 4096 {
		return "", errors.New("invalid proxy URL")
	}
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 {
		return "", errors.New("invalid proxy port")
	}
	u.Host = net.JoinHostPort(strings.ToLower(u.Hostname()), strconv.Itoa(number))
	return u.String(), nil
}

func proxyPoolKnownProtocol(raw string) string {
	if !strings.Contains(raw, "://") {
		return ""
	}
	u, err := common.ParseProxyURLStrict(raw)
	if err != nil || u == nil {
		return ""
	}
	return u.Scheme
}

func CreateProxyPoolProxy(c *gin.Context) {
	var req proxyPoolProxyRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "invalid request body")
		return
	}
	normalized, err := proxyPoolURL(req.URL)
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	proxy := &model.ProxyPoolProxy{
		Name:          strings.TrimSpace(req.Name),
		URL:           normalized,
		ProxyProtocol: proxyPoolKnownProtocol(req.URL),
		Enabled:       enabled,
	}
	if err := model.CreateProxyPoolProxy(proxy); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, proxy)
}

func UpdateProxyPoolProxy(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "invalid proxy id")
		return
	}
	var req proxyPoolProxyRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "invalid request body")
		return
	}
	proxy, err := model.GetProxyPoolProxy(id)
	if err != nil {
		common.ApiErrorMsg(c, "proxy not found")
		return
	}
	if url := strings.TrimSpace(req.URL); url != "" {
		normalized, err := proxyPoolURL(url)
		if err != nil {
			common.ApiErrorMsg(c, err.Error())
			return
		}
		proxy.URL = normalized
		proxy.ProxyProtocol = proxyPoolKnownProtocol(url)
	}
	if req.Name != "" {
		proxy.Name = strings.TrimSpace(req.Name)
	}
	if req.Enabled != nil {
		proxy.Enabled = *req.Enabled
		proxy.AutoDisabled = false
	}
	if err := model.UpdateProxyPoolProxy(proxy); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, proxy)
}

func BatchDeleteProxyPoolProxies(c *gin.Context) {
	var req struct {
		Ids []int `json:"ids"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "invalid request body")
		return
	}
	if len(req.Ids) == 0 {
		common.ApiErrorMsg(c, "choose at least one proxy")
		return
	}
	if len(req.Ids) > 1000 {
		common.ApiErrorMsg(c, "too many proxies in one delete request")
		return
	}
	deleted, err := model.DeleteProxyPoolProxies(req.Ids)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	model.RecordProxyPoolEvent(0, -1, 0, "", "delete_batch", fmt.Sprintf("Deleted %d selected proxies", deleted))
	common.ApiSuccess(c, gin.H{"deleted": deleted})
}

func DeleteProxyPoolProxy(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "invalid proxy id")
		return
	}
	if err := model.DeleteProxyPoolProxy(id); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{})
}

func TestProxyPoolProxy(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "invalid proxy id")
		return
	}
	proxy, err := model.GetProxyPoolProxy(id)
	if err != nil {
		common.ApiErrorMsg(c, "proxy not found")
		return
	}
	if err := service.CheckProxyHealth(c.Request.Context(), proxy, false); err != nil {
		var limited *service.WebRateLimitError
		if errors.As(err, &limited) {
			// The 429 observation was already persisted as LastTestStatus
			// "rate_limited"; return the real result instead of a generic skip.
			result := gin.H{
				"id":           id,
				"ok":           false,
				"status":       proxy.LastTestStatus,
				"rate_limited": true,
				"error":        proxy.LastTestError,
				"egress_ip":    proxy.EgressIP,
				"latency_ms":   proxy.LatencyMs,
				"retry_after":  limited.Seconds,
			}
			if limited.Seconds > 0 {
				c.Header("Retry-After", strconv.FormatInt(limited.Seconds, 10))
			}
			common.ApiSuccess(c, result)
			return
		}
		skipped := errors.Is(err, service.ErrProxyBusy) || errors.Is(err, service.ErrWebRequestCapacity)
		result := gin.H{
			"id":      id,
			"ok":      false,
			"skipped": skipped,
			"status":  proxy.LastTestStatus,
			"error":   err.Error(),
		}
		common.ApiSuccess(c, result)
		return
	}
	common.ApiSuccess(c, gin.H{
		"id":           id,
		"ok":           proxy.LastTestStatus == "ok",
		"status":       proxy.LastTestStatus,
		"rate_limited": proxy.LastTestStatus == "rate_limited",
		"error":        proxy.LastTestError,
		"egress_ip":    proxy.EgressIP,
		"latency_ms":   proxy.LatencyMs,
		"country_code": proxy.CountryCode,
		"country_name": proxy.CountryName,
		"city":         proxy.City,
		"isp":          proxy.ISP,
	})
}

// maxAnonymousPoolAssignments caps how many healthy proxies one anonymous
// channel binds. The selection rotates over them and excludes only exits that
// failed on the current request; there is no cross-request cooldown.
const maxAnonymousPoolAssignments = 128

func isPsiphonSupportedChannel(channelType int) bool {
	return channelType == constant.ChannelTypeOpenCode ||
		channelType == constant.ChannelTypeKiloCodeAnon ||
		channelType == constant.ChannelTypeOHVCloudAnon
}

// ListProxyPoolChannels exposes only anonymous channels eligible for the pool.
func ListProxyPoolChannels(c *gin.Context) {
	channels, err := model.ListMultiKeyChannels()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	assignments, err := model.ListProxyPoolAssignments(0)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	assignedByChannel := make(map[int]int, len(assignments))
	for _, assignment := range assignments {
		assignedByChannel[assignment.ChannelId]++
	}
	type channelSummary struct {
		model.MultiKeyChannelSummary
		AssignedKeys           int    `json:"assigned_keys"`
		PsiphonEnabled         bool   `json:"psiphon_enabled"`
		PsiphonStatus          string `json:"psiphon_status,omitempty"`
		PsiphonEgressIP        string `json:"psiphon_egress_ip,omitempty"`
		PsiphonRegion          string `json:"psiphon_region,omitempty"`
		PsiphonError           string `json:"psiphon_error,omitempty"`
		PsiphonTunnelCount     int    `json:"psiphon_tunnel_count,omitempty"`
		PsiphonTargetTunnels   int    `json:"psiphon_target_tunnels,omitempty"`
		VPNGateActiveSlots     int    `json:"vpngate_active_slots,omitempty"`
		VPNGateTargetSlots     int    `json:"vpngate_target_slots"`
		VPNGateTotalCandidates int    `json:"vpngate_total_candidates,omitempty"`
		WarpEnabled            bool   `json:"warp_enabled"`
		WarpStatus             string `json:"warp_status,omitempty"`
		WarpEgressIP           string `json:"warp_egress_ip,omitempty"`
		ProxyListTotal         int    `json:"proxy_list_total,omitempty"`
	}
	vgPool := service.GetVPNGatePoolStatus()
	proxyPage, proxyPageErr := service.ListPublicProxyObservations(1, 1)
	if proxyPageErr != nil || proxyPage == nil {
		proxyPage = &service.PublicProxyObservationPage{}
	}
	summaries := make([]channelSummary, 0, len(channels))
	for _, channel := range channels {
		item := channelSummary{
			MultiKeyChannelSummary: channel,
			AssignedKeys:           assignedByChannel[channel.Id],
			ProxyListTotal:         proxyPage.Total,
		}
		if isPsiphonSupportedChannel(channel.Type) {
			ps := service.GetPsiphonStatus(channel.Id)
			item.PsiphonEnabled = ps.Enabled
			item.PsiphonStatus = ps.Status
			item.PsiphonEgressIP = ps.EgressIP
			item.PsiphonRegion = ps.Region
			item.PsiphonError = ps.LastError
			item.PsiphonTunnelCount = ps.TunnelCount
			item.PsiphonTargetTunnels = ps.TargetTunnels
			item.VPNGateTargetSlots = vgPool.TargetSlots
			warp := service.GetWarpStatus(channel.Id)
			item.WarpEnabled = warp.Enabled
			item.WarpStatus = warp.Status
			item.WarpEgressIP = warp.EgressIP
			if ps.Enabled && channel.Status == common.ChannelStatusEnabled {
				item.VPNGateActiveSlots = vgPool.ActiveSlots
				item.VPNGateTotalCandidates = vgPool.TotalCandidates
			}
		}
		summaries = append(summaries, item)
	}
	common.ApiSuccess(c, summaries)
}

func ListProxyPoolAssignments(c *gin.Context) {
	channelId := 0
	if raw := strings.TrimSpace(c.Query("channel_id")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 {
			common.ApiErrorMsg(c, "invalid channel id")
			return
		}
		channelId = parsed
	}
	assignments, err := model.ListProxyPoolAssignments(channelId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if assignments == nil {
		assignments = []model.ProxyPoolAssignment{}
	}
	common.ApiSuccess(c, assignments)
}

type proxyPoolAssignRequest struct {
	ChannelId int `json:"channel_id"`
}

func fairAssignKeysToProxies(channelId int, keyCount int, enabled []model.ProxyPoolProxy) map[int]int {
	mapping := make(map[int]int, keyCount)
	if len(enabled) == 0 || keyCount == 0 {
		return mapping
	}

	// Count existing assignments per proxy across all channels excluding this channel
	usage := make(map[int]int, len(enabled))
	allAssignments, _ := model.ListProxyPoolAssignments(0)
	for _, a := range allAssignments {
		if a.ChannelId != channelId {
			usage[a.ProxyId]++
		}
	}

	roundUsage := make(map[int]int, len(enabled))
	for _, p := range enabled {
		roundUsage[p.Id] = usage[p.Id]
	}

	for k := 0; k < keyCount; k++ {
		bestIdx := 0
		bestVal := roundUsage[enabled[0].Id]
		for i := 1; i < len(enabled); i++ {
			val := roundUsage[enabled[i].Id]
			if val < bestVal {
				bestVal = val
				bestIdx = i
			}
		}
		chosenId := enabled[bestIdx].Id
		mapping[k] = chosenId
		roundUsage[chosenId]++
	}

	return mapping
}

// proxyPoolManualAssignRequest carries an explicit hand-picked set of proxies
// to bind to the channel.
type proxyPoolManualAssignRequest struct {
	ProxyIds []int `json:"proxy_ids"`
}

// AssignProxyPoolManual replaces ALL assignments of one channel with an
// explicitly chosen set of proxies ("manual assign"). Ordering is honored:
// anonymous channels bind proxy N at key_index N; multi-key channels
// distribute the chosen proxies round-robin across every key of the channel.
func AssignProxyPoolManual(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "invalid channel id")
		return
	}
	var req proxyPoolManualAssignRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "invalid request body")
		return
	}
	seen := map[int]struct{}{}
	proxyIds := make([]int, 0, len(req.ProxyIds))
	for _, proxyId := range req.ProxyIds {
		if proxyId <= 0 {
			continue
		}
		if _, dup := seen[proxyId]; dup {
			continue
		}
		seen[proxyId] = struct{}{}
		proxyIds = append(proxyIds, proxyId)
	}
	if len(proxyIds) == 0 {
		common.ApiErrorMsg(c, "choose at least one proxy")
		return
	}
	ch, err := model.GetChannelById(id, true)
	if err != nil {
		common.ApiErrorMsg(c, "channel not found")
		return
	}
	if !isPsiphonSupportedChannel(ch.Type) && !ch.ChannelInfo.IsMultiKey {
		common.ApiErrorMsg(c, "channel is not a multi-key or pool channel")
		return
	}
	if model.IsChannelPsiphonEnabled(id) {
		common.ApiErrorMsg(c, "channel is assigned to Psiphon; revert assignment first")
		return
	}
	keyLines := splitKeyLines(ch.Key)
	isAnon := ch.Type == constant.ChannelTypeOpenCode || ch.Type == constant.ChannelTypeKiloCodeAnon || ch.Type == constant.ChannelTypeOHVCloudAnon
	if (!ch.ChannelInfo.IsMultiKey && !isAnon) || (len(keyLines) == 0 && !isAnon) {
		common.ApiErrorMsg(c, "channel is not a multi-key or pool channel")
		return
	}
	proxies, err := model.ListProxyPoolProxiesByIDs(proxyIds)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	found := make(map[int]model.ProxyPoolProxy, len(proxies))
	for _, proxy := range service.ReadyProxyAssignments(proxies) {
		if !isAnon && proxy.SourceName != "" {
			continue
		}
		found[proxy.Id] = proxy
	}
	missing := make([]int, 0)
	ordered := make([]model.ProxyPoolProxy, 0, len(proxyIds))
	for _, proxyId := range proxyIds {
		proxy, ok := found[proxyId]
		if !ok {
			missing = append(missing, proxyId)
			continue
		}
		ordered = append(ordered, proxy)
	}
	if len(missing) > 0 {
		common.ApiErrorMsg(c, "proxy_not_ready")
		return
	}
	if len(ordered) == 0 {
		common.ApiErrorMsg(c, "none of the chosen proxies exist")
		return
	}
	mapping := make(map[int]int, len(ordered))
	if isAnon {
		for i, proxy := range ordered {
			mapping[i] = proxy.Id
		}
	} else {
		for keyIdx := 0; keyIdx < len(keyLines); keyIdx++ {
			mapping[keyIdx] = ordered[keyIdx%len(ordered)].Id
		}
	}
	if err := model.ReplaceProxyPoolAssignments(id, mapping); err != nil {
		common.ApiError(c, err)
		return
	}
	model.RecordProxyPoolEvent(id, -1, 0, "", "assign_manual", fmt.Sprintf("Manual assignment: bound %d proxy(ies) across %d key slot(s)", len(ordered), len(mapping)))
	common.ApiSuccess(c, gin.H{
		"channel_id":  id,
		"key_count":   len(keyLines),
		"proxy_count": len(ordered),
		"assigned":    len(mapping),
	})
}

// AutoAssignProxyPool distributes the enabled proxies across every key of a
// multi-key channel: keys are handed out with balanced, least-loaded distribution
// so each proxy carries as equal a share as possible across the entire system.
func AutoAssignProxyPool(c *gin.Context) {
	var req proxyPoolAssignRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "invalid request body")
		return
	}
	if req.ChannelId <= 0 {
		common.ApiErrorMsg(c, "invalid channel id")
		return
	}
	ch, err := model.GetChannelById(req.ChannelId, true)
	if err != nil {
		common.ApiErrorMsg(c, "channel not found")
		return
	}
	if !isPsiphonSupportedChannel(ch.Type) && !ch.ChannelInfo.IsMultiKey {
		common.ApiErrorMsg(c, "channel is not a multi-key or pool channel")
		return
	}
	if model.IsChannelPsiphonEnabled(req.ChannelId) {
		common.ApiErrorMsg(c, "channel is assigned to Psiphon; revert assignment first")
		return
	}
	keyLines := splitKeyLines(ch.Key)
	isAnon := ch.Type == constant.ChannelTypeOpenCode || ch.Type == constant.ChannelTypeKiloCodeAnon || ch.Type == constant.ChannelTypeOHVCloudAnon
	if (!ch.ChannelInfo.IsMultiKey && !isAnon) || (len(keyLines) == 0 && !isAnon) {
		common.ApiErrorMsg(c, "channel is not a multi-key or pool channel")
		return
	}
	proxies, err := service.HealthyProxyPoolCandidates()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	enabled := service.ReadyProxyAssignments(proxies)
	if !isAnon {
		manual := enabled[:0]
		for _, proxy := range enabled {
			if proxy.SourceName == "" {
				manual = append(manual, proxy)
			}
		}
		enabled = manual
	}
	if len(enabled) == 0 {
		common.ApiErrorMsg(c, "proxy_not_ready")
		return
	}
	var mapping map[int]int
	if isAnon {
		limit := len(enabled)
		if limit > maxAnonymousPoolAssignments {
			limit = maxAnonymousPoolAssignments
		}
		mapping = make(map[int]int, limit)
		for i := 0; i < limit; i++ {
			mapping[i] = enabled[i].Id
		}
	} else {
		mapping = fairAssignKeysToProxies(req.ChannelId, len(keyLines), enabled)
	}
	if err := model.ReplaceProxyPoolAssignments(req.ChannelId, mapping); err != nil {
		common.ApiError(c, err)
		return
	}
	model.RecordProxyPoolEvent(req.ChannelId, -1, 0, "", "assign", fmt.Sprintf("Assigned %d key index entries to %d enabled proxy(ies)", len(mapping), len(enabled)))
	common.ApiSuccess(c, gin.H{
		"channel_id":  req.ChannelId,
		"key_count":   len(keyLines),
		"proxy_count": len(enabled),
		"assigned":    len(mapping),
		"per_proxy":   ceilDiv(len(keyLines), len(enabled)),
	})
}

// GetProxyChannelDetail returns the proxy-pool view of one channel: its
// current assignments joined with the proxies' health state, empty legacy
// cooldown map, and the audit event log for the channel plus global pool
// events.
func GetProxyChannelDetail(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "invalid channel id")
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("assignments_page", "1"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(c.DefaultQuery("assignments_page_size", "20"))
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	offset := (page - 1) * pageSize
	ch, err := model.GetChannelById(id, true)
	if err != nil {
		common.ApiErrorMsg(c, "channel not found")
		return
	}
	assignments, err := model.ListProxyPoolChannelAssignmentsDetail(id, pageSize, offset)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	totalAssignments, err := model.CountProxyPoolChannelAssignments(id)
	if err != nil {
		totalAssignments = int64(len(assignments))
	}
	urls := make([]string, 0, len(assignments))
	for _, assignment := range assignments {
		urls = append(urls, assignment.ProxyURL)
	}
	cooldowns := service.ProxyCooldownSnapshot(urls)
	events, err := model.ListProxyPoolEvents(id, 200)
	if err != nil {
		events = []model.ProxyPoolEvent{}
	}
	globalEvents, err := model.ListProxyPoolEvents(0, 60)
	if err != nil {
		globalEvents = []model.ProxyPoolEvent{}
	}
	var psiphonInfo *service.PsiphonRuntimeStatus
	var vpngateInfo *service.VPNGatePoolStatus
	var warpInfo *service.WarpRuntimeStatus
	if isPsiphonSupportedChannel(ch.Type) {
		st := service.GetPsiphonStatus(id)
		psiphonInfo = &st
		warp := service.GetWarpStatus(id)
		warpInfo = &warp
		if st.Enabled || warp.Enabled {
			vg := service.GetVPNGatePoolStatus()
			vpngateInfo = &vg
		}
	}
	var publicLists *service.PublicProxyObservationPage
	includePublic := c.Query("include_public") != "0"
	if includePublic && isPsiphonSupportedChannel(ch.Type) {
		publicPage, _ := strconv.Atoi(c.DefaultQuery("public_page", "1"))
		publicPageSize, _ := strconv.Atoi(c.DefaultQuery("public_page_size", "20"))
		publicLists, err = service.ListPublicProxyObservations(publicPage, publicPageSize)
		if err != nil {
			common.ApiError(c, err)
			return
		}
	}
	common.ApiSuccess(c, gin.H{
		"channel": gin.H{
			"id":             ch.Id,
			"name":           ch.Name,
			"type":           ch.Type,
			"status":         ch.Status,
			"group":          ch.Group,
			"multi_key_size": ch.ChannelInfo.MultiKeySize,
		},
		"assignments":           assignments,
		"assignments_total":     totalAssignments,
		"assignments_page":      page,
		"assignments_page_size": pageSize,
		"cooldowns":             cooldowns,
		"events":                events,
		"global_events":         globalEvents,
		"psiphon":               psiphonInfo,
		"vpngate":               vpngateInfo,
		"warp":                  warpInfo,
		"public_lists":          publicLists,
	})
}

// ListProxyPoolPublicLists serves the standalone egress-observation table so
// opening or polling the heavy channel detail view does not rescan the pool.
func ListProxyPoolPublicLists(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	lists, err := service.ListPublicProxyObservations(page, pageSize)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, lists)
}

type ProxyAssignmentDetail struct {
	ChannelId   int    `json:"channel_id"`
	ChannelName string `json:"channel_name"`
	ChannelType int    `json:"channel_type"`
	KeyIndex    int    `json:"key_index"`
}

func GetProxyPoolProxyDetail(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "invalid proxy id")
		return
	}
	proxy, err := model.GetProxyPoolProxy(id)
	if err != nil {
		common.ApiErrorMsg(c, "proxy not found")
		return
	}

	var assignments []model.ProxyPoolAssignment
	_ = model.DB.Where("proxy_id = ?", id).Order("channel_id ASC, key_index ASC").Find(&assignments).Error

	details := make([]ProxyAssignmentDetail, 0, len(assignments))
	if len(assignments) > 0 {
		channelIds := make([]int, 0, len(assignments))
		for _, a := range assignments {
			channelIds = append(channelIds, a.ChannelId)
		}
		var channels []model.Channel
		_ = model.DB.Where("id IN ?", channelIds).Find(&channels).Error
		chMap := make(map[int]model.Channel, len(channels))
		for _, ch := range channels {
			chMap[ch.Id] = ch
		}
		for _, a := range assignments {
			ch := chMap[a.ChannelId]
			details = append(details, ProxyAssignmentDetail{
				ChannelId:   a.ChannelId,
				ChannelName: ch.Name,
				ChannelType: ch.Type,
				KeyIndex:    a.KeyIndex,
			})
		}
	}

	usageHistory := model.GetProxyPoolDailyUsageHistory(id, 30)

	common.ApiSuccess(c, gin.H{
		"proxy":         proxy,
		"assigned_keys": len(assignments),
		"assignments":   details,
		"usage_history": usageHistory,
	})
}

func UnassignProxyPoolProxy(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "invalid proxy id")
		return
	}
	if err := model.UnassignProxyPoolProxy(id); err != nil {
		common.ApiError(c, err)
		return
	}
	model.RecordProxyPoolEvent(0, -1, id, "", "unassign", fmt.Sprintf("Unassigned proxy #%d from all channels", id))
	common.ApiSuccess(c, gin.H{
		"proxy_id": id,
	})
}

func RebalanceAllProxyPoolChannels(c *gin.Context) {
	channels, err := model.ListMultiKeyChannels()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	proxies, err := model.ListProxyPoolProxies()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	enabled := service.ReadyProxyAssignments(proxies)
	if len(enabled) == 0 {
		common.ApiErrorMsg(c, "proxy_not_ready")
		return
	}

	rebalancedChannels := 0
	totalKeysAssigned := 0

	roundUsage := make(map[int]int, len(enabled))
	for _, summary := range channels {
		if model.IsChannelPsiphonEnabled(summary.Id) {
			continue
		}
		ch, err := model.GetChannelById(summary.Id, true)
		if err != nil {
			continue
		}
		isAnon := ch.Type == constant.ChannelTypeOpenCode || ch.Type == constant.ChannelTypeKiloCodeAnon || ch.Type == constant.ChannelTypeOHVCloudAnon
		if isAnon {
			limit := len(enabled)
			if limit > maxAnonymousPoolAssignments {
				limit = maxAnonymousPoolAssignments
			}
			mapping := make(map[int]int, limit)
			for i := 0; i < limit; i++ {
				mapping[i] = enabled[i].Id
			}
			if err := model.ReplaceProxyPoolAssignments(summary.Id, mapping); err == nil {
				rebalancedChannels++
				totalKeysAssigned += len(mapping)
				model.RecordProxyPoolEvent(summary.Id, -1, 0, "", "assign", fmt.Sprintf("Rebalanced: bound %d proxy(ies) to this anonymous channel", len(mapping)))
			}
			continue
		}
		manual := make([]model.ProxyPoolProxy, 0, len(enabled))
		for _, proxy := range enabled {
			if proxy.SourceName == "" {
				manual = append(manual, proxy)
			}
		}
		if len(manual) == 0 {
			continue
		}
		keyLines := splitKeyLines(ch.Key)
		if len(keyLines) == 0 {
			continue
		}
		mapping := make(map[int]int, len(keyLines))
		for k := 0; k < len(keyLines); k++ {
			bestIdx := 0
			bestVal := roundUsage[manual[0].Id]
			for i := 1; i < len(manual); i++ {
				val := roundUsage[manual[i].Id]
				if val < bestVal {
					bestVal = val
					bestIdx = i
				}
			}
			chosenId := manual[bestIdx].Id
			mapping[k] = chosenId
			roundUsage[chosenId]++
		}
		if err := model.ReplaceProxyPoolAssignments(summary.Id, mapping); err == nil {
			rebalancedChannels++
			totalKeysAssigned += len(mapping)
			model.RecordProxyPoolEvent(summary.Id, -1, 0, "", "assign", fmt.Sprintf("Rebalanced: bound %d key(s) to proxies", len(mapping)))
		}
	}

	common.ApiSuccess(c, gin.H{
		"rebalanced_channels": rebalancedChannels,
		"total_keys_assigned": totalKeysAssigned,
		"proxy_count":         len(enabled),
	})
}

func ClearChannelProxyPoolAssignments(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "invalid channel id")
		return
	}
	if err := model.DeleteProxyPoolAssignments(id); err != nil {
		common.ApiError(c, err)
		return
	}
	service.StopUnifiedTunnelForChannel(id)
	model.RecordProxyPoolEvent(id, -1, 0, "", "clear", "Cleared all proxy and VPNGate + Psiphon assignments for this channel")
	common.ApiSuccess(c, gin.H{
		"channel_id": id,
	})
}

type cloudflareWorkerDeployRequest struct {
	ApiToken   string `json:"api_token"`
	AccountId  string `json:"account_id"`
	WorkerName string `json:"worker_name"`
	WorkerURL  string `json:"worker_url"`
	Name       string `json:"name"`
	Enabled    *bool  `json:"enabled"`
}

const CloudflareWorkerProxyScript = `export default {
  async fetch(request, env, ctx) {
    const url = new URL(request.url);
    let target = request.headers.get("X-Target-URL") || url.searchParams.get("url");
    if (!target && url.pathname.length > 1) {
      const raw = url.pathname.slice(1) + url.search;
      if (raw.startsWith("http://") || raw.startsWith("https://")) {
        target = raw;
      }
    }

    if (!target) {
      return new Response(JSON.stringify({
        status: "ok",
        service: "Cloudflare Worker Proxy for Better-New-API",
        ip: request.headers.get("cf-connecting-ip")
      }), {
        headers: { "content-type": "application/json" }
      });
    }

    const modifiedHeaders = new Headers(request.headers);
    modifiedHeaders.delete("x-target-url");
    modifiedHeaders.delete("host");

    try {
      const response = await fetch(target, {
        method: request.method,
        headers: modifiedHeaders,
        body: request.method !== "GET" && request.method !== "HEAD" ? request.body : undefined,
        redirect: "follow",
      });
      return response;
    } catch (err) {
      return new Response(JSON.stringify({ error: err.message }), {
        status: 502,
        headers: { "content-type": "application/json" }
      });
    }
  }
};`

func GetCloudflareWorkerScript(c *gin.Context) {
	common.ApiSuccess(c, gin.H{
		"script": CloudflareWorkerProxyScript,
	})
}

func DeployCloudflareWorkerProxy(c *gin.Context) {
	var req cloudflareWorkerDeployRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "invalid request body")
		return
	}

	workerURL := strings.TrimSpace(req.WorkerURL)
	apiToken := strings.TrimSpace(req.ApiToken)
	accountId := strings.TrimSpace(req.AccountId)
	workerName := strings.TrimSpace(req.WorkerName)
	if workerName == "" {
		workerName = "better-new-api-proxy"
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "Cloudflare Worker Proxy"
	}

	// If user provided CF API token & Account ID, deploy worker via Cloudflare API
	if apiToken != "" && accountId != "" {
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)

		// 1. metadata part
		metaHeader := make(textproto.MIMEHeader)
		metaHeader.Set("Content-Disposition", `form-data; name="metadata"`)
		metaHeader.Set("Content-Type", "application/json")
		metaPart, err := writer.CreatePart(metaHeader)
		if err != nil {
			common.ApiErrorMsg(c, "failed to create metadata part: "+err.Error())
			return
		}
		_, _ = metaPart.Write([]byte(`{"main_module":"worker.js","compatibility_date":"2024-01-01"}`))

		// 2. script part
		scriptHeader := make(textproto.MIMEHeader)
		scriptHeader.Set("Content-Disposition", `form-data; name="worker.js"; filename="worker.js"`)
		scriptHeader.Set("Content-Type", "application/javascript+module")
		scriptPart, err := writer.CreatePart(scriptHeader)
		if err != nil {
			common.ApiErrorMsg(c, "failed to create script part: "+err.Error())
			return
		}
		_, _ = scriptPart.Write([]byte(CloudflareWorkerProxyScript))

		_ = writer.Close()

		deployURL := fmt.Sprintf("https://api.cloudflare.com/client/v4/accounts/%s/workers/scripts/%s", accountId, workerName)
		httpReq, err := http.NewRequest(http.MethodPut, deployURL, &body)
		if err != nil {
			common.ApiErrorMsg(c, "failed to create deployment request: "+err.Error())
			return
		}
		httpReq.Header.Set("Authorization", "Bearer "+apiToken)
		httpReq.Header.Set("Content-Type", writer.FormDataContentType())

		client := &http.Client{Timeout: 30 * time.Second}
		resp, err := client.Do(httpReq)
		if err != nil {
			common.ApiErrorMsg(c, "Cloudflare API request failed: "+err.Error())
			return
		}
		defer resp.Body.Close()
		respBytes, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
			common.ApiErrorMsg(c, fmt.Sprintf("Cloudflare deployment failed (status %d): %s", resp.StatusCode, string(respBytes)))
			return
		}

		// Enable workers.dev subdomain for this script
		subdomainURL := fmt.Sprintf("https://api.cloudflare.com/client/v4/accounts/%s/workers/scripts/%s/subdomain", accountId, workerName)
		subdomainReq, _ := http.NewRequest(http.MethodPost, subdomainURL, strings.NewReader(`{"enabled":true}`))
		if subdomainReq != nil {
			subdomainReq.Header.Set("Authorization", "Bearer "+apiToken)
			subdomainReq.Header.Set("Content-Type", "application/json")
			subResp, subErr := client.Do(subdomainReq)
			if subErr == nil {
				subResp.Body.Close()
			}
		}

		// Determine subdomain URL if workerURL was not provided
		if workerURL == "" {
			subAccURL := fmt.Sprintf("https://api.cloudflare.com/client/v4/accounts/%s/workers/subdomain", accountId)
			subAccReq, _ := http.NewRequest(http.MethodGet, subAccURL, nil)
			if subAccReq != nil {
				subAccReq.Header.Set("Authorization", "Bearer "+apiToken)
				if subResp, err := client.Do(subAccReq); err == nil {
					defer subResp.Body.Close()
					var subData struct {
						Result struct {
							Subdomain string `json:"subdomain"`
						} `json:"result"`
					}
					if b, err := io.ReadAll(subResp.Body); err == nil {
						_ = json.Unmarshal(b, &subData)
						if subData.Result.Subdomain != "" {
							workerURL = fmt.Sprintf("https://%s.%s.workers.dev", workerName, subData.Result.Subdomain)
						}
					}
				}
			}
		}
	}

	if workerURL == "" {
		common.ApiErrorMsg(c, "worker_url is required when API token and Account ID are not provided")
		return
	}

	if !strings.HasPrefix(workerURL, "http://") && !strings.HasPrefix(workerURL, "https://") {
		workerURL = "https://" + workerURL
	}
	workerURL = strings.TrimRight(workerURL, "/")

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	// Create the proxy record
	proxy := &model.ProxyPoolProxy{
		Name:      name,
		URL:       workerURL,
		ProxyType: "cloudflare_worker",
		Enabled:   enabled,
	}
	if err := model.CreateProxyPoolProxy(proxy); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, proxy)
}

func GetProxyPoolUsageStats(c *gin.Context) {
	overallHistory := model.GetProxyPoolDailyUsageHistory(0, 30)
	summary, err := model.GetProxyPoolSummary()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"daily_history": overallHistory, "summary": summary, "proxies": []model.ProxyPoolProxy{}})
}

func ClearProxyPoolAssignments(c *gin.Context) {
	channelId := 0
	if raw := strings.TrimSpace(c.Query("channel_id")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 {
			common.ApiErrorMsg(c, "invalid channel id")
			return
		}
		channelId = parsed
	}
	if err := model.DeleteProxyPoolAssignments(channelId); err != nil {
		common.ApiError(c, err)
		return
	}
	if channelId > 0 {
		service.StopUnifiedTunnelForChannel(channelId)
	}
	if channelId == 0 {
		model.RecordProxyPoolEvent(0, -1, 0, "", "clear", "Cleared ALL proxy assignments across all channels")
	} else {
		model.RecordProxyPoolEvent(channelId, -1, 0, "", "clear", "Cleared all proxy and VPNGate + Psiphon assignments for this channel")
	}
	common.ApiSuccess(c, gin.H{})
}

func AssignChannelPsiphon(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "invalid channel id")
		return
	}
	ch, err := model.GetChannelById(id, true)
	if err != nil {
		common.ApiErrorMsg(c, "channel not found")
		return
	}
	if !isPsiphonSupportedChannel(ch.Type) {
		common.ApiErrorMsg(c, "VPNGate + Psiphon is only supported for anonymous channels (OpenCode, Kilo Code, OHVCloud)")
		return
	}
	if assignedCount, cErr := model.CountProxyPoolChannelAssignments(id); cErr == nil && assignedCount > 0 {
		common.ApiErrorMsg(c, "channel already has proxies assigned; revert assignments first")
		return
	}
	st, vgStatus, startErr := service.StartUnifiedTunnelForChannel(id)
	if startErr != nil {
		model.RecordProxyPoolEvent(id, -1, 0, "", "psiphon_error", startErr.Error())
		common.ApiErrorMsg(c, startErr.Error())
		return
	}
	model.RecordProxyPoolEvent(id, -1, 0, st.ProxyURL, "psiphon_assign", fmt.Sprintf("Assigned unified VPNGate + Psiphon pool (psiphon=%s, vpngate=%d/%d)", st.Status, vgStatus.ActiveSlots, vgStatus.TargetSlots))
	common.ApiSuccess(c, gin.H{
		"channel_id": id,
		"psiphon":    st,
		"vpngate":    vgStatus,
		"warp":       service.GetWarpStatus(id),
	})
}

func RotateChannelPsiphon(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "invalid channel id")
		return
	}
	if !service.IsUnifiedTunnelEnabledForChannel(id) {
		common.ApiErrorMsg(c, "VPNGate + Psiphon is not enabled for this channel")
		return
	}
	sel, rotErr := service.RotateUnifiedAnonTunnel(id, nil, "")
	if rotErr != nil {
		// If Psiphon is unavailable/absent, attempt refreshing VPNGate feed & slot 0 gracefully
		vgAfter, vgErr := service.RefreshVPNGatePoolFeed(c.Request.Context())
		if vgErr == nil && vgAfter.ActiveSlots > 0 {
			if retrySel, retryErr := service.RotateUnifiedAnonTunnel(id, nil, ""); retryErr == nil {
				sel = retrySel
				rotErr = nil
			}
		}
	}
	if rotErr != nil {
		common.ApiErrorMsg(c, rotErr.Error())
		return
	}
	if sel != nil && sel.Release != nil {
		sel.Release()
	}
	st := service.GetPsiphonStatus(id)
	vgStatus := service.GetVPNGatePoolStatus()
	proxyURL := ""
	provider := "psiphon"
	ip := st.EgressIP
	if sel != nil {
		proxyURL = sel.ProxyURL
		provider = sel.Provider
		if sel.EgressIP != "" {
			ip = sel.EgressIP
		}
	}
	model.RecordProxyPoolEvent(id, -1, 0, proxyURL, "psiphon_rotate", fmt.Sprintf("Rotated VPNGate + Psiphon exit (provider=%s, ip=%s)", provider, ip))
	common.ApiSuccess(c, gin.H{
		"channel_id": id,
		"proxy_url":  proxyURL,
		"provider":   provider,
		"psiphon":    st,
		"vpngate":    vgStatus,
	})
}

func RefreshVPNGateFeed(c *gin.Context) {
	status, err := service.RefreshVPNGatePoolFeed(c.Request.Context())
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	common.ApiSuccess(c, status)
}

func RefreshVPNGateSlot(c *gin.Context) {
	idx, err := strconv.Atoi(c.Param("index"))
	if err != nil || idx < 0 {
		common.ApiErrorMsg(c, "invalid slot index")
		return
	}
	status := service.RefreshVPNGateSlot(idx)
	common.ApiSuccess(c, status)
}

// ClearProxyPoolEvents deletes the proxy event log of one channel from the
// database; the /events route clears the entire table.
func ClearProxyPoolEvents(c *gin.Context) {
	channelID := 0
	if raw := c.Param("id"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 {
			common.ApiErrorMsg(c, "invalid channel id")
			return
		}
		channelID = parsed
	}
	deleted, err := model.DeleteProxyPoolEvents(channelID)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"deleted": deleted, "channel_id": channelID})
}

// ListProxySources exposes the configured public inventory feeds, the hourly
// refresh switch and the result of the last sweep.
func ListProxySources(c *gin.Context) {
	sources := service.DefaultProxySources()
	items := make([]map[string]any, 0, len(sources))
	for _, source := range sources {
		items = append(items, map[string]any{
			"name":   source.Name,
			"url":    source.URL,
			"format": source.Format,
			"github": source.Feed != "",
		})
	}
	last, hasRun := service.LastProxySourceRefresh()
	common.ApiSuccess(c, gin.H{
		"enabled": service.ProxySourceRefreshEnabled(),
		"sources": items,
		"last":    last,
		"has_run": hasRun,
	})
}

// RefreshProxySourceInventory runs one inventory sweep immediately instead of
// waiting for the hourly tick. Only one sweep runs at a time.
func RefreshProxySourceInventory(c *gin.Context) {
	common.ApiSuccess(c, service.RefreshProxySources(c.Request.Context()))
}

func splitKeyLines(raw string) []string {
	lines := strings.Split(raw, "\n")
	keys := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		keys = append(keys, trimmed)
	}
	return keys
}

func ceilDiv(a, b int) int {
	if b <= 0 {
		return 0
	}
	if a%b == 0 {
		return a / b
	}
	return a/b + 1
}

// DeleteAllProxyPoolProxies removes the entire proxy pool in one operation:
// every assignment is cleared and every proxy row is deleted. The caller is
// expected to have confirmed with the user first - there is no undo.
func DeleteAllProxyPoolProxies(c *gin.Context) {
	var count int64
	if err := model.DB.Model(&model.ProxyPoolProxy{}).Count(&count).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	if err := model.DeleteAllProxyPoolAssignments(); err != nil {
		common.ApiError(c, err)
		return
	}
	deleted, err := model.DeleteAllProxyPoolProxies()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	model.RecordProxyPoolEvent(0, -1, 0, "", "clear_all", fmt.Sprintf("Deleted all %d proxies and cleared all pool assignments", deleted))
	common.ApiSuccess(c, gin.H{
		"deleted": deleted,
	})
}

// StartManagedTor starts the managed tor transport: an unprivileged tor
// process with a local SOCKS5 port, verified public egress, and a proxy-pool
// row that the existing assign/rebalance machinery can bind to anonymous
// channels. No privileged mode, host networking or new container is involved.
func StartManagedTor(c *gin.Context) {
	status, err := service.StartTorRuntime(c.Request.Context())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, status)
}

// StopManagedTor stops the managed tor transport and removes its pool row so
// no channel keeps routing through a dead endpoint.
func StopManagedTor(c *gin.Context) {
	if _, err := service.StopTorRuntime(); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, service.GetTorRuntimeStatus())
}

// GetManagedTorStatus reports the managed tor transport state.
func GetManagedTorStatus(c *gin.Context) {
	common.ApiSuccess(c, service.GetTorRuntimeStatus())
}
