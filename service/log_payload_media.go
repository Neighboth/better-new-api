package service

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

var payloadMediaIDRE = regexp.MustCompile(`^[a-f0-9]{32}$`)

func safePayloadMediaName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	var out strings.Builder
	for _, r := range name {
		if r >= ' ' && r != '"' && r != '\x7f' {
			out.WriteRune(r)
		}
		if out.Len() >= 96 {
			break
		}
	}
	if out.Len() == 0 {
		return "media"
	}
	return sanitizePayloadText(out.String())
}

func payloadMediaContentType(declared string, data []byte) (string, string) {
	if len(data) == 0 {
		return "", ""
	}
	declared, _, _ = mime.ParseMediaType(declared)
	sniffed := http.DetectContentType(data)
	if sniffed == "audio/wave" || sniffed == "audio/x-wav" {
		sniffed = "audio/wav"
	}
	if len(data) >= 12 && bytes.Equal(data[4:8], []byte("ftyp")) {
		sniffed = "video/mp4"
		if declared == "audio/mp4" {
			sniffed = "audio/mp4"
		}
	}
	if sniffed == "video/webm" && (declared == "audio/webm" || declared == "audio/ogg") {
		sniffed = "audio/webm"
	}
	if len(data) >= 4 && bytes.Equal(data[:4], []byte("fLaC")) {
		sniffed = "audio/flac"
	}
	switch sniffed {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return sniffed, "image"
	case "audio/wav", "audio/mpeg", "audio/ogg", "application/ogg", "audio/mp4", "audio/webm", "audio/flac", "audio/aac":
		if sniffed == "application/ogg" {
			sniffed = "audio/ogg"
		}
		return sniffed, "audio"
	case "video/mp4", "video/webm", "video/quicktime":
		return sniffed, "video"
	case "application/pdf":
		return sniffed, "file" // Download only, never embedded as active content.
	}
	return "", ""
}

func openLogPayloadRoot(create bool) (*os.Root, error) {
	working, err := os.OpenRoot(".")
	if err != nil {
		return nil, err
	}
	defer working.Close()
	if create {
		if err := working.MkdirAll(logPayloadDir, 0o700); err != nil {
			return nil, err
		}
	}
	for _, path := range []string{"uploads", logPayloadDir} {
		info, err := working.Lstat(path)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("unsafe payload directory")
		}
	}
	return working.OpenRoot(logPayloadDir)
}

func writeLogPayloadJSON(destination string, data []byte) error {
	root, err := openLogPayloadRoot(true)
	if err != nil {
		return err
	}
	defer root.Close()
	relative, err := filepath.Rel(logPayloadDir, destination)
	if err != nil || !filepath.IsLocal(relative) || len(data) > logPayloadStoredMaxBytes {
		return errors.New("invalid payload cache")
	}
	if err := root.MkdirAll(filepath.Dir(relative), 0o700); err != nil {
		return err
	}
	temporary := relative + "." + strings.ReplaceAll(common.GetUUID(), "-", "") + ".tmp"
	file, err := root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer root.Remove(temporary)
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return root.Rename(temporary, relative)
}

func logPayloadMediaPath(requestID, assetID string) string {
	sum := sha256.Sum256([]byte(requestID))
	return filepath.Join("_media", hex.EncodeToString(sum[:]), assetID+".bin")
}

func writeLogPayloadMedia(requestID, assetID string, data []byte) error {
	if requestID == "" || !payloadMediaIDRE.MatchString(assetID) || len(data) > LogPayloadAssetMaxBytes {
		return errors.New("invalid payload media")
	}
	root, err := openLogPayloadRoot(true)
	if err != nil {
		return err
	}
	defer root.Close()
	path := logPayloadMediaPath(requestID, assetID)
	if err := root.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	file, err := root.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		_ = root.Remove(path)
		return errors.New("payload media storage failed")
	}
	return nil
}

// OpenLogPayloadMedia must only be called after authorizing the owning log and
// selecting this media entry from its persisted manifest. No path is caller supplied.
func OpenLogPayloadMedia(requestID string, asset LogPayloadMedia) (*os.File, error) {
	if !payloadMediaIDRE.MatchString(asset.ID) || asset.Status != "retained" || asset.Size <= 0 || asset.Size > LogPayloadAssetMaxBytes {
		return nil, os.ErrNotExist
	}
	root, err := openLogPayloadRoot(false)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	path := logPayloadMediaPath(requestID, asset.ID)
	info, err := root.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 {
		return nil, os.ErrNotExist
	}
	file, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	info, err = file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != asset.Size {
		file.Close()
		return nil, os.ErrNotExist
	}
	return file, nil
}

func openOwnedPayloadMedia(userID int, raw string) (io.ReadCloser, string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, "", errors.New("invalid media URL")
	}
	if u.IsAbs() {
		// FetchStudioReference also rejects userinfo, unsafe ports, private IPs,
		// DNS rebinding, proxy overrides and insecure TLS settings.
		if err := validateWebpageRenderURL(raw); err != nil {
			return nil, "", err
		}
		return nil, "", nil
	}
	prefix := fmt.Sprintf("/uploads/videos/%d/", userID)
	if userID <= 0 || u.Host != "" || u.RawQuery != "" || u.Fragment != "" || !strings.HasPrefix(u.Path, prefix) {
		return nil, "", os.ErrPermission
	}
	name := strings.TrimPrefix(u.Path, prefix)
	if name == "" || name != filepath.Base(name) || strings.ContainsAny(name, "/\\:") || name == "." || name == ".." {
		return nil, "", os.ErrPermission
	}
	working, err := os.OpenRoot(".")
	if err != nil {
		return nil, "", err
	}
	defer working.Close()
	for _, path := range []string{"uploads", filepath.Join("uploads", "videos"), filepath.Join("uploads", "videos", strconv.Itoa(userID))} {
		info, err := working.Lstat(path)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, "", os.ErrPermission
		}
	}
	root, err := working.OpenRoot(filepath.Join("uploads", "videos", strconv.Itoa(userID)))
	if err != nil {
		return nil, "", err
	}
	defer root.Close()
	file, err := root.Open(name)
	if err != nil {
		return nil, "", err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > LogPayloadAssetMaxBytes {
		file.Close()
		return nil, "", os.ErrPermission
	}
	return file, mime.TypeByExtension(filepath.Ext(name)), nil
}

// DiscardRelayLogPayloadCapture releases private assets when no persistence
// job is enqueued (for example, a canceled empty relay). Do not use after enqueue.
func DiscardRelayLogPayloadCapture(capture *RelayLogPayloadCapture) {
	discardLogPayloadCapture(capture)
}

func discardLogPayloadCapture(capture *RelayLogPayloadCapture) {
	if capture == nil {
		return
	}
	root, err := openLogPayloadRoot(false)
	if err != nil {
		return
	}
	defer root.Close()
	for _, asset := range capture.Media {
		if payloadMediaIDRE.MatchString(asset.ID) {
			_ = root.Remove(logPayloadMediaPath(capture.requestID, asset.ID))
		}
	}
}
