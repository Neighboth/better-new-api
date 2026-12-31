package service

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"gorm.io/gorm"
)

var (
	ErrUserArchiveBusy   = errors.New("a user archive is already being prepared or downloaded")
	ErrUserArchiveFormat = errors.New("unsupported user archive format")
	ErrUserArchiveLimit  = errors.New("user archive resource limit exceeded; no partial archive was produced")
	userArchiveSlot      = make(chan struct{}, 1)
)

type userArchiveLimits struct {
	maxBytes, maxPayloadBytes int64
	maxEntries                int
	deadline                  time.Duration
	tempParent                string
}

// UserArchive is a completed private file, never a live response stream. Close
// must be called after delivery, including on client disconnect. The slot is
// held through delivery so slow clients cannot accumulate completed archives.
type UserArchive struct {
	Path, Filename, ContentType string
	once                        sync.Once
	closeErr                    error
}

func (a *UserArchive) Close() error {
	if a == nil {
		return nil
	}
	a.once.Do(func() {
		a.closeErr = os.RemoveAll(filepath.Dir(a.Path))
		<-userArchiveSlot
	})
	return a.closeErr
}

func BuildUserArchive(ctx context.Context, userID int, format string) (*UserArchive, error) {
	return buildUserArchive(ctx, userID, format, userArchiveLimits{
		maxBytes: 2 << 30, maxPayloadBytes: 16 << 20, maxEntries: 100000,
		deadline: 20 * time.Minute,
	})
}

// The byte budget counts both the current uncompressed spool and the growing
// output, bounding temporary disk, including TAR and incompressible payloads.
// A separate cumulative input limit also bounds highly compressible exports.
type userArchiveBudget struct {
	ctx                 context.Context
	limit, disk, input  int64
	entries, maxEntries int
}

type userArchiveWriter struct {
	dst    io.Writer
	budget *userArchiveBudget
	input  bool
}

func (w userArchiveWriter) Write(p []byte) (int, error) {
	if err := w.budget.ctx.Err(); err != nil {
		return 0, err
	}
	n := int64(len(p))
	if n > w.budget.limit-w.budget.disk || (w.input && n > w.budget.limit-w.budget.input) {
		return 0, ErrUserArchiveLimit
	}
	written, err := w.dst.Write(p)
	w.budget.disk += int64(written)
	if w.input {
		w.budget.input += int64(written)
	}
	return written, err
}

type userArchiveContainer struct {
	zip    *zip.Writer
	tar    *tar.Writer
	gzip   *gzip.Writer
	budget *userArchiveBudget
}

func (a *userArchiveContainer) add(name string, size int64, src io.Reader) error {
	if a.budget.entries >= a.budget.maxEntries {
		return ErrUserArchiveLimit
	}
	a.budget.entries++
	var dst io.Writer
	var err error
	if a.zip != nil {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		h.SetMode(0o600)
		dst, err = a.zip.CreateHeader(h)
	} else {
		err = a.tar.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: size, Typeflag: tar.TypeReg})
		dst = a.tar
	}
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	return err
}

func (a *userArchiveContainer) close() error {
	if a.zip != nil {
		return a.zip.Close()
	}
	if err := a.tar.Close(); err != nil {
		return err
	}
	if a.gzip != nil {
		return a.gzip.Close()
	}
	return nil
}

func buildUserArchive(ctx context.Context, userID int, format string, limits userArchiveLimits) (_ *UserArchive, err error) {
	contentType := ""
	switch format {
	case "zip":
		contentType = "application/zip"
	case "tar":
		contentType = "application/x-tar"
	case "tar.gz":
		contentType = "application/gzip"
	default:
		return nil, ErrUserArchiveFormat
	}
	if userID <= 0 {
		return nil, errors.New("invalid archive owner")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case userArchiveSlot <- struct{}{}:
	default:
		return nil, ErrUserArchiveBusy
	}
	ctx, cancel := context.WithTimeout(ctx, limits.deadline)
	defer cancel()
	dir, err := os.MkdirTemp(limits.tempParent, "new-api-user-archive-*")
	if err != nil {
		<-userArchiveSlot
		return nil, err
	}
	success := false
	defer func() {
		if !success {
			_ = os.RemoveAll(dir)
			<-userArchiveSlot
		}
	}()
	started := time.Now().UTC()
	boundary, err := model.UserArchiveLogBoundary(ctx, userID)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "archive.part")
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	defer out.Close()
	budget := &userArchiveBudget{ctx: ctx, limit: limits.maxBytes, maxEntries: limits.maxEntries}
	container := &userArchiveContainer{budget: budget}
	output := userArchiveWriter{dst: out, budget: budget}
	switch format {
	case "zip":
		container.zip = zip.NewWriter(output)
	case "tar":
		container.tar = tar.NewWriter(output)
	case "tar.gz":
		container.gzip = gzip.NewWriter(output)
		container.tar = tar.NewWriter(container.gzip)
	}
	spool, err := os.OpenFile(filepath.Join(dir, "entry.part"), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	defer spool.Close()
	input := userArchiveWriter{dst: spool, budget: budget, input: true}
	// Only this private, reusable spool exists in addition to archive.part.
	// No unbounded collection of request IDs or temporary entry files is kept.
	flushEntry := func(name string) error {
		size, err := spool.Seek(0, io.SeekCurrent)
		if err != nil {
			return err
		}
		if _, err = spool.Seek(0, io.SeekStart); err != nil {
			return err
		}
		if err = container.add(name, size, spool); err != nil {
			return err
		}
		if err = spool.Truncate(0); err != nil {
			return err
		}
		budget.disk -= size
		_, err = spool.Seek(0, io.SeekStart)
		return err
	}
	datasets := make(map[string]int64)
	current := ""
	err = model.WalkUserArchiveRecords(ctx, userID, func(dataset string, row map[string]any) error {
		if row == nil {
			if current != "" {
				if err := flushEntry("records/" + current + ".jsonl"); err != nil {
					return err
				}
			}
			current = dataset
			datasets[dataset] = 0
			return nil
		}
		data, err := common.Marshal(row)
		if err != nil {
			return err
		}
		if _, err = input.Write(append(data, '\n')); err != nil {
			return err
		}
		datasets[dataset]++
		return nil
	})
	if err != nil {
		return nil, err
	}
	if datasets["account"] != 1 {
		return nil, errors.New("archive account not found")
	}
	if err = flushEntry("records/" + current + ".jsonl"); err != nil {
		return nil, err
	}
	var usageCount, requestCount int64
	availability := make(map[string]int64)
	err = model.WalkUserArchiveLogs(ctx, userID, boundary, nil, func(log *model.Log) error {
		firstID := log.Id
		if log.RequestId != "" {
			var err error
			firstID, err = model.UserArchiveFirstRequestLog(ctx, userID, log.RequestId)
			if err != nil {
				return err
			}
		}
		payloadName := fmt.Sprintf("log_payloads/request-%d.txt", firstID)
		metadata, err := formatUserArchiveLog(log)
		if err != nil {
			return err
		}
		if _, err = fmt.Fprintf(input, "USAGE LOG\n\n%s\nFor the retained request and response, see %s\n", metadata, payloadName); err != nil {
			return err
		}
		if err = flushEntry(fmt.Sprintf("usage_logs/log-%d.txt", log.Id)); err != nil {
			return err
		}
		usageCount++
		if firstID != log.Id {
			return nil
		}
		payload, status, err := loadUserArchivePayload(ctx, userID, log.RequestId, limits.maxPayloadBytes)
		if err != nil {
			return err
		}
		availability[status]++
		requestCount++
		if _, err = fmt.Fprintf(input, "REQUEST PAYLOAD AND ASSOCIATED USAGE LOGS\n\nRequest ID: %s\nPayload availability: %s\nSee manifest.json for retention and redaction limitations.\n\n", log.RequestId, status); err != nil {
			return err
		}
		if payload != nil {
			if _, err = io.WriteString(input, FormatLogPayloadAsText(payload)); err != nil {
				return err
			}
		}
		if _, err = io.WriteString(input, "\n================ ALL ASSOCIATED USAGE METADATA ================\n"); err != nil {
			return err
		}
		writeLog := func(row *model.Log) error {
			text, err := formatUserArchiveLog(row)
			if err != nil {
				return err
			}
			_, err = io.WriteString(input, text+"\n")
			return err
		}
		if log.RequestId == "" {
			err = writeLog(log)
		} else {
			err = model.WalkUserArchiveLogs(ctx, userID, boundary, &log.RequestId, writeLog)
		}
		if err != nil {
			return err
		}
		return flushEntry(payloadName)
	})
	if err != nil {
		return nil, err
	}
	manifest := map[string]any{
		"schema_version": 1, "user_id": userID, "format": format,
		"started_at": started.Format(time.RFC3339), "completed_at": time.Now().UTC().Format(time.RFC3339),
		"usage_log_max_id": boundary, "usage_logs": usageCount, "request_files": requestCount,
		"payload_availability": availability, "datasets": datasets,
		"limits": map[string]any{"temporary_and_output_bytes": limits.maxBytes, "input_bytes": limits.maxBytes, "payload_bytes": limits.maxPayloadBytes, "entries": limits.maxEntries, "deadline_seconds": int(limits.deadline.Seconds())},
		"disclosures": []string{
			"This archive includes every retained row in the listed account-owned datasets, including soft-deleted rows. records/*.jsonl uses database column names; each line is one JSON object.",
			"This is not a transactionally consistent point-in-time database snapshot. Records may change during export. Usage logs are bounded by usage_log_max_id; removed records cannot be recovered.",
			"Payloads require retained owned usage logs. ambiguous_owner means the request ID is associated with another account and its payload was withheld. not_retained means neither storage tier retains a payload. request_id_missing means no safe payload association exists.",
			"Captured response streams are capped at 256 KiB. Historical payloads may be incomplete, redacted, or legacy records without raw request/tools. Full raw response bytes and binary multipart/media files were not retained. No missing data was reconstructed; retained text is not shortened by the exporter.",
			"Private gateway fallback prompts and inline base64 media are redacted. Fields not retained in usage metadata (domain, balances, TTFT, fallback chain, etc.) cannot be invented. All stored usage fields and the original other JSON string are included.",
			"Passwords, credential keys/hashes, session/refresh identifiers, passkey material, 2FA secrets/codes, webhook/push secrets and credential-bearing notification URLs are intentionally excluded. API settings, bindings and safe account settings are included.",
			"Private task authentication/storage data, deployment scripts/tokens, Playground environment JSON, provider subscription payloads and suspicious-event related-account details are excluded. Public/global posts/files, IP-only ban appeals and shared IP bans have no exclusive account ownership and are not exported. Binary files are represented by their retained owned metadata, not bundled.",
			"User-authored content and retained request/tool/response bodies can contain sensitive personal information. Keep this download private. ZIP, TAR and TAR.GZ are supported; RAR and 7Z are not supported.",
		},
	}
	data, err := common.Marshal(manifest)
	if err != nil {
		return nil, err
	}
	if _, err = input.Write(append(data, '\n')); err != nil {
		return nil, err
	}
	if err = flushEntry("manifest.json"); err != nil {
		return nil, err
	}
	if err = container.close(); err != nil {
		return nil, err
	}
	if err = out.Sync(); err != nil {
		return nil, err
	}
	if err = out.Close(); err != nil {
		return nil, err
	}
	if err = spool.Close(); err != nil {
		return nil, err
	}
	if err = os.Remove(spool.Name()); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	filename := fmt.Sprintf("user-%d-%s.%s", userID, started.Format("20060102T150405Z"), format)
	completed := filepath.Join(dir, filename)
	if err = os.Rename(path, completed); err != nil {
		return nil, err
	}
	success = true
	return &UserArchive{Path: completed, Filename: filename, ContentType: contentType}, nil
}

func formatUserArchiveLog(log *model.Log) (string, error) {
	data, err := common.Marshal(log)
	if err != nil {
		return "", err
	}
	ip := log.Ip
	if strings.TrimSpace(ip) == "" {
		ip = "Not retained"
	}
	return fmt.Sprintf("Log ID: %d\nRequest ID: %s\nCreated At (UTC): %s\nModel: %s\nIP: %s\nChannel ID: %d\nGroup: %s\nQuota (stored units): %d\nInput Tokens: %d\nOutput Tokens: %d\nDuration (stored seconds): %d\nComplete retained usage record (JSON):\n%s\n", log.Id, log.RequestId, time.Unix(log.CreatedAt, 0).UTC().Format(time.RFC3339), log.ModelName, ip, log.ChannelId, log.Group, log.Quota, log.PromptTokens, log.CompletionTokens, log.UseTime, data), nil
}

func loadUserArchivePayload(ctx context.Context, userID int, requestID string, maxBytes int64) (*StoredLogPayload, string, error) {
	if requestID == "" {
		return nil, "request_id_missing", nil
	}
	owned, err := model.UserArchivePayloadOwner(ctx, userID, requestID)
	if err != nil {
		return nil, "", err
	}
	if !owned {
		return nil, "ambiguous_owner", nil
	}
	raw, err := model.GetArchiveLogPayloadRecord(ctx, requestID, maxBytes)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		var data []byte
		data, err = readUserArchivePayloadFile(ctx, requestID, maxBytes)
		raw = string(data)
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil, "not_retained", nil
	}
	if err != nil {
		return nil, "", err
	}
	if int64(len(raw)) > maxBytes {
		return nil, "", ErrUserArchiveLimit
	}
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	var payload StoredLogPayload
	if err := common.UnmarshalJsonStr(raw, &payload); err != nil {
		return nil, "", errors.New("invalid retained archive payload")
	}
	if payload.RequestID != requestID {
		return nil, "", errors.New("archive payload request ID mismatch")
	}
	// Sanitize legacy records as well as current captures. Do not warm the
	// shared local cache or silently mask storage errors as missing data.
	payload.SystemPrompt = sanitizePayloadText(payload.SystemPrompt)
	payload.Prompt = sanitizePayloadText(payload.Prompt)
	payload.Response = sanitizePayloadText(payload.Response)
	payload.Reasoning = sanitizePayloadText(payload.Reasoning)
	for i := range payload.Messages {
		payload.Messages[i].Content = sanitizePayloadText(payload.Messages[i].Content)
	}
	if payload.Parameters != nil {
		payload.Parameters = sanitizePayloadJSONValue(payload.Parameters).(map[string]interface{})
	}
	for _, field := range []*[]byte{(*[]byte)(&payload.Tools), (*[]byte)(&payload.RawRequest)} {
		if len(*field) == 0 {
			continue
		}
		var decoded any
		if err := common.Unmarshal(*field, &decoded); err != nil {
			return nil, "", errors.New("invalid retained archive JSON")
		}
		*field, err = common.Marshal(sanitizePayloadJSONValue(decoded))
		if err != nil {
			return nil, "", err
		}
	}
	status := "retained"
	if len(payload.RawRequest) == 0 {
		status = "legacy_partial"
	}
	return &payload, status, nil
}

func readUserArchivePayloadFile(ctx context.Context, requestID string, maxBytes int64) ([]byte, error) {
	safe := sanitizeRequestIDFilename(requestID)
	if safe == "" {
		return nil, os.ErrNotExist
	}
	// Open relative to a confined root, rejecting symlinked storage roots.
	// Subsequent opens cannot follow bucket/file symlinks outside that root.
	working, err := os.OpenRoot(".")
	if err != nil {
		return nil, err
	}
	defer working.Close()
	for _, dir := range []string{"uploads", logPayloadDir} {
		info, err := working.Lstat(dir)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("unsafe archive payload directory")
		}
	}
	root, err := working.OpenRoot(logPayloadDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	read := func(name string) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		f, err := root.Open(name)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, errors.New("unsafe archive payload file")
		}
		if info.Size() > maxBytes {
			return nil, ErrUserArchiveLimit
		}
		data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
		if int64(len(data)) > maxBytes {
			return nil, ErrUserArchiveLimit
		}
		return data, err
	}
	for _, path := range []string{shardedLogPayloadPath(requestID, 0), legacyLogPayloadPath(requestID)} {
		rel, err := filepath.Rel(logPayloadDir, path)
		if err != nil {
			return nil, err
		}
		data, err := read(rel)
		if !errors.Is(err, os.ErrNotExist) {
			return data, err
		}
	}
	dir, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		buckets, err := dir.ReadDir(128)
		if err != nil && err != io.EOF {
			return nil, err
		}
		for _, bucket := range buckets {
			if !bucket.IsDir() || strings.ContainsAny(bucket.Name(), `/\`) {
				continue
			}
			data, err := read(filepath.Join(bucket.Name(), payloadHashShard(safe), safe+".json"))
			if !errors.Is(err, os.ErrNotExist) {
				return data, err
			}
		}
		if err == io.EOF {
			return nil, os.ErrNotExist
		}
	}
}
