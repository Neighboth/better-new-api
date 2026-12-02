package service

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExtractPDFRichExtractsFlateDecodeAndCompactEndstreamImages(t *testing.T) {
	// 1. Build a minimal scanned PDF containing a FlateDecode RGB XObject image (zero text layer)
	const w, h = 64, 64
	rawRGB := make([]byte, w*h*3)
	for i := 0; i < len(rawRGB); i += 3 {
		rawRGB[i] = 20
		rawRGB[i+1] = 120
		rawRGB[i+2] = 220
	}
	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	_, err := zw.Write(rawRGB)
	require.NoError(t, err)
	require.NoError(t, zw.Close())

	flatePDF := fmt.Sprintf("%%PDF-1.4\n1 0 obj\n<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /FlateDecode /Length %d >>\nstream\n", w, h, zbuf.Len())
	pdfBytes := append([]byte(flatePDF), zbuf.Bytes()...)
	pdfBytes = append(pdfBytes, []byte("\nendstream\nendobj\n%%EOF\n")...)

	res, err := ExtractDocumentRich("scan_flate.pdf", pdfBytes)
	require.NoError(t, err)
	require.NotNil(t, res)
	assert.Equal(t, "pdf", res.Kind)
	assert.NotEmpty(t, res.Images, "FlateDecode image-only PDF must extract at least 1 image for vision models")

	// 2. Build a minimal PDF containing a JPEG stream with NO newline before endstream
	img := image.NewRGBA(image.Rect(0, 0, 80, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 80; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 3), G: uint8(y * 3), B: 180, A: 255})
		}
	}
	var jbuf bytes.Buffer
	require.NoError(t, jpeg.Encode(&jbuf, img, &jpeg.Options{Quality: 90}))
	compactPDF := append([]byte("%PDF-1.4\n1 0 obj\n<< /Subtype /Image /Filter /DCTDecode >>\nstream\n"), jbuf.Bytes()...)
	compactPDF = append(compactPDF, []byte("endstream\nendobj\n%%EOF\n")...)

	res2, err := ExtractDocumentRich("scan_compact.pdf", compactPDF)
	require.NoError(t, err)
	require.NotNil(t, res2)
	assert.NotEmpty(t, res2.Images, "JPEG stream without trailing newline before endstream must still be extracted")
}
