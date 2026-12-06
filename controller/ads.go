package controller

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// The surfaces where an ad of the installation may appear.
const (
	// AdSurfaceBlog is the blog of the site: the banners above and below a
	// post, the surface that the ads of the installation have always used.
	AdSurfaceBlog = "blog"
	// AdSurfaceConsole is the console of a signed-in user: the row of two ads
	// between the cards of the dashboard.
	AdSurfaceConsole = "console"
	// AdSurfacePopup is the large banner that opens over any page of the site
	// once per visit. It is the surface of a campaign that has to be seen: the
	// reader closes it with a skip button that the administrator may delay.
	AdSurfacePopup = "popup"
)

// Custom ad slots are stored in the CustomAds option as a JSON array:
// [{"id":"sponsor-1","image":"https://...","url":"https://...","placements":["blog","console"]}].
// IDs are admin-facing only (labels in the settings UI and impression logs).
//
// Placements lists the surfaces of an ad. An ad without a placement predates
// the field and belongs to the blog, which is where the ads of the installation
// used to appear: an upgrade of the panel never moves an existing ad.
//
// Popup surface: the popup renders a tall, very wide rectangle, while the blog
// and the console render a short, wide strip, so the images of the two shapes
// cannot be the same file. An ad that places itself on the popup carries a
// separate set of language-specific popup images; the blog and the console use
// Images.
type customAd struct {
	ID               string            `json:"id"`
	Image            string            `json:"image"`
	Images           map[string]string `json:"images,omitempty"`
	PopupImages      map[string]string `json:"popup_images,omitempty"`
	PopupSkipSeconds int               `json:"popup_skip_seconds,omitempty"`
	URL              string            `json:"url"`
	Placements       []string          `json:"placements,omitempty"`
}

// placementsOf returns the surfaces of an ad, with the legacy default applied.
func placementsOf(ad customAd) []string {
	if len(ad.Placements) == 0 {
		return []string{AdSurfaceBlog}
	}
	listed := make(map[string]bool, len(ad.Placements))
	for _, surface := range ad.Placements {
		listed[strings.ToLower(strings.TrimSpace(surface))] = true
	}
	// The surfaces come out in the order of the panel, so that two saves of the
	// same ad write the same document.
	surfaces := make([]string, 0, 3)
	for _, surface := range []string{AdSurfaceBlog, AdSurfaceConsole, AdSurfacePopup} {
		if listed[surface] {
			surfaces = append(surfaces, surface)
		}
	}
	if len(surfaces) == 0 {
		// An ad that names no known surface is not lost, it keeps the surface
		// that every ad of an older panel belongs to.
		return []string{AdSurfaceBlog}
	}
	return surfaces
}

// adOnSurface reports whether an ad belongs to a surface.
func adOnSurface(ad customAd, surface string) bool {
	for _, placement := range placementsOf(ad) {
		if placement == surface {
			return true
		}
	}
	return false
}

// adSurfaces returns the surfaces that the administrator enabled for the ads of
// the installation.
//
// The option holds a comma separated list. An empty or missing option means the
// installation has not limited the surfaces: an ad is then placed on a surface
// purely by its own placement list. This is the state of installations that
// never used the legacy per-surface toggles of the settings card.
func adSurfaces() []string {
	raw := common.OptionMap["AdsSurfaces"]
	if strings.TrimSpace(raw) == "" {
		return []string{AdSurfaceBlog, AdSurfaceConsole, AdSurfacePopup}
	}
	seen := make(map[string]bool, 3)
	surfaces := make([]string, 0, 3)
	for _, part := range strings.Split(raw, ",") {
		part = strings.ToLower(strings.TrimSpace(part))
		if part != AdSurfaceBlog && part != AdSurfaceConsole && part != AdSurfacePopup {
			continue
		}
		if seen[part] {
			continue
		}
		seen[part] = true
		surfaces = append(surfaces, part)
	}
	if len(surfaces) == 0 {
		return []string{AdSurfaceBlog}
	}
	return surfaces
}

// surfaceEnabled reports whether the administrator allows ads on a surface.
func surfaceEnabled(surface string) bool {
	for _, enabled := range adSurfaces() {
		if enabled == surface {
			return true
		}
	}
	return false
}

func adPopupSkipSeconds(ad customAd) int {
	if ad.PopupSkipSeconds < 0 {
		return 0
	}
	if ad.PopupSkipSeconds > 60 {
		return 60
	}
	return ad.PopupSkipSeconds
}

func getCustomAds() []customAd {
	raw := common.OptionMap["CustomAds"]
	if raw == "" {
		return nil
	}
	var ads []customAd
	if err := common.UnmarshalJsonStr(raw, &ads); err != nil {
		return nil
	}
	return ads
}

func parseAdsExemptGroups() map[string]bool {
	raw := strings.TrimSpace(common.OptionMap["AdsExemptGroups"])
	if raw == "" {
		return nil
	}
	groups := make(map[string]bool)
	if strings.HasPrefix(raw, "[") {
		var list []string
		if err := common.UnmarshalJsonStr(raw, &list); err == nil {
			for _, g := range list {
				if trimmed := strings.ToLower(strings.TrimSpace(g)); trimmed != "" {
					groups[trimmed] = true
				}
			}
			return groups
		}
	}
	for _, part := range strings.Split(raw, ",") {
		if trimmed := strings.ToLower(strings.TrimSpace(part)); trimmed != "" {
			groups[trimmed] = true
		}
	}
	return groups
}

func isCallerExemptFromAds(c *gin.Context) bool {
	if uid := c.GetInt("id"); uid > 0 {
		var users []int
		if common.UnmarshalJsonStr(common.OptionMap["AdsExemptUsers"], &users) == nil {
			for _, exempt := range users {
				if exempt == uid {
					return true
				}
			}
		}
	}
	exempt := parseAdsExemptGroups()
	if len(exempt) == 0 {
		return false
	}
	group := strings.ToLower(strings.TrimSpace(c.GetString("group")))
	if group == "" {
		if uid := c.GetInt("id"); uid > 0 {
			if g, err := model.GetUserGroup(uid, false); err == nil {
				group = strings.ToLower(strings.TrimSpace(g))
			}
		}
	}
	if group == "" {
		return false
	}
	return exempt[group]
}

// GetAdsStatus returns the public ad configuration of a surface.
//
// The page names the surface it draws (`blog` or `console`) and receives only
// the ads of that surface: an ad that the administrator put on the console is
// never drawn in a post and the other way round. A request without a surface
// reads the blog, so an old page of the site keeps working.
func GetAdsStatus(c *gin.Context) {
	surface := strings.ToLower(strings.TrimSpace(c.Query("surface")))
	switch surface {
	case AdSurfaceConsole, AdSurfacePopup:
	default:
		surface = AdSurfaceBlog
	}
	if isCallerExemptFromAds(c) {
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"data": gin.H{
				"enabled":           false,
				"surface":           surface,
				"surfaces":          adSurfaces(),
				"mode":              common.OptionMap["AdsMode"],
				"adsense_client_id": "",
				"adsense_slot_id":   "",
				"custom_ads":        []gin.H{},
				"exempt":            true,
			},
		})
		return
	}
	allowed := surfaceEnabled(surface)

	ads := make([]gin.H, 0)
	if allowed {
		for _, ad := range getCustomAds() {
			// Each surface draws its own images: the strip of the blog and
			// console is short and wide, the banner of the popup is a tall,
			// very wide rectangle, so an ad on the popup serves the images
			// that were uploaded for the popup when there are any, and falls
			// back to the shared set otherwise.
			images := ad.Images
			if surface == AdSurfacePopup && len(ad.PopupImages) > 0 {
				images = ad.PopupImages
			}
			effectiveImage := ad.Image
			if len(ad.PopupImages) > 0 && surface == AdSurfacePopup {
				effectiveImage = ""
			}
			if effectiveImage == "" && len(images) > 0 {
				if enImg, ok := images["en"]; ok && strings.TrimSpace(enImg) != "" {
					effectiveImage = strings.TrimSpace(enImg)
				} else {
					for _, img := range images {
						if strings.TrimSpace(img) != "" {
							effectiveImage = strings.TrimSpace(img)
							break
						}
					}
				}
			}
			if effectiveImage == "" || ad.URL == "" || !adOnSurface(ad, surface) {
				continue
			}
			adH := gin.H{
				"id":         ad.ID,
				"image":      effectiveImage,
				"url":        ad.URL,
				"placements": placementsOf(ad),
				// Seconds before the skip button of the popup ad becomes active.
				// Campaigns that need a different delay carry it on the ad.
				"popup_skip_seconds": adPopupSkipSeconds(ad),
			}
			if len(images) > 0 {
				adH["images"] = images
			}
			ads = append(ads, adH)
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"enabled":           common.OptionMap["AdsEnabled"] == "true" && allowed,
			"surface":           surface,
			"surfaces":          adSurfaces(),
			"mode":              common.OptionMap["AdsMode"],
			"adsense_client_id": common.OptionMap["AdSenseClientId"],
			"adsense_slot_id":   common.OptionMap["AdSenseSlotId"],
			"custom_ads":        ads,
		},
	})
}

// TrackAdImpression records one impression per shown ad into its own table.
func TrackAdImpression(c *gin.Context) {
	var req struct {
		ID       string `json:"id"`
		Referrer string `json:"referrer"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil || req.ID == "" {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "invalid id"})
		return
	}
	known := false
	adsense := false
	if req.ID == "adsense" {
		known = true
		adsense = true
	} else {
		for _, ad := range getCustomAds() {
			if ad.ID == req.ID {
				known = true
				break
			}
		}
	}
	if !known {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "unknown ad"})
		return
	}

	referrer := req.Referrer
	if referrer == "" {
		referrer = c.Request.Referer()
	}
	userAgent := c.Request.UserAgent()
	userId := c.GetInt("id")
	username := c.GetString("username")
	isMember := userId > 0

	model.RecordAdImpression(req.ID, adsense, c.ClientIP(), referrer, userAgent, isMember, userId, username)
	c.JSON(http.StatusOK, gin.H{"success": true})
}

type adImpressionRow struct {
	AdID        string
	IsAdsense   bool
	Impressions int64
	UniqueIPs   int64
}

func queryAdImpressionStats() ([]adImpressionRow, error) {
	var rows []adImpressionRow
	err := model.DB.Table("ad_impressions").
		Select("ad_id, MAX(is_adsense) as is_adsense, COUNT(*) as impressions, COUNT(DISTINCT ip) as unique_ips").
		Group("ad_id").
		Order("ad_id ASC").
		Scan(&rows).Error
	return rows, err
}

// GetAdImpressionStats returns impression counts per ad for the admin UI.
func GetAdImpressionStats(c *gin.Context) {
	rows, err := queryAdImpressionStats()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	items := make([]gin.H, 0, len(rows))
	var total int64
	for _, row := range rows {
		total += row.Impressions
		items = append(items, gin.H{
			"ad_id":       row.AdID,
			"is_adsense":  row.IsAdsense,
			"impressions": row.Impressions,
			"unique_ips":  row.UniqueIPs,
		})
	}

	// Fetch detailed recent logs
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}

	keyword := c.Query("keyword")
	adId := c.Query("ad_id")

	tx := model.DB.Model(&model.AdImpression{})
	if keyword != "" {
		like := "%" + keyword + "%"
		tx = tx.Where("ip LIKE ? OR referrer LIKE ? OR user_agent LIKE ? OR username LIKE ?", like, like, like, like)
	}
	if adId != "" {
		tx = tx.Where("ad_id = ?", adId)
	}

	var logsTotal int64
	tx.Count(&logsTotal)

	var recentLogs []model.AdImpression
	tx.Order("created_at DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&recentLogs)

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"items":      items,
			"total":      total,
			"logs":       recentLogs,
			"logs_total": logsTotal,
			"page":       page,
			"page_size":  pageSize,
		},
	})
}

// ClearAdImpressionStats deletes all recorded ad impressions.
func ClearAdImpressionStats(c *gin.Context) {
	if err := model.DB.Exec("DELETE FROM ad_impressions").Error; err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// DownloadAdImpressionsCSV exports raw impression rows as CSV for the admin.
func DownloadAdImpressionsCSV(c *gin.Context) {
	var logs []model.AdImpression
	if err := model.DB.Order("created_at DESC").Limit(100000).Find(&logs).Error; err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	var b strings.Builder
	b.WriteString("id,ad_id,is_adsense,ip,referrer,user_agent,is_member,user_id,username,created_at\n")
	for _, log := range logs {
		b.WriteString(strconv.FormatInt(log.Id, 10))
		b.WriteByte(',')
		b.WriteString(csvEscape(log.AdId))
		b.WriteByte(',')
		b.WriteString(strconv.FormatBool(log.IsAdsense))
		b.WriteByte(',')
		b.WriteString(csvEscape(log.Ip))
		b.WriteByte(',')
		b.WriteString(csvEscape(log.Referrer))
		b.WriteByte(',')
		b.WriteString(csvEscape(log.UserAgent))
		b.WriteByte(',')
		b.WriteString(strconv.FormatBool(log.IsMember))
		b.WriteByte(',')
		b.WriteString(strconv.Itoa(log.UserId))
		b.WriteByte(',')
		b.WriteString(csvEscape(log.Username))
		b.WriteByte(',')
		b.WriteString(log.CreatedAt.Format("2006-01-02 15:04:05"))
		b.WriteByte('\n')
	}
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="ad-impressions.csv"`)
	c.String(http.StatusOK, b.String())
}

func csvEscape(value string) string {
	// Neutralize CSV/Excel formula injection on user-controlled values.
	if len(value) > 0 {
		switch value[0] {
		case '=', '+', '-', '@', '\t', '\r':
			value = "'" + value
		}
	}
	if !strings.ContainsAny(value, `",`+"\n") {
		return value
	}
	return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
}

const maxAdImageUploadBytes = 10 * 1024 * 1024 // 10 MB

// UploadAdImage handles uploading an image file for custom ads.
func UploadAdImage(c *gin.Context) {
	file, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "No file uploaded: " + err.Error()})
		return
	}
	if file.Size <= 0 || file.Size > maxAdImageUploadBytes {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Image file must be under 10 MB"})
		return
	}

	ext := strings.ToLower(filepath.Ext(file.Filename))
	// Disallow .svg to prevent same-origin Stored XSS under /uploads/ads/.
	if ext != ".jpg" && ext != ".jpeg" && ext != ".png" && ext != ".webp" && ext != ".gif" {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Unsupported file format"})
		return
	}

	f, err := file.Open()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Failed to read file: " + err.Error()})
		return
	}
	defer f.Close()

	fileBytes, err := io.ReadAll(io.LimitReader(f, maxAdImageUploadBytes+1))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Failed to read file: " + err.Error()})
		return
	}
	if int64(len(fileBytes)) > maxAdImageUploadBytes {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Image file must be under 10 MB"})
		return
	}

	fileName := fmt.Sprintf("%d_%s%s", time.Now().UnixNano(), common.GetRandomString(6), ext)
	relPath := "uploads/ads/" + fileName

	now := common.GetTimestamp()
	mf := model.ManagedFile{
		Path:      relPath,
		Name:      fileName,
		IsDir:     false,
		Size:      int64(len(fileBytes)),
		Content:   fileBytes,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := model.DB.Create(&mf).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Failed to save image"})
		return
	}

	url := "/" + relPath
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    url,
	})
}

// CleanupUnusedAdImages compares stored CustomAds and removes any /uploads/ads/ files no longer referenced.
func CleanupUnusedAdImages(newCustomAdsJson string) {
	var newAds []customAd
	_ = common.UnmarshalJsonStr(newCustomAdsJson, &newAds)

	activeUploads := make(map[string]bool)
	for _, ad := range newAds {
		if strings.HasPrefix(ad.Image, "/uploads/ads/") {
			activeUploads[filepath.Base(ad.Image)] = true
		}
		for _, img := range ad.Images {
			if strings.HasPrefix(img, "/uploads/ads/") {
				activeUploads[filepath.Base(img)] = true
			}
		}
		for _, img := range ad.PopupImages {
			if strings.HasPrefix(img, "/uploads/ads/") {
				activeUploads[filepath.Base(img)] = true
			}
		}
	}

	// Clean up orphaned managed_files DB records under uploads/ads/.
	var dbFiles []model.ManagedFile
	if err := model.DB.Select("id", "name", "path").Where("path LIKE ?", "uploads/ads/%").Find(&dbFiles).Error; err == nil {
		for _, mf := range dbFiles {
			name := filepath.Base(mf.Path)
			if !activeUploads[name] {
				_ = model.DB.Where("id = ?", mf.Id).Delete(&model.ManagedFile{}).Error
			}
		}
	}

	uploadDir := filepath.Join("uploads", "ads")
	entries, err := os.ReadDir(uploadDir)
	if err != nil {
		return
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !activeUploads[name] {
			_ = os.Remove(filepath.Join(uploadDir, name))
		}
	}
}
