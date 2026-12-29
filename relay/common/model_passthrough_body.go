package common

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/tidwall/sjson"
)

// NewModelPassthroughBody changes only the routing model and leaves the original
// client body available for later attempts. An empty model preserves passthrough.
func NewModelPassthroughBody(original common.BodyStorage, contentType, model string) (common.ReplayableBody, io.Closer, error) {
	if model == "" {
		return common.NewReplayableBodyReader(original), io.NopCloser(nil), nil
	}
	var data []byte
	var err error
	if strings.HasPrefix(strings.ToLower(contentType), "multipart/") {
		reader, readErr := original.NewReader()
		if readErr != nil {
			return nil, nil, readErr
		}
		defer reader.Close()
		data, err = RewriteMultipartModel(reader, contentType, model)
	} else {
		data, err = original.Bytes()
		if err == nil {
			data, err = sjson.SetBytes(data, "model", model)
		}
	}
	if err != nil {
		return nil, nil, err
	}
	return NewOutboundJSONBody(data)
}

// RewriteMultipartModel keeps the original boundary, part order, duplicate
// fields, filenames, headers and raw file bytes. NextRawPart avoids silently
// decoding Content-Transfer-Encoding while retaining its header.
func RewriteMultipartModel(original io.Reader, contentType, model string) ([]byte, error) {
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil || mediaType != "multipart/form-data" || params["boundary"] == "" {
		return nil, fmt.Errorf("invalid multipart content type")
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.SetBoundary(params["boundary"]); err != nil {
		return nil, err
	}
	reader := multipart.NewReader(original, params["boundary"])
	found := false
	for {
		part, err := reader.NextRawPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		target, err := writer.CreatePart(part.Header)
		if err != nil {
			return nil, err
		}
		if part.FormName() == "model" && part.FileName() == "" {
			found = true
			if strings.EqualFold(part.Header.Get("Content-Transfer-Encoding"), "quoted-printable") {
				encoded := quotedprintable.NewWriter(target)
				if _, err := io.WriteString(encoded, model); err != nil {
					return nil, err
				}
				err = encoded.Close()
			} else {
				_, err = io.WriteString(target, model)
			}
		} else {
			_, err = io.Copy(target, part)
		}
		if err != nil {
			return nil, err
		}
		if err := part.Close(); err != nil {
			return nil, err
		}
	}
	if !found {
		if err := writer.WriteField("model", model); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return body.Bytes(), nil
}
