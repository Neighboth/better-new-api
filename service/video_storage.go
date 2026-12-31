package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	operation_setting "github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"

	"github.com/QuantumNous/new-api/setting/system_setting"
)

const (
	videoUploadsDir = "uploads/videos"
)

// ErrVideoStorageQuotaExceeded is returned by StoreVideoFromURL when the user
// is over their per-user video storage cap. The task poller fails the task
// rather than exposing an expiring upstream URL as a successful result.
var ErrVideoStorageQuotaExceeded = model.ErrVideoStorageQuotaExceeded

// VideoStorageError identifies the failing boundary without exposing signed
// provider URLs, proxy credentials, filesystem paths or database internals.
type VideoStorageError struct {
	Stage      string
	StatusCode int
	RetryAt    int64
	Cause      error
}

func (e *VideoStorageError) Unwrap() error { return e.Cause }

func (e *VideoStorageError) Error() string {
	switch e.Stage {
	case "quota":
		return "Video storage quota is full; free space in Storage before generating another video."
	case "size":
		return "The generated video exceeds the server asset size limit; ask an administrator to check the video storage settings."
	case "disk":
		return "The generated video could not be saved to disk; ask an administrator to check disk space and upload directory permissions."
	case "database":
		return "The generated video could not be recorded; ask an administrator to check database connectivity."
	case "proxy":
		return "The generated video could not be downloaded; ask an administrator to check the channel proxy configuration."
	case "url":
		return "The generated video URL was rejected; ask an administrator to check the provider URL and fetch protection settings."
	default:
		if errors.Is(e.Cause, context.DeadlineExceeded) {
			return "The generated video download timed out; ask an administrator to check outbound connectivity and download timeouts."
		}
		if e.StatusCode != 0 {
			return "The generated video download was rejected by the provider; ask an administrator to check provider access and rate limits."
		}
		return "The generated video download failed; ask an administrator to check outbound connectivity and provider availability."
	}
}

// videoStorageCauseClass reduces an underlying storage/download failure to a
// safe log token. Signed provider URLs and proxy credentials in url.Error must
// never reach the log line, so only the error class is reported.
func videoStorageCauseClass(stage string, err error) string {
	if err == nil {
		return "none"
	}
	switch {
	case errors.Is(err, fs.ErrPermission):
		return "permission_denied"
	case errors.Is(err, syscall.ENOSPC):
		return "no_space"
	case errors.Is(err, syscall.EROFS):
		return "read_only"
	case errors.Is(err, syscall.ENOTDIR):
		return "not_a_directory"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, io.ErrUnexpectedEOF):
		return "truncated"
	case stage == "disk":
		return "disk_other"
	case stage == "database":
		return "database_other"
	default:
		return "other"
	}
}

// VideoMaxQuotaBytes exposes the per-user cap for callers that render quota UI.
func VideoMaxQuotaBytes() int64 { return operation_setting.VideoStorageQuotaBytes() }

// VideoStorageStats reports the user's usage for the quota bar.
func VideoStorageStats(userID int) (used int64, limit int64, count int64, err error) {
	if userID <= 0 {
		return 0, 0, 0, errors.New("invalid user")
	}
	limit = operation_setting.VideoStorageQuotaBytes()
	used, err = model.ActiveVideoStorageBytes(userID)
	if err != nil {
		return 0, limit, 0, err
	}
	cnt, err := model.ActiveVideoStorageCount(userID)
	if err != nil {
		return used, limit, 0, err
	}
	return used, limit, cnt, nil
}

// CheckVideoStorageQuota reports whether the user already sits on their storage
// limit. Admins are exempt. Kept for callers that want the current state.
func CheckVideoStorageQuota(userID int) *types.NewAPIError {
	if model.IsAdmin(userID) {
		return nil
	}
	limit := operation_setting.VideoStorageQuotaBytes()
	used, err := model.ActiveVideoStorageBytes(userID)
	if err != nil {
		common.SysError("video storage usage query failed: " + err.Error())
		return nil // do not break generation on a metering failure
	}
	if used < limit {
		return nil
	}
	return types.NewErrorWithStatusCode(
		&VideoStorageError{Stage: "quota", Cause: ErrVideoStorageQuotaExceeded},
		types.ErrorCodeInsufficientUserQuota,
		http.StatusForbidden,
	)
}

// IsVideoStorageQuotaExhausted reports whether the user's server-side video
// storage is at or over the cap (admins are exempt).
func IsVideoStorageQuotaExhausted(userID int) bool {
	if model.IsAdmin(userID) {
		return false
	}
	limit := operation_setting.VideoStorageQuotaBytes()
	used, err := model.ActiveVideoStorageBytes(userID)
	if err != nil {
		common.SysError("video storage usage query failed: " + err.Error())
		return false // do not break generation on a metering failure
	}
	return used >= limit
}

// StoreVideoFromURL downloads an upstream media URL to local disk and records it
// against the user's quota. Returns the local public URL. A quota or storage
// failure is returned to the task poller; callers must not publish the
// short-lived upstream URL as a successful result.
func StoreVideoFromURL(ctx context.Context, userID int, taskID string, upstreamURL string, kind string) (string, error) {
	return StoreVideoFromURLForModel(ctx, userID, taskID, upstreamURL, kind, "")
}

// StoreVideoFromURLForModel downloads an upstream video, optionally burns in
// the site watermark (respecting model and user-group exemptions), and stores
// it under uploads/videos/<uid>/.
func StoreVideoFromURLForModel(ctx context.Context, userID int, taskID string, upstreamURL string, kind string, modelName string) (string, error) {
	return StoreVideoFromURLForModelWithProxy(ctx, userID, taskID, upstreamURL, kind, modelName, "")
}

// StoreVideoFromURLForModelWithProxy is the same as StoreVideoFromURLForModel
// but downloads through the channel proxy when one is configured. Providers
// such as Aepi serve outputs from hosts that can be unreachable (or blocked)
// from the gateway's own network. A failed proxied download must not go direct.
func StoreVideoFromURLForModelWithProxy(ctx context.Context, userID int, taskID string, upstreamURL string, kind string, modelName string, proxyURL string) (string, error) {
	asset := newVideoAsset(userID, taskID, kind, upstreamURL)
	if err := downloadVideoAsset(ctx, asset, upstreamURL, modelName, proxyURL, 0); err != nil {
		return "", err
	}
	path, publicURL := storedAssetLocation(userID, *asset)
	if err := asset.Record(VideoMaxQuotaBytes()); err != nil {
		_ = os.Remove(path)
		if errors.Is(err, ErrVideoStorageQuotaExceeded) {
			return "", err
		}
		return "", &VideoStorageError{Stage: "database", Cause: err}
	}
	return publicURL, nil
}

func newVideoAsset(userID int, taskID, kind, upstreamURL string) *model.VideoAsset {
	if kind == "" {
		kind = "video"
	}
	name := fmt.Sprintf("%d_%d_%s.%s", userID, time.Now().UnixNano(), common.GetRandomString(16), videoAssetExtFromURL(upstreamURL))
	now := time.Now().Unix()
	return &model.VideoAsset{UserId: userID, TaskId: taskID, FileName: name, Kind: kind, CreatedAt: now, ExpiresAt: now + int64(operation_setting.VideoRetentionDays())*86400}
}

// Only a fully written, closed and processed file receives the durable job's
// basename. Recovery can then reuse it after a crash before the DB commit.
func downloadVideoAsset(ctx context.Context, asset *model.VideoAsset, upstreamURL, modelName, proxyURL string, channelID int) error {
	userID := asset.UserId
	if userID <= 0 || upstreamURL == "" {
		return &VideoStorageError{Stage: "url"}
	}
	if !model.IsAdmin(userID) {
		used, err := model.ActiveVideoStorageBytes(userID)
		if err != nil {
			return &VideoStorageError{Stage: "database", Cause: err}
		}
		if used >= VideoMaxQuotaBytes() {
			return ErrVideoStorageQuotaExceeded
		}
	}

	if !IsHTTPOrHTTPS(upstreamURL) {
		return &VideoStorageError{Stage: "url"}
	}
	if err := ValidateSSRFProtectedFetchURL(upstreamURL); err != nil {
		return &VideoStorageError{Stage: "url", Cause: err}
	}
	maxBytes := min(operation_setting.VideoAssetMaxBytes(), int64(math.MaxInt64-1))
	// The GET supplies Content-Length and is still byte-capped while streaming.
	// A separate direct HEAD could consume the entire deadline before the actual
	// proxied download even began (and is unsupported by some signed endpoints).
	client := GetSSRFProtectedHTTPClient()
	if strings.TrimSpace(proxyURL) != "" {
		proxied, proxyErr := GetHttpClientWithProxy(proxyURL)
		if proxyErr != nil {
			return &VideoStorageError{Stage: "proxy", Cause: proxyErr}
		}
		client = proxied
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, upstreamURL, nil)
	if err != nil {
		return &VideoStorageError{Stage: "url", Cause: err}
	}
	req.Header.Set("User-Agent", "curl/8.4.0")
	if client == nil || client.Transport == nil {
		return &VideoStorageError{Stage: "proxy"}
	}
	guarded := *client
	guarded.Transport = providerProxyTransport{base: client.Transport, proxy: proxyURL, channelID: channelID}
	resp, err := guarded.Do(req)
	if err != nil {
		var limited *WebRateLimitError
		if errors.As(err, &limited) {
			return &VideoStorageError{Stage: "download", StatusCode: http.StatusTooManyRequests, RetryAt: time.Now().Unix() + limited.Seconds + 1}
		}
		return &VideoStorageError{Stage: "download", Cause: err}
	}
	defer resp.Body.Close()
	// Never switch identity/network paths after a rate limit or other failure.
	// There is no retry here, so Retry-After cannot be bypassed by direct fallback.
	if resp.StatusCode != http.StatusOK {
		failure := &VideoStorageError{Stage: "download", StatusCode: resp.StatusCode}
		if retry := resp.Header.Get("Retry-After"); retry != "" {
			failure.RetryAt = FetchRetryDeadline(retry, time.Now()).Unix() + 1
		}
		return failure
	}
	if resp.ContentLength > maxBytes {
		return &VideoStorageError{Stage: "size"}
	}

	dstPath, _ := storedAssetLocation(userID, *asset)
	partial := dstPath + ".part"
	mediaID := discordMediaIDForVideoTask(asset.TaskId, userID)
	if mediaID != "" {
		if err := model.JournalDiscordMediaFiles(mediaID, []string{dstPath, partial, partial + ".wm.mp4"}); err != nil {
			return &VideoStorageError{Stage: "database", Cause: err}
		}
	}
	dir := filepath.Dir(dstPath)
	if err := EnsureWritableStorageDir(dir); err != nil {
		return &VideoStorageError{Stage: "disk", Cause: err}
	}
	out, err := os.OpenFile(partial, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return &VideoStorageError{Stage: "disk", Cause: err}
	}
	defer os.Remove(partial)
	limited := io.LimitReader(resp.Body, maxBytes+1)
	written, copyErr := io.Copy(out, limited)
	if copyErr == nil && written > 0 && written <= maxBytes {
		copyErr = out.Sync()
	}
	closeErr := out.Close()
	if copyErr != nil {
		stage := "download"
		var diskErr *os.PathError
		if errors.As(copyErr, &diskErr) {
			stage = "disk"
		}
		return &VideoStorageError{Stage: stage, Cause: copyErr}
	}
	if closeErr != nil {
		return &VideoStorageError{Stage: "disk", Cause: closeErr}
	}
	if written > maxBytes {
		return &VideoStorageError{Stage: "size"}
	}
	if written == 0 || resp.ContentLength > 0 && written != resp.ContentLength {
		return &VideoStorageError{Stage: "download", Cause: io.ErrUnexpectedEOF}
	}
	if asset.Kind == "video" {
		if err := ApplyVideoWatermarkToFile(ctx, partial, userID, modelName); err != nil {
			return &VideoStorageError{Stage: "disk", Cause: err}
		}
	}
	info, err := os.Stat(partial)
	if err != nil || info.Size() == 0 {
		return &VideoStorageError{Stage: "disk", Cause: err}
	}
	if info.Size() > maxBytes {
		return &VideoStorageError{Stage: "size"}
	}
	if err := ctx.Err(); err != nil {
		return &VideoStorageError{Stage: "download", Cause: err}
	}
	commitRename := func() error { return os.Rename(partial, dstPath) }
	if mediaID != "" {
		err = model.FenceDiscordMediaFileWrite(mediaID, commitRename)
	} else {
		err = commitRename()
	}
	if err != nil {
		return &VideoStorageError{Stage: "disk", Cause: err}
	}
	asset.Size = info.Size()
	return nil
}

// WouldDeleteAllError is returned when freeing minBytes would delete the
// caller's entire stored library. The caller must confirm with the user
// (allowAll) before proceeding - the sweep must never wipe everything
// silently.
type WouldDeleteAllError struct {
	TotalBytes int64
	TotalCount int64
}

func (e *WouldDeleteAllError) Error() string {
	return fmt.Sprintf("freeing %d bytes would delete the entire stored library (%d items)", e.TotalBytes, e.TotalCount)
}

// DeleteOldestVideoAssets deletes the user's oldest stored videos until at least
// minBytes are freed (or none remain). It returns freed bytes, delete count and
// the public URLs of every removed file so callers can purge matching studio
// items from their lists. The stored video_assets rows and the studio_items rows
// referencing the same file are removed together - storage, history and the
// popup can never disagree again.
//
// It refuses to wipe the entire library unless allowAll is set - the caller is
// expected to confirm with the user first (see WouldDeleteAllError).
func DeleteOldestVideoAssets(userID int, minBytes int64, allowAll bool) (freed int64, deleted int, deletedURLs []string, err error) {
	if minBytes <= 0 {
		minBytes = 256 << 20
	}
	var totalBytes int64
	var totalCount int64
	if err := model.DB.Model(&model.VideoAsset{}).
		Where("user_id = ? AND deleted = ?", userID, false).
		Select("COALESCE(SUM(size), 0), COUNT(*)").
		Row().Scan(&totalBytes, &totalCount); err != nil {
		return 0, 0, nil, err
	}
	if totalCount == 0 {
		return 0, 0, nil, nil
	}
	if minBytes > totalBytes && !allowAll {
		return 0, 0, nil, &WouldDeleteAllError{TotalBytes: totalBytes, TotalCount: totalCount}
	}
	for {
		var asset model.VideoAsset
		err = model.DB.Where("user_id = ? AND deleted = ?", userID, false).
			Order("expires_at ASC, id ASC").
			First(&asset).Error
		if err != nil {
			// Nothing left to delete - report what was already removed.
			return freed, deleted, deletedURLs, nil
		}
		// storedAssetLocation resolves a stored asset to disk path and public URL.
		_, url := storedAssetLocation(userID, asset)
		fileName := asset.FileName
		if removeErr := removeStoredAssetFile(userID, asset); removeErr != nil {
			// Do not mark the row deleted or bill the user for space that is
			// still occupied - surface the failure instead.
			return freed, deleted, deletedURLs, fmt.Errorf("failed to delete the stored video %s: %w", fileName, removeErr)
		}
		if selectorErr := removeStudioItemsForFile(userID, fileName); selectorErr != nil {
			common.SysError(fmt.Sprintf("video storage: studio items for %s were not purged: %s", fileName, selectorErr.Error()))
		}
		if markerErr := model.DB.Model(&asset).Updates(map[string]interface{}{
			"deleted":        true,
			"deleted_reason": "user_delete",
		}).Error; markerErr != nil {
			return freed, deleted, deletedURLs, fmt.Errorf("failed to mark the stored video as deleted: %w", markerErr)
		}
		freed += asset.Size
		deleted++
		deletedURLs = append(deletedURLs, url)
		if freed >= minBytes {
			return freed, deleted, deletedURLs, nil
		}
	}
}

// storedAssetLocation resolves a stored asset to (diskPath, publicURL).
// Legacy rows with kind "merged" are treated like ordinary stored videos;
// files still sitting in the old uploads/merged bucket are removed
// best-effort during deletion.
func storedAssetLocation(userID int, asset model.VideoAsset) (diskPath string, publicURL string) {
	directory := fmt.Sprint(userID)
	return filepath.Join(videoUploadsDir, directory, asset.FileName), "/uploads/videos/" + directory + "/" + asset.FileName
}

// OpenTaskVideo is restricted to the exact active asset written by task polling.
func OpenTaskVideo(task *model.Task) (*os.File, error) {
	name := filepath.Base(task.PrivateData.ResultURL)
	if task.UserId <= 0 || !filepath.IsLocal(name) || strings.ContainsAny(name, `\/:`) || name == "." {
		return nil, os.ErrNotExist
	}
	var asset model.VideoAsset
	err := model.DB.Where("user_id = ? AND task_id IN ? AND file_name = ? AND kind = ? AND deleted = ? AND expires_at > ?",
		task.UserId, []string{task.TaskID, task.GetUpstreamTaskID()}, name, "video", false, time.Now().Unix()).First(&asset).Error
	if err != nil || asset.FileName != name || asset.TaskId != task.TaskID && asset.TaskId != task.GetUpstreamTaskID() {
		return nil, os.ErrNotExist
	}
	path, expected := storedAssetLocation(task.UserId, asset)
	if task.PrivateData.ResultURL != expected {
		return nil, os.ErrNotExist
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != asset.Size {
		return nil, os.ErrNotExist
	}
	return os.OpenInRoot(filepath.Dir(path), name)
}

// removeStoredAssetFile removes the primary stored file and, for legacy rows,
// the uploads/merged bucket as well. Missing files are never an error.
func removeStoredAssetFile(userID int, asset model.VideoAsset) error {
	path, _ := storedAssetLocation(userID, asset)
	removeErr := os.Remove(path)
	if removeErr != nil && !os.IsNotExist(removeErr) {
		return removeErr
	}
	if asset.Kind == "merged" {
		_ = os.Remove(filepath.Join("uploads", "merged", asset.FileName))
	}
	return nil
}

// removeStudioItemsForFile removes studio_items rows of the user whose payload
// references the given stored file name. Payloads embed /uploads/... URLs, so a
// LIKE on the file name (unique fingerprint suffix) finds them reliably.
func removeStudioItemsForFile(userID int, fileName string) error {
	needle := "%" + fileName + "%"
	return model.DB.Where("user_id = ? AND payload LIKE ?", userID, needle).
		Delete(&model.StudioItem{}).Error
}

func videoAssetExtFromURL(url string) string {
	lower := strings.ToLower(url)
	switch {
	case strings.Contains(lower, ".webm"):
		return "webm"
	case strings.Contains(lower, ".mov"):
		return "mov"
	case strings.Contains(lower, ".mkv"):
		return "mkv"
	default:
		return "mp4"
	}
}

// IsHTTPOrHTTPS reports whether the URL uses http or https.
func IsHTTPOrHTTPS(url string) bool {
	return strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://")
}

func StartVideoExpirySweeper() {
	go func() {
		for {
			sweepVideoAssets()
			time.Sleep(1 * time.Hour)
		}
	}()
}

func sweepVideoAssets() {
	now := time.Now().Unix()
	SweepDiscordMedia(now)
	theWarnBefore := operation_setting.VideoExpiryWarnDaysBefore()
	warnHorizon := now + int64(theWarnBefore)*86400

	var expiring []model.VideoAsset
	model.DB.Where("warn_sent = ? AND deleted = ? AND expires_at <= ? AND expires_at > ?", false, false, warnHorizon, now).
		Find(&expiring)
	for _, asset := range expiring {
		if discordVideoAsset(asset) {
			continue
		}
		sendVideoExpiryWarning(&asset)
		model.DB.Model(&asset).Update("warn_sent", true)
	}

	var expired []model.VideoAsset
	model.DB.Where("deleted = ? AND expires_at <= ?", false, now).
		Find(&expired)
	for _, asset := range expired {
		if discordVideoAsset(asset) {
			continue
		}
		_ = removeStoredAssetFile(asset.UserId, asset)
		if purgeErr := removeStudioItemsForFile(asset.UserId, asset.FileName); purgeErr != nil {
			common.SysError(fmt.Sprintf("video storage: studio items for %s were not purged: %s", asset.FileName, purgeErr.Error()))
		}
		model.DB.Model(&asset).Updates(map[string]interface{}{
			"deleted":        true,
			"deleted_reason": "expired",
		})
	}
}

// Discord assets use the stricter journal/ref-check lifecycle, not the legacy
// best-effort video sweeper (including failed deletion retries).
func discordVideoAsset(asset model.VideoAsset) bool {
	if !model.DB.Migrator().HasTable(&model.DiscordMedia{}) {
		return false
	}
	var count int64
	err := model.DB.Model(&model.DiscordMedia{}).Where("task_id = ? AND billing_user_id = ? AND site_user_id = 0", asset.TaskId, asset.UserId).Count(&count).Error
	return err != nil || count > 0
}

func sendVideoExpiryWarning(asset *model.VideoAsset) {
	cache, err := model.GetUserCache(asset.UserId)
	if err != nil || cache.Email == "" {
		common.SysLog(fmt.Sprintf("video expiry warning for asset %d: user %d has no email or cannot be read", asset.ID, asset.UserId))
		return
	}
	var userSetting dto.UserSetting
	lang := "en"
	if raw := strings.TrimSpace(cache.Setting); raw != "" {
		if err := common.Unmarshal([]byte(raw), &userSetting); err == nil && strings.TrimSpace(userSetting.Language) != "" {
			lang = NormalizeEmailLang(userSetting.Language)
		}
	}
	expiresAt := time.Unix(asset.ExpiresAt, 0).UTC().Format("2006-01-02")
	daysLeft := int((asset.ExpiresAt - time.Now().Unix() + 86399) / 86400)
	if daysLeft < 1 {
		daysLeft = 1
	}
	base := strings.TrimRight(system_setting.ServerAddress, "/")
	videoURL := base + "/uploads/videos/" + fmt.Sprint(asset.UserId) + "/" + asset.FileName
	subject, content := RenderEmail("video_expiry", lang, map[string]string{
		"username":   cache.Username,
		"file_name":  asset.FileName,
		"days_left":  fmt.Sprint(daysLeft),
		"video_url":  videoURL,
		"expires_at": expiresAt,
	})
	if err := common.SendEmailKind("video_expiry", "", asset.UserId, subject, cache.Email, content); err != nil {
		common.SysError(fmt.Sprintf("video expiry warning mail failed for user %d: %s", asset.UserId, err.Error()))
	}
}
