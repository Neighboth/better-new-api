package controller

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
)

var studioReferenceRoot = filepath.Join("uploads", "videos")
var fetchStudioReference = service.FetchStudioReference

func normalizeStudioRequestMedia(c *gin.Context, req *relaycommon.TaskSubmitReq, mode string) error {
	return prepareStudioMedia(c, req, mode, true)
}

// Save validated URLs before the next fallible step. Only the first pass owns
// recreate inputs; optimizer additions belong to the effective details alone.
func prepareStudioMedia(c *gin.Context, req *relaycommon.TaskSubmitReq, mode string, original bool) (resultErr error) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Second)
	defer cancel()
	request := c.Request
	c.Request = request.WithContext(ctx)
	defer func() { c.Request = request }()
	flat := metadataReferenceImages(req.Metadata)
	images, audio, video := referenceCounts(req.Metadata, flat)
	if images < 0 || audio < 0 || video < 0 || images > len(flat) || audio > len(flat)-images || video != len(flat)-images-audio {
		return fmt.Errorf("reference counts do not match the submitted media")
	}
	if raw, exists := req.Metadata["reference_images"]; exists && raw != nil {
		length := -1
		switch list := raw.(type) {
		case []string:
			length = len(list)
		case []interface{}:
			length = len(list)
		}
		if length != len(flat) {
			return fmt.Errorf("invalid Studio reference list")
		}
	}
	// Hard bounds also protect unconfigured models and URL fetch fan-out.
	if len(flat) > 50 || len(req.Images) > 50 {
		return fmt.Errorf("too many Studio references")
	}
	cache := map[string]string{}
	var created []string
	defer func() {
		if resultErr != nil {
			cleanupUnusedStudioReferences(c.GetInt("id"), created)
		}
	}()
	normalize := func(raw, kind string) (string, error) {
		if raw == "" {
			return "", nil
		}
		key := kind + "\x00" + raw
		if saved, ok := cache[key]; ok {
			return saved, nil
		}
		saved, err := normalizeStudioReference(c, req.Model, mode, raw, kind, &created)
		if err == nil {
			cache[key] = saved
		}
		return saved, err
	}
	for i, raw := range flat {
		kind := "image"
		if i >= images {
			kind = "audio"
		}
		if i >= images+audio {
			kind = "video"
		}
		saved, err := normalize(raw, kind)
		if err != nil {
			return err
		}
		flat[i] = saved
	}
	if req.Metadata == nil {
		req.Metadata = map[string]interface{}{}
	}
	if len(flat) > 0 {
		req.Metadata["reference_images"] = flat
	}
	for alias, key := range map[string]string{"startFrame": "start_frame", "endFrame": "end_frame"} {
		if raw, exists := req.Metadata[alias]; exists {
			value, valid := raw.(string)
			if !valid {
				return fmt.Errorf("invalid Studio frame URL")
			}
			if canonical, exists := req.Metadata[key]; exists {
				text, valid := canonical.(string)
				if !valid || text != value {
					return fmt.Errorf("conflicting Studio frame fields")
				}
			}
			req.Metadata[key] = raw
			delete(req.Metadata, alias)
		}
	}
	sourceKind := "image"
	if mode == "video" && strings.EqualFold(metadataStringValue(req.Metadata, "operation"), "edit") {
		sourceKind = "video"
	}
	for key, kind := range map[string]string{"start_frame": "image", "end_frame": "image", "image_url": sourceKind, "source": sourceKind, "input_video": "video", "video_url": "video"} {
		if raw, exists := req.Metadata[key]; exists {
			value, ok := raw.(string)
			if !ok {
				return fmt.Errorf("invalid Studio media URL")
			}
			saved, err := normalize(value, kind)
			if err != nil {
				return err
			}
			req.Metadata[key] = saved
		}
	}
	var err error
	req.InputReference, err = normalize(req.InputReference, sourceKind)
	if err != nil {
		return err
	}
	req.Image, err = normalize(req.Image, "image")
	if err != nil {
		return err
	}
	for i, raw := range req.Images {
		req.Images[i], err = normalize(raw, "image")
		if err != nil {
			return err
		}
	}
	if !c.GetBool("studio_generation_worker") {
		return nil
	}
	media := map[string]interface{}{}
	if len(flat) > 0 {
		media["referenceImages"] = flat[:images]
		media["referenceAudios"] = flat[images : images+audio]
		media["referenceVideos"] = flat[images+audio:]
	}
	for key, target := range map[string]string{"start_frame": "startFrame", "end_frame": "endFrame"} {
		if frame := metadataStringValue(req.Metadata, key); frame != "" {
			media[target] = frame
		}
	}
	source := req.InputReference
	for _, key := range []string{"image_url", "source", "input_video", "video_url"} {
		if source != "" {
			break
		}
		source = metadataStringValue(req.Metadata, key)
		if key == "input_video" || key == "video_url" {
			sourceKind = "video"
		}
	}
	if source == "" && req.Image != "" {
		source, sourceKind = req.Image, "image"
	}
	if source != "" {
		media["sourceMedia"] = map[string]string{"url": source, "type": sourceKind, "name": ""}
	}
	if len(req.Images) > 0 {
		media["referenceImages"] = append(append([]string{}, flat[:images]...), req.Images...)
	}
	if len(media) == 0 {
		return nil
	}
	overlay := model.StudioItemOverlay{ExistingOnly: true, Media: media, OriginalInputs: original}
	if err := model.OverlayStudioItem(c.GetInt("id"), metadataStringValue(req.Metadata, "studio_item_id"), overlay, time.Now().Unix()); err != nil {
		return errors.New("could not save Studio reference media")
	}
	return nil
}

// UploadStudioReference stores one bounded Studio reference file and returns a
// public same-site URL, so generation requests carry a URL instead of base64.
func UploadStudioReference(c *gin.Context) {
	userID := c.GetInt("id")
	if userID <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "authentication required"})
		return
	}
	mode, modelName := c.Query("mode"), c.Query("model")
	if mode != "" && mode != "image" && mode != "video" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid Studio mode"})
		return
	}
	limits := operation_setting.ReferenceFileLimits{}
	if modelName != "" {
		if mode == "" {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Studio mode is required with a model"})
			return
		}
		configured := service.FindMediaModel(mode, modelName)
		if configured == nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "unknown Studio model"})
			return
		}
		limits = configured.ReferenceFileLimits
	}
	var bodyLimit int64
	anyAllowed := false
	for format := range service.StudioReferenceFormats {
		if !limits.AllowsFormat(format) {
			continue
		}
		anyAllowed = true
		limit, err := service.StudioReferenceLimitBytes(limits, format)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
		if limit > bodyLimit {
			bodyLimit = limit
		}
	}
	if !anyAllowed {
		c.JSON(http.StatusUnsupportedMediaType, gin.H{"success": false, "message": "no reference format is allowed for the selected model"})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, bodyLimit+(64<<10))
	defer func() {
		if c.Request.MultipartForm != nil {
			_ = c.Request.MultipartForm.RemoveAll()
		}
	}()
	fileHeader, err := c.FormFile("file")
	if err != nil || fileHeader == nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"success": false, "message": "reference upload exceeds the selected model's MiB limit"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "reference upload is missing or exceeds the server limit"})
		return
	}

	format := strings.TrimPrefix(strings.ToLower(filepath.Ext(fileHeader.Filename)), ".")
	fileType, supported := service.StudioReferenceFormats[format]
	if !supported {
		c.JSON(http.StatusUnsupportedMediaType, gin.H{"success": false, "message": "unsupported Studio reference file type"})
		return
	}
	if !limits.AllowsFormat(format) {
		c.JSON(http.StatusUnsupportedMediaType, gin.H{"success": false, "message": "reference file format is not allowed for the selected model"})
		return
	}
	limit, err := service.StudioReferenceLimitBytes(limits, format)
	if err != nil || fileHeader.Size <= 0 || fileHeader.Size > limit {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"success": false, "message": studioReferenceLimitError(limit).Error()})
		return
	}
	declaredType, _, _ := mime.ParseMediaType(fileHeader.Header.Get("Content-Type"))
	if declaredType != "" && declaredType != "application/octet-stream" && declaredType != fileType.MIME && !(format == "wav" && (declaredType == "audio/wave" || declaredType == "audio/x-wav")) {
		c.JSON(http.StatusUnsupportedMediaType, gin.H{"success": false, "message": "reference file type does not match its extension"})
		return
	}
	source, err := fileHeader.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "could not read reference file"})
		return
	}
	defer source.Close()
	path, err := storeStudioReference(userID, source, format, limit)
	if err != nil {
		var storage *studioStorageError
		if errors.As(err, &storage) {
			common.SysError(fmt.Sprintf("studio reference storage failed for user %d during %s: %v", userID, storage.op, storage.err))
			status, message := studioReferenceStorageResponse(storage.err)
			c.JSON(status, gin.H{"success": false, "message": message})
			return
		}
		if errors.Is(err, errStudioReferenceSize) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"success": false, "message": err.Error()})
			return
		}
		c.JSON(http.StatusUnsupportedMediaType, gin.H{"success": false, "message": errStudioReferenceContent.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"url": siteBaseURL(c) + path, "kind": fileType.Kind}})
}

var (
	errStudioReferenceContent = errors.New("reference file content is not supported")
	errStudioReferenceSize    = errors.New("reference file exceeds the selected model's size limit")
)

// studioReferenceLimitLabel renders a byte limit as a short MiB label.
func studioReferenceLimitLabel(limit int64) string {
	label := strconv.FormatFloat(float64(limit)/float64(1<<20), 'f', 2, 64)
	label = strings.TrimRight(strings.TrimRight(label, "0"), ".")
	return label + " MiB"
}

func studioReferenceLimitError(limit int64) error {
	return fmt.Errorf("%w (%s)", errStudioReferenceSize, studioReferenceLimitLabel(limit))
}

// StudioReferenceSizeLimitMessage is stored as the Studio generation error so
// the console can translate the exact template (limit included) for the
// reader's language.
func StudioReferenceSizeLimitMessage(limit int64) string {
	return fmt.Sprintf("Studio reference exceeds the selected model's size limit (%s)", studioReferenceLimitLabel(limit))
}

// studioStorageError keeps the public message stable while preserving the
// filesystem cause for server logs, so a failed upload can be diagnosed as
// permissions, read-only mount, disk space or another storage fault.
type studioStorageError struct {
	op  string
	err error
}

func (e *studioStorageError) Error() string { return "could not store reference file" }

func (e *studioStorageError) Unwrap() error { return e.err }

func studioReferenceStorageResponse(err error) (int, string) {
	switch {
	case errors.Is(err, fs.ErrPermission):
		return http.StatusInternalServerError, "Studio reference storage is not writable. Ask an administrator to check the storage permissions."
	case errors.Is(err, syscall.ENOSPC):
		return http.StatusInsufficientStorage, "Studio reference storage is full. Ask an administrator to free disk space."
	case errors.Is(err, syscall.EROFS):
		return http.StatusInternalServerError, "Studio reference storage is read-only. Ask an administrator to check the storage mount."
	default:
		return http.StatusInternalServerError, "The reference file could not be saved. Ask an administrator to check the server logs."
	}
}

// Streams to a new immutable file, retaining at most a sniff buffer in memory.
// The full byte cap applies even when a length header is absent or dishonest.
func storeStudioReference(userID int, source io.Reader, format string, limit int64) (string, error) {
	reader := bufio.NewReader(source)
	header, _ := reader.Peek(512)
	if !service.StudioReferenceContentMatches(format, header) {
		return "", errStudioReferenceContent
	}
	var randomID [16]byte
	if _, err := rand.Read(randomID[:]); err != nil {
		return "", &studioStorageError{op: "generate file name", err: err}
	}
	userDir := filepath.Join(studioReferenceRoot, strconv.Itoa(userID))
	if err := service.EnsureWritableStorageDir(userDir); err != nil {
		return "", &studioStorageError{op: "prepare directory", err: err}
	}
	name := "studio-ref-" + hex.EncodeToString(randomID[:]) + "." + format
	path := filepath.Join(userDir, name)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", &studioStorageError{op: "create file", err: err}
	}
	written, copyErr := io.Copy(file, io.LimitReader(reader, limit+1))
	closeErr := file.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(path)
		return "", &studioStorageError{op: "write file", err: errors.Join(copyErr, closeErr)}
	}
	if written > limit || written == 0 {
		_ = os.Remove(path)
		if written > limit {
			return "", studioReferenceLimitError(limit)
		}
		return "", errStudioReferenceSize
	}
	return fmt.Sprintf("/uploads/videos/%d/%s", userID, name), nil
}

// Remote media is snapshotted, not just HEAD-checked and then re-fetched by a
// provider. This prevents a URL changing size/content after validation.
func normalizeStudioReference(c *gin.Context, modelName, mode, raw, kind string, created *[]string) (string, error) {
	limits := operation_setting.ReferenceFileLimits{}
	if configured := service.FindMediaModel(mode, modelName); configured != nil {
		limits = configured.ReferenceFileLimits
	}
	u, err := url.Parse(raw)
	if c.GetInt("id") <= 0 || err != nil || len(raw) > 8192 || u.User != nil || u.Opaque != "" || (u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("invalid Studio reference URL")
	}
	base, _ := url.Parse(siteBaseURL(c))
	local := u.Host == "" || (base != nil && strings.EqualFold(u.Host, base.Host) && u.Scheme == base.Scheme)
	format := strings.TrimPrefix(strings.ToLower(filepath.Ext(u.Path)), ".")
	if local {
		prefix := fmt.Sprintf("/uploads/videos/%d/", c.GetInt("id"))
		name := strings.TrimPrefix(u.Path, prefix)
		if !strings.HasPrefix(u.Path, prefix) || name == "" || name != filepath.Base(name) || strings.ContainsAny(name, `/\`) || u.RawQuery != "" || u.Fragment != "" {
			return "", fmt.Errorf("Studio reference is not an owned upload")
		}
		info, ok := service.StudioReferenceFormats[format]
		if !ok || info.Kind != kind {
			return "", fmt.Errorf("Studio reference type does not match its declared kind")
		}
		if !limits.AllowsFormat(format) {
			return "", fmt.Errorf("Studio reference format is not allowed for the selected model")
		}
		limit, err := service.StudioReferenceLimitBytes(limits, format)
		if err != nil {
			return "", err
		}
		path := filepath.Join(studioReferenceRoot, strconv.Itoa(c.GetInt("id")), name)
		stat, err := os.Lstat(path)
		if err != nil || !stat.Mode().IsRegular() {
			return "", fmt.Errorf("Studio reference is missing")
		}
		if stat.Size() <= 0 {
			return "", fmt.Errorf("Studio reference is empty")
		}
		if stat.Size() > limit {
			return "", fmt.Errorf("%s", StudioReferenceSizeLimitMessage(limit))
		}
		file, err := os.Open(path)
		if err != nil {
			return "", fmt.Errorf("could not read Studio reference")
		}
		defer file.Close()
		header := make([]byte, 512)
		n, _ := file.Read(header)
		if !service.StudioReferenceContentMatches(format, header[:n]) {
			return "", fmt.Errorf("Studio reference content is not supported")
		}
		return siteBaseURL(c) + u.EscapedPath(), nil
	}
	if info, ok := service.StudioReferenceFormats[format]; ok && info.Kind == kind && !limits.AllowsFormat(format) {
		return "", fmt.Errorf("Studio reference format is not allowed for the selected model")
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	response, err := fetchStudioReference(ctx, raw)
	if err != nil {
		return "", fmt.Errorf("Studio reference URL could not be fetched safely")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Studio reference server returned HTTP %d; no retry was attempted", response.StatusCode)
	}
	if _, ok := service.StudioReferenceFormats[format]; !ok {
		contentType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
		// Stable ordering for aliases such as jpg/jpeg. Prefer an alias the
		// selected model actually allows when the URL has no extension.
		resolved := false
		disallowedOnly := false
		for _, candidate := range []string{"png", "jpg", "jpeg", "webp", "gif", "mp4", "webm", "mov", "mp3", "wav", "ogg", "m4a"} {
			info := service.StudioReferenceFormats[candidate]
			if info.Kind != kind || info.MIME != contentType {
				continue
			}
			if !limits.AllowsFormat(candidate) {
				disallowedOnly = true
				continue
			}
			format = candidate
			resolved = true
			break
		}
		if !resolved && disallowedOnly {
			return "", fmt.Errorf("Studio reference format is not allowed for the selected model")
		}
	}
	info, ok := service.StudioReferenceFormats[format]
	if !ok || info.Kind != kind {
		return "", fmt.Errorf("Studio reference type does not match its declared kind")
	}
	if !limits.AllowsFormat(format) {
		return "", fmt.Errorf("Studio reference format is not allowed for the selected model")
	}
	limit, err := service.StudioReferenceLimitBytes(limits, format)
	if err != nil {
		return "", err
	}
	if response.ContentLength > limit {
		return "", fmt.Errorf("%s", StudioReferenceSizeLimitMessage(limit))
	}
	path, err := storeStudioReference(c.GetInt("id"), response.Body, format, limit)
	if err != nil {
		return "", err
	}
	*created = append(*created, path)
	return siteBaseURL(c) + path, nil
}
