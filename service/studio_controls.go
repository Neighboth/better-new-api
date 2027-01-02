package service

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
)

var studioControlName = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`)

// PrepareStudioControls validates selections and records only configured values
// for the generation relay. The optimizer never receives these overrides.
func PrepareStudioControls(c *gin.Context, mode, modelName string, metadata map[string]interface{}) error {
	m := FindMediaModel(mode, modelName)
	if m == nil {
		return nil
	}
	body, headers := map[string]interface{}{}, map[string]string{}
	selected, _ := metadata["studio_controls"].(map[string]interface{})
	if len(m.CustomControls) > 20 {
		return fmt.Errorf("at most 20 custom controls are supported")
	}
	known := map[string]bool{}
	fields := map[string]bool{}
	for _, control := range m.CustomControls {
		if known[control.ID] {
			return fmt.Errorf("duplicate custom control ID")
		}
		known[control.ID] = true
		lower := strings.ToLower(control.Name)
		field := control.Target + ":" + lower
		if fields[field] {
			return fmt.Errorf("duplicate custom control field")
		}
		fields[field] = true
		if !studioControlName.MatchString(control.Name) || control.ID == "" || len(control.Options) > 100 {
			return fmt.Errorf("invalid custom control configuration")
		}
		// Core routing, accounting, authentication and standard media options have
		// their own validators and cannot be bypassed with a custom control.
		for _, blocked := range []string{"model", "prompt", "n", "batch_size", "batch_count", "num_images", "num_outputs", "samples", "duration", "seconds", "size", "width", "height", "quality", "ratio", "aspect_ratio", "resolution", "parameters", "metadata", "group", "stream", "max_tokens", "max_output_tokens", "image", "images", "input_reference", "input", "reference_images", "reference_audios", "reference_videos", "authorization", "proxy-authorization", "host", "cookie", "content-length", "content-type", "transfer-encoding", "connection", "upgrade", "te", "trailer", "expect", "forwarded"} {
			if lower == blocked {
				return fmt.Errorf("custom control cannot replace protected field %s", control.Name)
			}
		}
		if strings.HasPrefix(lower, "x-forwarded-") || strings.Contains(lower, "token") || strings.Contains(lower, "api-key") {
			return fmt.Errorf("custom control field is reserved")
		}
		raw, exists := selected[control.ID]
		if !exists {
			continue
		}
		index, err := strconv.Atoi(fmt.Sprint(raw))
		if err != nil || index < 0 || index >= len(control.Options) {
			return fmt.Errorf("invalid option for %s", control.Label)
		}
		value := control.Options[index].Value
		if err := validateStudioControlValue(value, 0); err != nil {
			return err
		}
		encoded, err := common.Marshal(value)
		if err != nil || len(encoded) > 4096 {
			return fmt.Errorf("custom control value is too large")
		}
		switch control.Target {
		case "header":
			text, isString := value.(string)
			if !isString {
				text = string(encoded)
			}
			if strings.ContainsAny(text, "\r\n\x00") || len(text) > 2048 {
				return fmt.Errorf("invalid custom header value")
			}
			headers[control.Name] = text
		case "body":
			body[control.Name] = value
		default:
			return fmt.Errorf("invalid custom control target")
		}
	}
	for id := range selected {
		if !known[id] {
			return fmt.Errorf("unknown custom control")
		}
	}
	omit := []string{}
	if len(m.Ratios) == 0 {
		omit = append(omit, "ratio", "aspect_ratio")
	}
	if len(m.Qualities) == 0 {
		omit = append(omit, "quality")
	}
	if mode == "image" && len(m.Sizes) == 0 {
		omit = append(omit, "size")
	}
	if mode == "video" && len(m.Durations) == 0 {
		omit = append(omit, "duration", "seconds")
	}
	c.Set("studio_upstream_body", body)
	c.Set("studio_upstream_headers", headers)
	c.Set("studio_upstream_omit", omit)
	return nil
}

// ApplyStudioControls runs after provider conversion, so DTO defaults cannot
// reintroduce disabled options or drop administrator-defined JSON fields.
func ApplyStudioControls(c *gin.Context, req *http.Request) error {
	if _, ok := c.Get("studio_upstream_body"); !ok {
		return nil
	}
	body := c.MustGet("studio_upstream_body").(map[string]interface{})
	omit := c.MustGet("studio_upstream_omit").([]string)
	contentType, params, _ := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if req.Body != nil && (contentType == "application/json" || contentType == "") {
		payload, err := io.ReadAll(io.LimitReader(req.Body, 64<<20+1))
		_ = req.Body.Close()
		if err != nil {
			return err
		}
		if len(payload) > 64<<20 {
			return fmt.Errorf("Studio upstream request is too large")
		}
		var fields map[string]interface{}
		if err := common.Unmarshal(payload, &fields); err != nil {
			return err
		}
		for _, name := range omit {
			delete(fields, name)
			for _, nested := range []string{"parameters", "input"} {
				if options, ok := fields[nested].(map[string]interface{}); ok {
					delete(options, name)
				}
			}
		}
		if metadata, ok := fields["metadata"].(map[string]interface{}); ok {
			delete(metadata, "studio_controls")
			if len(metadata) == 0 {
				delete(fields, "metadata")
			}
		}
		for name, value := range body {
			fields[name] = value
		}
		payload, err = common.Marshal(fields)
		if err != nil {
			return err
		}
		req.Body = io.NopCloser(bytes.NewReader(payload))
		req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(payload)), nil }
		req.ContentLength = int64(len(payload))
		req.Header.Del("Content-Length")
	} else if req.Body != nil && contentType == "multipart/form-data" {
		defer req.Body.Close()
		reader := multipart.NewReader(io.LimitReader(req.Body, 64<<20+1), params["boundary"])
		var output bytes.Buffer
		writer := multipart.NewWriter(&output)
		for {
			part, err := reader.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
			name := part.FormName()
			skip := name == "studio_controls"
			for _, disabled := range omit {
				skip = skip || name == disabled
			}
			_, replaced := body[name]
			if skip || replaced {
				part.Close()
				continue
			}
			dest, err := writer.CreatePart(part.Header)
			if err != nil {
				return err
			}
			if _, err = io.Copy(dest, part); err != nil {
				return err
			}
			if output.Len() > 64<<20 {
				return fmt.Errorf("Studio upstream request is too large")
			}
		}
		for name, value := range body {
			text, ok := value.(string)
			if !ok {
				encoded, err := common.Marshal(value)
				if err != nil {
					return err
				}
				text = string(encoded)
			}
			if err := writer.WriteField(name, text); err != nil {
				return err
			}
		}
		if err := writer.Close(); err != nil {
			return err
		}
		payload := output.Bytes()
		req.Body = io.NopCloser(bytes.NewReader(payload))
		req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(payload)), nil }
		req.ContentLength = int64(len(payload))
		req.Header.Set("Content-Type", writer.FormDataContentType())
		req.Header.Del("Content-Length")
	} else if len(body) > 0 {
		return fmt.Errorf("custom controls require a JSON or multipart upstream endpoint")
	}
	for name, value := range c.MustGet("studio_upstream_headers").(map[string]string) {
		req.Header.Set(name, value)
	}
	return nil
}

// Provider-specific JSON must not smuggle billing quantities past the media
// request validators, even when nested inside an administrator-defined option.
func validateStudioControlValue(value interface{}, depth int) error {
	if depth > 8 {
		return fmt.Errorf("custom control JSON is too deeply nested")
	}
	switch v := value.(type) {
	case map[string]interface{}:
		for name, child := range v {
			switch strings.ToLower(name) {
			case "n", "batch_size", "batch_count", "num_images", "num_outputs", "samples", "duration", "seconds", "width", "height", "size", "resolution", "quality", "max_tokens", "max_output_tokens":
				return fmt.Errorf("custom control cannot override billing field %s", name)
			}
			if err := validateStudioControlValue(child, depth+1); err != nil {
				return err
			}
		}
	case []interface{}:
		if len(v) > 100 {
			return fmt.Errorf("custom control JSON array is too large")
		}
		for _, child := range v {
			if err := validateStudioControlValue(child, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}
