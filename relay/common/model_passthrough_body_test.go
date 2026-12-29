package common

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/textproto"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestModelPassthroughJSONKeepsExtensionsAndOriginalAcrossAttempts(t *testing.T) {
	original := []byte(`{"model":"visible","extension":{"flag":false,"zero":0},"messages":[{"role":"user","content":"keep"}]}`)
	storage, err := common.CreateBodyStorage(original)
	require.NoError(t, err)
	defer storage.Close()
	for _, model := range []string{"fast", "stable", ""} {
		body, closer, err := NewModelPassthroughBody(storage, "application/json", model)
		require.NoError(t, err)
		// Rewind is caller-owned, as on each real relay attempt.
		_, err = storage.Seek(0, io.SeekStart)
		require.NoError(t, err)
		data, err := io.ReadAll(body)
		require.NoError(t, err)
		assert.EqualValues(t, len(data), body.Size())
		replay, err := body.NewReader()
		require.NoError(t, err)
		replayed, err := io.ReadAll(replay)
		require.NoError(t, err)
		require.NoError(t, replay.Close())
		assert.Equal(t, data, replayed)
		var request map[string]any
		require.NoError(t, common.Unmarshal(data, &request))
		if model == "" {
			assert.Equal(t, original, data)
		} else {
			assert.Equal(t, model, request["model"])
		}
		assert.Equal(t, map[string]any{"flag": false, "zero": float64(0)}, request["extension"])
		require.NoError(t, closer.Close())
		retained, err := storage.Bytes()
		require.NoError(t, err)
		assert.Equal(t, original, retained)
	}
}

func TestModelMultipartPreservesRawTransferEncodingAndReplay(t *testing.T) {
	var input bytes.Buffer
	writer := multipart.NewWriter(&input)
	require.NoError(t, writer.SetBoundary("retained-boundary"))
	require.NoError(t, writer.WriteField("model", "visible"))
	require.NoError(t, writer.WriteField("extension", "one"))
	require.NoError(t, writer.WriteField("extension", "two"))
	header := textproto.MIMEHeader{
		"Content-Disposition":       {`form-data; name="image"; filename="fixture.bin"`},
		"Content-Type":              {"application/octet-stream"},
		"Content-Transfer-Encoding": {"quoted-printable"},
		"X-Part-Fixture":            {"first", "second"},
	}
	part, err := writer.CreatePart(header)
	require.NoError(t, err)
	_, err = io.WriteString(part, "binary=00=FF\r\n")
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	original := append([]byte(nil), input.Bytes()...)
	storage, err := common.CreateBodyStorage(original)
	require.NoError(t, err)
	defer storage.Close()
	for _, model := range []string{"fast", "stable"} {
		body, closer, err := NewModelPassthroughBody(storage, writer.FormDataContentType(), model)
		require.NoError(t, err)
		data, err := io.ReadAll(body)
		require.NoError(t, err)
		assert.EqualValues(t, len(data), body.Size())
		replay, err := body.NewReader()
		require.NoError(t, err)
		replayed, err := io.ReadAll(replay)
		require.NoError(t, err)
		require.NoError(t, replay.Close())
		assert.Equal(t, data, replayed)
		reader := multipart.NewReader(bytes.NewReader(data), writer.Boundary())
		var names, values []string
		for {
			part, err := reader.NextRawPart()
			if err == io.EOF {
				break
			}
			require.NoError(t, err)
			value, err := io.ReadAll(part)
			require.NoError(t, err)
			names = append(names, part.FormName())
			values = append(values, string(value))
			if part.FormName() == "image" {
				assert.Equal(t, header, part.Header)
				assert.Equal(t, "fixture.bin", part.FileName())
			}
		}
		assert.Equal(t, []string{"model", "extension", "extension", "image"}, names)
		assert.Equal(t, []string{model, "one", "two", "binary=00=FF\r\n"}, values)
		require.NoError(t, closer.Close())
		retained, err := storage.Bytes()
		require.NoError(t, err)
		assert.Equal(t, original, retained)
	}
	_, err = RewriteMultipartModel(bytes.NewReader(original), "multipart/form-data", "fast")
	require.Error(t, err)
	_, err = RewriteMultipartModel(bytes.NewReader(original[:len(original)/2]), writer.FormDataContentType(), "fast")
	require.Error(t, err, "truncated requests must not turn into partial successful uploads")
}
