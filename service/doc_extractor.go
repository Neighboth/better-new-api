package service

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"html"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	dslipakpdf "github.com/dslipak/pdf"
)

const (
	MaxExtractedDocChars       = 48000
	maxExtractedDocImages      = 12
	maxSingleExtractedImageLen = 2 * 1024 * 1024 // 2 MB target cap per extracted embedded image
	maxPDFImageDimension       = 1600
	// The full PDF reader is exact but slow on large files. Stay under these
	// bounds so a 7 MB PDF cannot make an upload request appear to hang.
	maxPDFReaderBytes    = 4 * 1024 * 1024
	maxPDFReaderPages    = 250
	maxPDFReaderDuration = 12 * time.Second
)

// ExtractedDocumentImage holds an image embedded inside an uploaded DOCX/PPTX/XLSX/PDF
// document so multimodal/vision models can inspect charts, diagrams, and figures.
type ExtractedDocumentImage struct {
	Filename string `json:"filename"`
	MimeType string `json:"mime_type"`
	DataURL  string `json:"data_url"`
	Size     int    `json:"size"`
}

// ExtractedDocumentResult holds rich text + embedded images extracted from an uploaded file.
type ExtractedDocumentResult struct {
	Kind      string                   `json:"kind"`
	Text      string                   `json:"text"`
	Truncated bool                     `json:"truncated"`
	Images    []ExtractedDocumentImage `json:"images,omitempty"`
}

// ExtractDocumentText parses Office, PDF, PSD, RTF, EPUB, OpenDocument, and
// plain-text/code files purely in Go with zero external binaries.
func ExtractDocumentText(filename string, data []byte) (kind string, text string, truncated bool, err error) {
	res, err := ExtractDocumentRich(filename, data)
	if err != nil {
		if res != nil {
			return res.Kind, "", false, err
		}
		return "", "", false, err
	}
	return res.Kind, res.Text, res.Truncated, nil
}

// ExtractDocumentRich extracts structured Markdown-preserving text AND embedded
// raster images from Office documents (DOCX, PPTX, XLSX), PDFs (via full CMap/font
// PDF parser), OpenDocument, EPUB, RTF, PSD, text/code, and arbitrary binary files.
func ExtractDocumentRich(filename string, data []byte) (*ExtractedDocumentResult, error) {
	ext := strings.ToLower(strings.TrimSpace(filepath.Ext(filename)))
	res := &ExtractedDocumentResult{}

	var (
		raw string
		err error
	)
	switch ext {
	case ".docx":
		res.Kind = "docx"
		raw, res.Images, err = extractDOCXRich(data)
	case ".pptx":
		res.Kind = "pptx"
		raw, res.Images, err = extractPPTXRich(data)
	case ".xlsx":
		res.Kind = "xlsx"
		raw, res.Images, err = extractXLSXRich(data)
	case ".odt", ".ods", ".odp":
		res.Kind = strings.TrimPrefix(ext, ".")
		raw, err = extractOpenDocument(data)
	case ".epub":
		res.Kind = "epub"
		raw, err = extractEPUB(data)
	case ".pdf":
		res.Kind = "pdf"
		raw, res.Images, err = extractPDFRich(data)
	case ".doc", ".ppt", ".xls":
		res.Kind = strings.TrimPrefix(ext, ".")
		raw = extractLegacyOfficeStrings(data)
	case ".rtf":
		res.Kind = "rtf"
		raw = extractRTF(string(data))
	case ".psd":
		res.Kind = "psd"
		raw = extractPSDMetadata(data)
	default:
		if isLikelyTextBytes(data) || isKnownTextExtension(ext) {
			res.Kind = "text"
			raw = string(data)
		} else {
			res.Kind = "binary"
			raw = describeBinaryFile(filepath.Base(filename), data)
		}
	}

	if err != nil {
		return res, err
	}

	cleaned := normalizeExtractedWhitespace(raw)
	if len(cleaned) > MaxExtractedDocChars {
		cleaned = cleaned[:MaxExtractedDocChars] + "\n\n[...document text truncated for prompt context; full file is available in the session workspace...]"
		res.Truncated = true
	}
	res.Text = cleaned
	return res, nil
}

func describeBinaryFile(baseName string, data []byte) string {
	sum := sha256.Sum256(data)
	magic := detectBinaryMagic(data)
	var sb strings.Builder
	fmt.Fprintf(&sb, "[Binary file: %s | format: %s | size: %d bytes | sha256: %s]\n",
		baseName, magic, len(data), hex.EncodeToString(sum[:]))
	sb.WriteString("Saved inside the isolated session sandbox at `/workspace/" + baseName + "`. You can inspect or process it with `execute_code` (Python, Bash, etc.).")
	return sb.String()
}

func detectBinaryMagic(data []byte) string {
	if len(data) >= 2 && data[0] == 'M' && data[1] == 'Z' {
		return "Windows PE/DOS executable (MZ)"
	}
	if len(data) >= 4 && data[0] == 0x7f && data[1] == 'E' && data[2] == 'L' && data[3] == 'F' {
		return "Linux/Unix ELF binary"
	}
	if len(data) >= 4 && ((data[0] == 0xCF && data[1] == 0xFA && data[2] == 0xED && data[3] == 0xFE) ||
		(data[0] == 0xFE && data[1] == 0xED && data[2] == 0xFA && data[3] == 0xCF)) {
		return "macOS Mach-O binary"
	}
	if len(data) >= 4 && data[0] == 'P' && data[1] == 'K' && data[2] == 0x03 && data[3] == 0x04 {
		return "ZIP archive"
	}
	if len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b {
		return "GZIP compressed archive"
	}
	if len(data) >= 4 && data[0] == 0x00 && data[1] == 'a' && data[2] == 's' && data[3] == 'm' {
		return "WebAssembly binary (WASM)"
	}
	if len(data) >= 16 && string(data[:15]) == "SQLite format 3" {
		return "SQLite 3 database"
	}
	return "binary/octet-stream"
}

func isKnownTextExtension(ext string) bool {
	switch ext {
	case ".txt", ".md", ".markdown", ".csv", ".tsv", ".json", ".jsonl", ".xml", ".yaml", ".yml",
		".sql", ".html", ".htm", ".css", ".scss", ".js", ".mjs", ".cjs", ".jsx", ".ts", ".tsx",
		".py", ".go", ".rs", ".java", ".kt", ".c", ".cpp", ".cc", ".h", ".hpp", ".cs", ".php",
		".rb", ".swift", ".sh", ".bash", ".zsh", ".ps1", ".bat", ".ini", ".toml", ".cfg", ".conf",
		".env", ".log", ".svg", ".graphql", ".proto", ".dockerfile", ".tex", ".bib", ".r", ".lua",
		".vue", ".svelte", ".mmd", ".mermaid":
		return true
	}
	return false
}

func isLikelyTextBytes(data []byte) bool {
	if len(data) == 0 {
		return true
	}
	sample := data
	if len(sample) > 4096 {
		sample = sample[:4096]
	}
	if !utf8.Valid(sample) {
		return false
	}
	controlCount := 0
	for _, b := range sample {
		if b == 0 {
			return false
		}
		if b < 0x20 && b != '\n' && b != '\r' && b != '\t' {
			controlCount++
		}
	}
	return controlCount*20 < len(sample)
}

func normalizeExtractedWhitespace(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	blankRun := 0
	for _, line := range lines {
		trimmed := strings.TrimRightFunc(line, unicode.IsSpace)
		if strings.TrimSpace(trimmed) == "" {
			blankRun++
			if blankRun <= 2 {
				out = append(out, "")
			}
			continue
		}
		blankRun = 0
		out = append(out, trimmed)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func readZipFileMap(data []byte) (map[string][]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("invalid archive: %w", err)
	}
	files := make(map[string][]byte, len(zr.File))
	var totalRead int64
	const maxUncompressed = 64 << 20
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(rc, maxUncompressed-totalRead))
		_ = rc.Close()
		if err != nil {
			continue
		}
		totalRead += int64(len(b))
		files[f.Name] = b
		if totalRead >= maxUncompressed {
			break
		}
	}
	return files, nil
}

func extractEmbeddedZipImages(files map[string][]byte, prefix string) []ExtractedDocumentImage {
	var keys []string
	for name := range files {
		if strings.HasPrefix(name, prefix) {
			keys = append(keys, name)
		}
	}
	sort.Strings(keys)
	var out []ExtractedDocumentImage
	for _, name := range keys {
		if len(out) >= maxExtractedDocImages {
			break
		}
		raw := files[name]
		if len(raw) < 64 || len(raw) > maxSingleExtractedImageLen {
			continue
		}
		mimeType := rasterMimeFromExtOrMagic(name, raw)
		if mimeType == "" {
			continue
		}
		out = append(out, ExtractedDocumentImage{
			Filename: filepath.Base(name),
			MimeType: mimeType,
			DataURL:  "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(raw),
			Size:     len(raw),
		})
	}
	return out
}

func rasterMimeFromExtOrMagic(name string, raw []byte) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".png":
		if len(raw) >= 8 && string(raw[:4]) == "\x89PNG" {
			return "image/png"
		}
	case ".jpg", ".jpeg":
		if len(raw) >= 3 && raw[0] == 0xFF && raw[1] == 0xD8 && raw[2] == 0xFF {
			return "image/jpeg"
		}
	case ".webp":
		if len(raw) >= 12 && string(raw[:4]) == "RIFF" && string(raw[8:12]) == "WEBP" {
			return "image/webp"
		}
	case ".gif":
		if len(raw) >= 6 && (string(raw[:6]) == "GIF87a" || string(raw[:6]) == "GIF89a") {
			return "image/gif"
		}
	}
	return ""
}

func extractXMLTextTokens(xmlBytes []byte, paragraphTags map[string]bool, tabTags map[string]bool) string {
	dec := xml.NewDecoder(bytes.NewReader(xmlBytes))
	var sb strings.Builder
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if tabTags[t.Name.Local] {
				sb.WriteByte('\t')
			} else if t.Name.Local == "br" || t.Name.Local == "cr" {
				sb.WriteByte('\n')
			}
		case xml.EndElement:
			if paragraphTags[t.Name.Local] {
				sb.WriteByte('\n')
			}
		case xml.CharData:
			sb.Write(t)
		}
	}
	return sb.String()
}

// extractDOCXMarkdown parses Word XML preserving Markdown headings, lists, and tables.
func extractDOCXMarkdown(xmlBytes []byte) string {
	dec := xml.NewDecoder(bytes.NewReader(xmlBytes))
	var out strings.Builder

	inTable := false
	inRow := false
	inCell := false
	var currentRow []string
	var cellBuf strings.Builder
	tableRowIndex := 0

	inPara := false
	paraStyle := ""
	paraIsList := false
	var paraBuf strings.Builder

	flushPara := func() {
		txt := strings.TrimSpace(paraBuf.String())
		paraBuf.Reset()
		if txt == "" {
			return
		}
		if inCell {
			if cellBuf.Len() > 0 {
				cellBuf.WriteString(" ")
			}
			cellBuf.WriteString(strings.ReplaceAll(txt, "|", `\|`))
			return
		}
		lowStyle := strings.ToLower(paraStyle)
		switch {
		case strings.Contains(lowStyle, "heading1") || lowStyle == "title" || strings.Contains(lowStyle, "başlık1"):
			out.WriteString("# " + txt + "\n\n")
		case strings.Contains(lowStyle, "heading2") || lowStyle == "subtitle" || strings.Contains(lowStyle, "başlık2"):
			out.WriteString("## " + txt + "\n\n")
		case strings.Contains(lowStyle, "heading3") || strings.Contains(lowStyle, "başlık3"):
			out.WriteString("### " + txt + "\n\n")
		case strings.Contains(lowStyle, "heading4") || strings.Contains(lowStyle, "heading5") || strings.Contains(lowStyle, "heading6"):
			out.WriteString("#### " + txt + "\n\n")
		case paraIsList || strings.Contains(lowStyle, "list"):
			out.WriteString("- " + txt + "\n")
		default:
			out.WriteString(txt + "\n")
		}
	}

	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "tbl":
				inTable = true
				tableRowIndex = 0
				out.WriteByte('\n')
			case "tr":
				if inTable {
					inRow = true
					currentRow = currentRow[:0]
				}
			case "tc":
				if inRow {
					inCell = true
					cellBuf.Reset()
				}
			case "p":
				inPara = true
				paraStyle = ""
				paraIsList = false
				paraBuf.Reset()
			case "pStyle":
				if inPara {
					for _, a := range t.Attr {
						if a.Name.Local == "val" {
							paraStyle = a.Value
						}
					}
				}
			case "numPr":
				if inPara {
					paraIsList = true
				}
			case "tab":
				if inPara {
					paraBuf.WriteByte('\t')
				}
			case "br", "cr":
				if inPara {
					paraBuf.WriteByte('\n')
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "p":
				if inPara {
					flushPara()
					inPara = false
				}
			case "tc":
				if inCell {
					currentRow = append(currentRow, strings.TrimSpace(cellBuf.String()))
					inCell = false
				}
			case "tr":
				if inRow {
					if len(currentRow) > 0 {
						out.WriteString("| " + strings.Join(currentRow, " | ") + " |\n")
						if tableRowIndex == 0 {
							seps := make([]string, len(currentRow))
							for i := range seps {
								seps[i] = "---"
							}
							out.WriteString("| " + strings.Join(seps, " | ") + " |\n")
						}
						tableRowIndex++
					}
					inRow = false
				}
			case "tbl":
				inTable = false
				out.WriteByte('\n')
			}
		case xml.CharData:
			if inPara {
				paraBuf.Write(t)
			}
		}
	}
	return out.String()
}

func extractDOCXRich(data []byte) (string, []ExtractedDocumentImage, error) {
	files, err := readZipFileMap(data)
	if err != nil {
		return "", nil, err
	}
	pTags := map[string]bool{"p": true, "tr": true}
	tTags := map[string]bool{"tab": true, "tc": true}
	var sections []string
	if doc, ok := files["word/document.xml"]; ok {
		md := strings.TrimSpace(extractDOCXMarkdown(doc))
		if md == "" {
			md = strings.TrimSpace(extractXMLTextTokens(doc, pTags, tTags))
		}
		if md != "" {
			sections = append(sections, md)
		}
	}
	var extraKeys []string
	for k := range files {
		if strings.HasPrefix(k, "word/header") || strings.HasPrefix(k, "word/footer") || strings.HasPrefix(k, "word/footnotes") {
			extraKeys = append(extraKeys, k)
		}
	}
	sort.Strings(extraKeys)
	for _, k := range extraKeys {
		if t := strings.TrimSpace(extractXMLTextTokens(files[k], pTags, tTags)); t != "" {
			sections = append(sections, t)
		}
	}
	if len(sections) == 0 {
		return "", nil, fmt.Errorf("docx missing word/document.xml")
	}
	images := extractEmbeddedZipImages(files, "word/media/")
	return strings.Join(sections, "\n\n"), images, nil
}

var slideNumRe = regexp.MustCompile(`slide(\d+)\.xml$`)

func extractPPTXRich(data []byte) (string, []ExtractedDocumentImage, error) {
	files, err := readZipFileMap(data)
	if err != nil {
		return "", nil, err
	}
	type slideEntry struct {
		num  int
		name string
	}
	var slides []slideEntry
	for name := range files {
		if strings.HasPrefix(name, "ppt/slides/slide") && strings.HasSuffix(name, ".xml") {
			num := 0
			if m := slideNumRe.FindStringSubmatch(name); len(m) == 2 {
				num, _ = strconv.Atoi(m[1])
			}
			slides = append(slides, slideEntry{num: num, name: name})
		}
	}
	sort.Slice(slides, func(i, j int) bool { return slides[i].num < slides[j].num })
	pTags := map[string]bool{"p": true, "tr": true}
	tTags := map[string]bool{"tab": true, "tc": true}
	var sb strings.Builder
	for _, sl := range slides {
		body := strings.TrimSpace(extractXMLTextTokens(files[sl.name], pTags, tTags))
		if body == "" {
			continue
		}
		fmt.Fprintf(&sb, "--- Slide %d ---\n%s\n\n", sl.num, body)
		notesKey := fmt.Sprintf("ppt/notesSlides/notesSlide%d.xml", sl.num)
		if notesBytes, ok := files[notesKey]; ok {
			if notes := strings.TrimSpace(extractXMLTextTokens(notesBytes, pTags, tTags)); notes != "" {
				fmt.Fprintf(&sb, "[Speaker Notes: %s]\n\n", notes)
			}
		}
	}
	images := extractEmbeddedZipImages(files, "ppt/media/")
	return sb.String(), images, nil
}

func extractXLSXRich(data []byte) (string, []ExtractedDocumentImage, error) {
	files, err := readZipFileMap(data)
	if err != nil {
		return "", nil, err
	}

	// Parse shared strings table
	var sharedStrings []string
	if ssBytes, ok := files["xl/sharedStrings.xml"]; ok {
		dec := xml.NewDecoder(bytes.NewReader(ssBytes))
		inSI := false
		var cur strings.Builder
		for {
			tok, err := dec.Token()
			if err != nil {
				break
			}
			switch t := tok.(type) {
			case xml.StartElement:
				if t.Name.Local == "si" {
					inSI = true
					cur.Reset()
				}
			case xml.EndElement:
				if t.Name.Local == "si" {
					sharedStrings = append(sharedStrings, cur.String())
					inSI = false
				}
			case xml.CharData:
				if inSI {
					cur.Write(t)
				}
			}
		}
	}

	var sheetNames []string
	for name := range files {
		if strings.HasPrefix(name, "xl/worksheets/sheet") && strings.HasSuffix(name, ".xml") {
			sheetNames = append(sheetNames, name)
		}
	}
	sort.Strings(sheetNames)

	var sb strings.Builder
	for idx, sName := range sheetNames {
		dec := xml.NewDecoder(bytes.NewReader(files[sName]))
		fmt.Fprintf(&sb, "--- Sheet %d (%s) ---\n", idx+1, filepath.Base(sName))
		var rowCells []string
		cellType := ""
		inVal := false
		var valBuf strings.Builder
		for {
			tok, err := dec.Token()
			if err != nil {
				break
			}
			switch t := tok.(type) {
			case xml.StartElement:
				switch t.Name.Local {
				case "row":
					rowCells = rowCells[:0]
				case "c":
					cellType = ""
					for _, a := range t.Attr {
						if a.Name.Local == "t" {
							cellType = a.Value
						}
					}
					valBuf.Reset()
				case "v", "t":
					inVal = true
				}
			case xml.EndElement:
				switch t.Name.Local {
				case "v", "t":
					inVal = false
				case "c":
					rawVal := strings.TrimSpace(valBuf.String())
					if cellType == "s" {
						if si, convErr := strconv.Atoi(rawVal); convErr == nil && si >= 0 && si < len(sharedStrings) {
							rawVal = sharedStrings[si]
						}
					}
					rowCells = append(rowCells, rawVal)
				case "row":
					if len(rowCells) > 0 {
						sb.WriteString(strings.Join(rowCells, "\t"))
						sb.WriteByte('\n')
					}
				}
			case xml.CharData:
				if inVal {
					valBuf.Write(t)
				}
			}
		}
		sb.WriteByte('\n')
	}
	images := extractEmbeddedZipImages(files, "xl/media/")
	return sb.String(), images, nil
}

func extractOpenDocument(data []byte) (string, error) {
	files, err := readZipFileMap(data)
	if err != nil {
		return "", err
	}
	content, ok := files["content.xml"]
	if !ok {
		return "", fmt.Errorf("opendocument missing content.xml")
	}
	pTags := map[string]bool{"p": true, "h": true, "table-row": true}
	tTags := map[string]bool{"tab": true, "table-cell": true}
	return extractXMLTextTokens(content, pTags, tTags), nil
}

var epubTagStripRe = regexp.MustCompile(`(?is)<[^>]+>`)

func extractEPUB(data []byte) (string, error) {
	files, err := readZipFileMap(data)
	if err != nil {
		return "", err
	}
	var keys []string
	for name := range files {
		low := strings.ToLower(name)
		if strings.HasSuffix(low, ".xhtml") || strings.HasSuffix(low, ".html") || strings.HasSuffix(low, ".htm") {
			keys = append(keys, name)
		}
	}
	sort.Strings(keys)
	var sb strings.Builder
	for _, k := range keys {
		text := html.UnescapeString(epubTagStripRe.ReplaceAllString(string(files[k]), " "))
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			sb.WriteString(trimmed)
			sb.WriteString("\n\n")
		}
	}
	return sb.String(), nil
}

// Pure-Go PDF extractor: uses github.com/dslipak/pdf (proper xref + font CMap +
// ToUnicode + CID/Identity-H decoding for UTF-8/Turkish/international PDFs),
// falling back to raw FlateDecode BT..ET stream extraction for minimal/malformed PDFs,
// and also extracts embedded JPEG images so vision models can see PDF figures.
var (
	pdfStreamRe = regexp.MustCompile(`(?s)stream\r?\n(.*?)\r?\nendstream`)
	pdfBTETRe   = regexp.MustCompile(`(?s)BT(.*?)ET`)
)

func extractPDFRich(data []byte) (string, []ExtractedDocumentImage, error) {
	// Extracting embedded images is a linear scan and cheap compared with a
	// full text parse; do it first so even huge PDFs still produce something.
	images := extractEmbeddedPDFImages(data)

	// 1. Primary path: full PDF reader with CMap / ToUnicode / CID font decoding.
	//    The third-party reader is exact but can spend minutes on very large or
	//    malformed files. Above this threshold fall through to the bounded
	//    stream scan so an upload never appears to hang and then disappear.
	if len(data) <= maxPDFReaderBytes {
		if text := extractPDFWithReader(data); text != "" && !looksLikeGarbledPDFText(text) {
			return text, images, nil
		}
	}

	// 2. Fallback path for minimal or partial PDF byte streams.
	var chunks []string
	fallbackDeadline := time.Now().Add(maxPDFReaderDuration)
	matches := pdfStreamRe.FindAllSubmatch(data, -1)
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		if time.Now().After(fallbackDeadline) {
			break
		}
		streamBytes := m[1]
		decoded := streamBytes
		if zr, err := zlib.NewReader(bytes.NewReader(streamBytes)); err == nil {
			if out, rErr := io.ReadAll(io.LimitReader(zr, 4<<20)); rErr == nil && len(out) > 0 {
				decoded = out
			}
			_ = zr.Close()
		}
		if txt := extractPDFContentStreamText(decoded); txt != "" && !looksLikeGarbledPDFText(txt) {
			chunks = append(chunks, txt)
		}
	}

	if len(chunks) == 0 {
		if txt := extractPDFContentStreamText(data); txt != "" && !looksLikeGarbledPDFText(txt) {
			chunks = append(chunks, txt)
		}
	}

	if len(chunks) == 0 {
		// If pure-Go embedded image extraction found nothing (e.g. JBIG2, CCITT Fax,
		// JPEG2000, or vector-only scanned pages), rasterize PDF pages via host tools.
		if len(images) == 0 {
			images = rasterizePDFPagesFallback(data)
		}
		if len(images) > 0 {
			return fmt.Sprintf("[PDF contains %d page/embedded image(s) with no selectable text layer. Visual page images have been attached directly to this message for inspection, and the original PDF is also saved in the session workspace.]", len(images)), images, nil
		}
		return "[PDF file contained no selectable text streams (it may be a scanned image PDF). File is saved in the session workspace.]", images, nil
	}
	return strings.Join(chunks, "\n\n"), images, nil
}

func extractPDFWithReader(data []byte) (extracted string) {
	defer func() {
		if r := recover(); r != nil {
			extracted = ""
		}
	}()

	reader, err := dslipakpdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || reader == nil {
		return ""
	}
	numPages := reader.NumPage()
	if numPages <= 0 {
		return ""
	}
	if numPages > maxPDFReaderPages {
		numPages = maxPDFReaderPages
	}
	deadline := time.Now().Add(maxPDFReaderDuration)
	var pages []string
	for p := 1; p <= numPages; p++ {
		// Cooperative budget: a pathological page must not stall the whole
		// upload endpoint (the file is still stored in the workspace and the
		// stream fallback below can recover text).
		if time.Now().After(deadline) {
			break
		}
		page := reader.Page(p)
		if page.V.IsNull() {
			continue
		}
		pageText, err := page.GetPlainText(nil)
		if err != nil {
			continue
		}
		pageText = strings.TrimSpace(pageText)
		if pageText == "" {
			continue
		}
		if numPages > 1 {
			pages = append(pages, fmt.Sprintf("--- Page %d ---\n%s", p, pageText))
		} else {
			pages = append(pages, pageText)
		}
		if len(pages) > 0 && len(strings.Join(pages, "\n\n")) > MaxExtractedDocChars+4096 {
			break
		}
	}
	return strings.TrimSpace(strings.Join(pages, "\n\n"))
}

// looksLikeGarbledPDFText detects raw Latin-1 / unmapped CID glyph garbage like "ßßßÞß..."
func looksLikeGarbledPDFText(s string) bool {
	trimmed := strings.TrimSpace(s)
	if len(trimmed) < 24 {
		return false
	}
	total := 0
	weird := 0
	for _, r := range trimmed {
		if unicode.IsSpace(r) {
			continue
		}
		total++
		if r == unicode.ReplacementChar || (r < 0x20) || (r >= 0x7f && r <= 0x9f) || r == 'Þ' || r == 'þ' || r == 'ð' || r == 'Ð' {
			weird++
		}
	}
	if total == 0 {
		return false
	}
	return float64(weird)/float64(total) > 0.25
}

var (
	pdfLooseStreamRe = regexp.MustCompile(`(?s)stream\r?\n(.*?)\r?\n?endstream`)
	pdfImageObjRe    = regexp.MustCompile(`(?s)<<([^>]*?/Subtype\s*/Image[^>]*?)>>\s*stream\r?\n(.*?)\r?\n?endstream`)
	pdfWidthRe       = regexp.MustCompile(`/Width\s+(\d+)`)
	pdfHeightRe      = regexp.MustCompile(`/Height\s+(\d+)`)
	pdfBpcRe         = regexp.MustCompile(`/BitsPerComponent\s+(\d+)`)
	pdfPredictorRe   = regexp.MustCompile(`/Predictor\s+(\d+)`)
)

func downscaleAndEncodeJPEG(img image.Image) ([]byte, bool) {
	if img == nil {
		return nil, false
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, false
	}
	target := img
	if w > maxPDFImageDimension || h > maxPDFImageDimension {
		var nw, nh int
		if w >= h {
			nw = maxPDFImageDimension
			nh = max(1, h*maxPDFImageDimension/w)
		} else {
			nh = maxPDFImageDimension
			nw = max(1, w*maxPDFImageDimension/h)
		}
		dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
		for y := 0; y < nh; y++ {
			sy := b.Min.Y + y*h/nh
			for x := 0; x < nw; x++ {
				sx := b.Min.X + x*w/nw
				dst.Set(x, y, img.At(sx, sy))
			}
		}
		target = dst
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, target, &jpeg.Options{Quality: 82}); err != nil {
		return nil, false
	}
	if buf.Len() == 0 || buf.Len() > maxSingleExtractedImageLen {
		buf.Reset()
		if err := jpeg.Encode(&buf, target, &jpeg.Options{Quality: 65}); err != nil {
			return nil, false
		}
	}
	if buf.Len() == 0 || buf.Len() > maxSingleExtractedImageLen {
		return nil, false
	}
	return buf.Bytes(), true
}

func normalizeExtractedImageToJPEG(raw []byte, isAlreadyJPEG bool) ([]byte, bool) {
	if isAlreadyJPEG && len(raw) >= 512 && len(raw) <= maxSingleExtractedImageLen {
		return raw, true
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, false
	}
	return downscaleAndEncodeJPEG(img)
}

func unfilterPNGPredictorRows(raw []byte, width, height, channels int) ([]byte, bool) {
	rowBytes := width * channels
	stride := rowBytes + 1
	if len(raw) < stride*height {
		return nil, false
	}
	out := make([]byte, height*rowBytes)
	paeth := func(a, b, c byte) byte {
		pa := int(a)
		pb := int(b)
		pc := int(c)
		p := pa + pb - pc
		da := p - pa
		if da < 0 {
			da = -da
		}
		db := p - pb
		if db < 0 {
			db = -db
		}
		dc := p - pc
		if dc < 0 {
			dc = -dc
		}
		if da <= db && da <= dc {
			return a
		}
		if db <= dc {
			return b
		}
		return c
	}
	for y := 0; y < height; y++ {
		filter := raw[y*stride]
		src := raw[y*stride+1 : y*stride+stride]
		dst := out[y*rowBytes : (y+1)*rowBytes]
		var prev []byte
		if y > 0 {
			prev = out[(y-1)*rowBytes : y*rowBytes]
		}
		for x := 0; x < rowBytes; x++ {
			var left, up, upLeft byte
			if x >= channels {
				left = dst[x-channels]
				if prev != nil {
					upLeft = prev[x-channels]
				}
			}
			if prev != nil {
				up = prev[x]
			}
			switch filter {
			case 0:
				dst[x] = src[x]
			case 1:
				dst[x] = src[x] + left
			case 2:
				dst[x] = src[x] + up
			case 3:
				dst[x] = src[x] + byte((int(left)+int(up))/2)
			case 4:
				dst[x] = src[x] + paeth(left, up, upLeft)
			default:
				dst[x] = src[x]
			}
		}
	}
	return out, true
}

func decodeFlatePDFImageObject(dictBytes, streamBytes []byte) ([]byte, bool) {
	dict := string(dictBytes)
	// Skip tiny alpha masks (/ImageMask true) or non-8-bit streams
	if strings.Contains(dict, "/ImageMask") && strings.Contains(dict, "true") {
		return nil, false
	}
	wMatch := pdfWidthRe.FindStringSubmatch(dict)
	hMatch := pdfHeightRe.FindStringSubmatch(dict)
	if len(wMatch) < 2 || len(hMatch) < 2 {
		return nil, false
	}
	w, _ := strconv.Atoi(wMatch[1])
	h, _ := strconv.Atoi(hMatch[1])
	// Ignore tiny icon/spacer masks and absurd dimensions
	if w < 32 || h < 32 || w > 8192 || h > 8192 || int64(w)*int64(h) > 25_000_000 {
		return nil, false
	}
	bpc := 8
	if m := pdfBpcRe.FindStringSubmatch(dict); len(m) >= 2 {
		if parsed, err := strconv.Atoi(m[1]); err == nil && parsed > 0 {
			bpc = parsed
		}
	}
	if bpc != 8 {
		return nil, false
	}

	zr, err := zlib.NewReader(bytes.NewReader(streamBytes))
	if err != nil {
		return nil, false
	}
	defer func() { _ = zr.Close() }()
	// Bound decompressed pixel buffer to 64 MB
	decoded, err := io.ReadAll(io.LimitReader(zr, 64<<20))
	if err != nil || len(decoded) == 0 {
		return nil, false
	}

	// Some PDFs wrap JPEG or PNG inside FlateDecode
	if len(decoded) >= 4 && decoded[0] == 0xFF && decoded[1] == 0xD8 && decoded[2] == 0xFF {
		return normalizeExtractedImageToJPEG(decoded, true)
	}
	if len(decoded) >= 8 && bytes.Equal(decoded[:4], []byte{0x89, 0x50, 0x4E, 0x47}) {
		return normalizeExtractedImageToJPEG(decoded, false)
	}

	channels := 3
	if strings.Contains(dict, "/DeviceGray") || strings.Contains(dict, "/CalGray") {
		channels = 1
	} else if strings.Contains(dict, "/DeviceCMYK") {
		channels = 4
	} else if strings.Contains(dict, "/Indexed") {
		return nil, false
	}

	predictor := 0
	if m := pdfPredictorRe.FindStringSubmatch(dict); len(m) >= 2 {
		predictor, _ = strconv.Atoi(m[1])
	}
	pixels := decoded
	if predictor >= 10 || len(decoded) == h*(w*channels+1) {
		if unfiltered, ok := unfilterPNGPredictorRows(decoded, w, h, channels); ok {
			pixels = unfiltered
		}
	}
	if len(pixels) < w*h*channels {
		return nil, false
	}

	var img image.Image
	switch channels {
	case 1:
		gray := image.NewGray(image.Rect(0, 0, w, h))
		copy(gray.Pix, pixels[:w*h])
		img = gray
	case 3:
		rgba := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				si := (y*w + x) * 3
				rgba.SetRGBA(x, y, color.RGBA{R: pixels[si], G: pixels[si+1], B: pixels[si+2], A: 255})
			}
		}
		img = rgba
	case 4:
		rgba := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				si := (y*w + x) * 4
				c, m, yy, k := pixels[si], pixels[si+1], pixels[si+2], pixels[si+3]
				r, g, b := color.CMYKToRGB(c, m, yy, k)
				rgba.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
			}
		}
		img = rgba
	default:
		return nil, false
	}
	return downscaleAndEncodeJPEG(img)
}

// extractEmbeddedPDFImages extracts JPEG (DCTDecode), embedded PNG, and FlateDecode
// RGB/Grayscale/CMYK Image XObjects from PDF streams so vision models can read scanned
// and image-only PDFs cleanly.
func extractEmbeddedPDFImages(data []byte) []ExtractedDocumentImage {
	var out []ExtractedDocumentImage
	seen := make(map[[32]byte]bool)
	addJPEG := func(imgBytes []byte) {
		if len(out) >= maxExtractedDocImages || len(imgBytes) < 256 {
			return
		}
		sum := sha256.Sum256(imgBytes)
		if seen[sum] {
			return
		}
		seen[sum] = true
		out = append(out, ExtractedDocumentImage{
			Filename: fmt.Sprintf("pdf-image-%d.jpg", len(out)+1),
			MimeType: "image/jpeg",
			DataURL:  "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(imgBytes),
			Size:     len(imgBytes),
		})
	}

	// Pass 1: Direct JPEG / PNG streams (tolerant of missing trailing newline before endstream)
	for _, m := range pdfLooseStreamRe.FindAllSubmatch(data, -1) {
		if len(out) >= maxExtractedDocImages {
			break
		}
		if len(m) < 2 {
			continue
		}
		raw := m[1]
		if len(raw) >= 512 && raw[0] == 0xFF && raw[1] == 0xD8 && raw[2] == 0xFF {
			if eoi := bytes.LastIndex(raw, []byte{0xFF, 0xD9}); eoi > 256 {
				if normalized, ok := normalizeExtractedImageToJPEG(raw[:eoi+2], true); ok {
					addJPEG(normalized)
				}
			}
		} else if len(raw) >= 512 && bytes.Equal(raw[:4], []byte{0x89, 0x50, 0x4E, 0x47}) {
			if normalized, ok := normalizeExtractedImageToJPEG(raw, false); ok {
				addJPEG(normalized)
			}
		}
	}

	// Pass 2: FlateDecode Image XObjects (scanned PDFs, Chrome/Word/Canva exports, PNG-in-PDF)
	if len(out) < maxExtractedDocImages {
		for _, m := range pdfImageObjRe.FindAllSubmatch(data, -1) {
			if len(out) >= maxExtractedDocImages {
				break
			}
			if len(m) < 3 {
				continue
			}
			dictStr := string(m[1])
			if !strings.Contains(dictStr, "/FlateDecode") {
				continue
			}
			if jpgBytes, ok := decodeFlatePDFImageObject(m[1], m[2]); ok {
				addJPEG(jpgBytes)
			}
		}
	}

	return out
}

// rasterizePDFPagesFallback renders pages of scanned/vector-only PDFs using host
// tools (pdftoppm from poppler-utils, Ghostscript, or Python PyMuPDF/pypdfium2)
// when pure-Go stream extraction yielded no images and no text.
func rasterizePDFPagesFallback(data []byte) []ExtractedDocumentImage {
	if len(data) == 0 || len(data) > 25*1024*1024 {
		return nil
	}
	tmpDir, err := os.MkdirTemp("", "pdf-raster-*")
	if err != nil {
		return nil
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	pdfPath := filepath.Join(tmpDir, "input.pdf")
	if err := os.WriteFile(pdfPath, data, 0o600); err != nil {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	outPrefix := filepath.Join(tmpDir, "page")
	rendered := false
	if bin, err := exec.LookPath("pdftoppm"); err == nil {
		cmd := exec.CommandContext(ctx, bin, "-jpeg", "-r", "144", "-f", "1", "-l", strconv.Itoa(maxExtractedDocImages), pdfPath, outPrefix)
		if cmd.Run() == nil {
			rendered = true
		}
	}
	if !rendered {
		if bin, err := exec.LookPath("gs"); err == nil {
			cmd := exec.CommandContext(ctx, bin, "-dSAFER", "-dBATCH", "-dNOPAUSE", "-sDEVICE=jpeg", "-r144", "-dFirstPage=1", fmt.Sprintf("-dLastPage=%d", maxExtractedDocImages), fmt.Sprintf("-sOutputFile=%s-%%02d.jpg", outPrefix), pdfPath)
			if cmd.Run() == nil {
				rendered = true
			}
		}
	}
	if !rendered {
		if pyBin, err := exec.LookPath("python3"); err == nil {
			pyScript := `import sys, os
pdf_path, prefix, max_p = sys.argv[1], sys.argv[2], int(sys.argv[3])
try:
    import fitz
    doc = fitz.open(pdf_path)
    for i in range(min(len(doc), max_p)):
        pix = doc[i].get_pixmap(dpi=144)
        pix.save(f"{prefix}-{i+1:02d}.jpg")
except Exception:
    import pypdfium2 as pdfium
    pdf = pdfium.PdfDocument(pdf_path)
    for i in range(min(len(pdf), max_p)):
        img = pdf[i].render(scale=2.0).to_pil().convert("RGB")
        img.save(f"{prefix}-{i+1:02d}.jpg", "JPEG", quality=82)
`
			cmd := exec.CommandContext(ctx, pyBin, "-c", pyScript, pdfPath, outPrefix, strconv.Itoa(maxExtractedDocImages))
			if cmd.Run() == nil {
				rendered = true
			}
		}
	}
	if !rendered {
		return nil
	}

	matches, _ := filepath.Glob(filepath.Join(tmpDir, "page*.jpg"))
	sort.Strings(matches)
	var out []ExtractedDocumentImage
	for i, path := range matches {
		if i >= maxExtractedDocImages {
			break
		}
		raw, rErr := os.ReadFile(path)
		if rErr != nil || len(raw) < 256 {
			continue
		}
		normalized, ok := normalizeExtractedImageToJPEG(raw, true)
		if !ok {
			continue
		}
		out = append(out, ExtractedDocumentImage{
			Filename: fmt.Sprintf("pdf-page-%d.jpg", i+1),
			MimeType: "image/jpeg",
			DataURL:  "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(normalized),
			Size:     len(normalized),
		})
	}
	return out
}

func extractPDFContentStreamText(content []byte) string {
	blocks := pdfBTETRe.FindAllSubmatch(content, -1)
	if len(blocks) == 0 {
		return ""
	}
	var out strings.Builder
	for _, b := range blocks {
		block := b[1]
		line := extractPDFLiteralsFromBlock(block)
		if line != "" {
			out.WriteString(line)
			out.WriteByte('\n')
		}
	}
	return strings.TrimSpace(out.String())
}

func extractPDFLiteralsFromBlock(block []byte) string {
	var sb strings.Builder
	i := 0
	n := len(block)
	for i < n {
		switch block[i] {
		case '(':
			i++
			depth := 1
			var buf []byte
			for i < n && depth > 0 {
				ch := block[i]
				if ch == '\\' && i+1 < n {
					i++
					esc := block[i]
					switch esc {
					case 'n':
						buf = append(buf, '\n')
					case 'r':
						buf = append(buf, '\r')
					case 't':
						buf = append(buf, '\t')
					case 'b':
						buf = append(buf, '\b')
					case 'f':
						buf = append(buf, '\f')
					case '(', ')', '\\':
						buf = append(buf, esc)
					default:
						if esc >= '0' && esc <= '7' {
							oct := int(esc - '0')
							for k := 0; k < 2 && i+1 < n && block[i+1] >= '0' && block[i+1] <= '7'; k++ {
								i++
								oct = oct*8 + int(block[i]-'0')
							}
							buf = append(buf, byte(oct))
						} else {
							buf = append(buf, esc)
						}
					}
					i++
					continue
				}
				if ch == '(' {
					depth++
					buf = append(buf, ch)
				} else if ch == ')' {
					depth--
					if depth > 0 {
						buf = append(buf, ch)
					}
				} else {
					buf = append(buf, ch)
				}
				i++
			}
			sb.WriteString(decodePDFStringBytes(buf))
		case '<':
			if i+1 < n && block[i+1] == '<' {
				i += 2
				continue
			}
			i++
			var hexBuf []byte
			for i < n && block[i] != '>' {
				if !unicode.IsSpace(rune(block[i])) {
					hexBuf = append(hexBuf, block[i])
				}
				i++
			}
			if i < n && block[i] == '>' {
				i++
			}
			if len(hexBuf) >= 2 {
				raw := decodeHexPairs(hexBuf)
				sb.WriteString(decodePDFStringBytes(raw))
			}
		case 'T':
			if i+1 < n && (block[i+1] == 'd' || block[i+1] == 'D' || block[i+1] == '*') {
				sb.WriteByte('\n')
			}
			i++
		default:
			i++
		}
	}
	return strings.TrimSpace(sb.String())
}

func decodeHexPairs(hexBytes []byte) []byte {
	if len(hexBytes)%2 == 1 {
		hexBytes = append(hexBytes, '0')
	}
	out := make([]byte, 0, len(hexBytes)/2)
	for i := 0; i+1 < len(hexBytes); i += 2 {
		v, err := strconv.ParseUint(string(hexBytes[i:i+2]), 16, 8)
		if err == nil {
			out = append(out, byte(v))
		}
	}
	return out
}

func decodePDFStringBytes(b []byte) string {
	if len(b) >= 2 && b[0] == 0xFE && b[1] == 0xFF {
		u16 := make([]uint16, 0, (len(b)-2)/2)
		for i := 2; i+1 < len(b); i += 2 {
			u16 = append(u16, binary.BigEndian.Uint16(b[i:i+2]))
		}
		return string(utf16.Decode(u16))
	}
	if utf8.Valid(b) {
		return string(b)
	}
	runes := make([]rune, len(b))
	for i, ch := range b {
		runes[i] = rune(ch)
	}
	return string(runes)
}

func extractLegacyOfficeStrings(data []byte) string {
	var runs []string
	var cur []uint16
	flushU16 := func() {
		if len(cur) >= 6 {
			s := strings.TrimSpace(string(utf16.Decode(cur)))
			if len(s) >= 6 && !isOLE2Noise(s) {
				runs = append(runs, s)
			}
		}
		cur = cur[:0]
	}
	for i := 0; i+1 < len(data); i += 2 {
		v := binary.LittleEndian.Uint16(data[i : i+2])
		if (v >= 0x20 && v <= 0x7E) || v == '\n' || v == '\r' || v == '\t' || (v >= 0x00A0 && v <= 0x024F) {
			cur = append(cur, v)
		} else {
			flushU16()
		}
	}
	flushU16()
	if len(runs) > 0 {
		return strings.Join(runs, "\n")
	}

	var asc []byte
	for _, b := range data {
		if (b >= 0x20 && b <= 0x7E) || b == '\n' || b == '\t' {
			asc = append(asc, b)
		} else {
			if len(asc) >= 8 {
				s := strings.TrimSpace(string(asc))
				if len(s) >= 8 && !isOLE2Noise(s) {
					runs = append(runs, s)
				}
			}
			asc = asc[:0]
		}
	}
	return strings.Join(runs, "\n")
}

func isOLE2Noise(s string) bool {
	low := strings.ToLower(s)
	return strings.Contains(low, "root entry") ||
		strings.Contains(low, "worddocument") ||
		strings.Contains(low, "summaryinformation") ||
		strings.Contains(low, "compobj") ||
		strings.Contains(low, "1table")
}

var (
	rtfHexRe       = regexp.MustCompile(`\\'([0-9a-fA-F]{2})`)
	rtfDestGroupRe = regexp.MustCompile(`(?s)\{\\\*(?:[^{}]|\{[^{}]*\})*\}|\{\\(?:fonttbl|colortbl|stylesheet|info|pict)(?:[^{}]|\{[^{}]*\})*\}`)
	rtfControlRe   = regexp.MustCompile(`\\[a-zA-Z]+-?\d* ?|\\[{}\\]`)
)

func extractRTF(raw string) string {
	s := rtfDestGroupRe.ReplaceAllString(raw, " ")
	s = strings.ReplaceAll(s, `\par`, "\n")
	s = strings.ReplaceAll(s, `\line`, "\n")
	s = strings.ReplaceAll(s, `\tab`, "\t")
	s = rtfHexRe.ReplaceAllStringFunc(s, func(m string) string {
		if v, err := strconv.ParseUint(m[2:], 16, 8); err == nil {
			return string(rune(v))
		}
		return ""
	})
	s = rtfControlRe.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "{", "")
	s = strings.ReplaceAll(s, "}", "")
	return s
}

var xmpRe = regexp.MustCompile(`(?s)<x:xmpmeta[^>]*>.*?</x:xmpmeta>`)

func extractPSDMetadata(data []byte) string {
	if len(data) < 26 || string(data[:4]) != "8BPS" {
		return fmt.Sprintf("[PSD file, %d bytes]", len(data))
	}
	version := binary.BigEndian.Uint16(data[4:6])
	channels := binary.BigEndian.Uint16(data[12:14])
	height := binary.BigEndian.Uint32(data[14:18])
	width := binary.BigEndian.Uint32(data[18:22])
	depth := binary.BigEndian.Uint16(data[22:24])
	colorMode := binary.BigEndian.Uint16(data[24:26])
	modes := map[uint16]string{
		0: "Bitmap", 1: "Grayscale", 2: "Indexed", 3: "RGB",
		4: "CMYK", 7: "Multichannel", 8: "Duotone", 9: "Lab",
	}
	modeName := modes[colorMode]
	if modeName == "" {
		modeName = fmt.Sprintf("Mode(%d)", colorMode)
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "Adobe Photoshop Document (PSD v%d)\n", version)
	fmt.Fprintf(&sb, "Dimensions: %dx%d px\n", width, height)
	fmt.Fprintf(&sb, "Channels: %d, Bit Depth: %d-bit, Color Mode: %s\n", channels, depth, modeName)
	fmt.Fprintf(&sb, "File Size: %d bytes\n", len(data))

	if xmp := xmpRe.Find(data); len(xmp) > 0 {
		sb.WriteString("\nEmbedded XMP Metadata:\n")
		xmpText := string(xmp)
		if len(xmpText) > 8000 {
			xmpText = xmpText[:8000] + "\n[...truncated...]"
		}
		sb.WriteString(xmpText)
	}
	return sb.String()
}
