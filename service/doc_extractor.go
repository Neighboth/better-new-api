package service

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

const MaxExtractedDocChars = 48000

// ExtractDocumentText parses Office, PDF, PSD, RTF, EPUB, OpenDocument, and
// plain-text/code files purely in Go with zero external binaries.
func ExtractDocumentText(filename string, data []byte) (kind string, text string, truncated bool, err error) {
	ext := strings.ToLower(strings.TrimSpace(filepath.Ext(filename)))

	var raw string
	switch ext {
	case ".docx":
		kind = "docx"
		raw, err = extractDOCX(data)
	case ".pptx":
		kind = "pptx"
		raw, err = extractPPTX(data)
	case ".xlsx":
		kind = "xlsx"
		raw, err = extractXLSX(data)
	case ".odt", ".ods", ".odp":
		kind = strings.TrimPrefix(ext, ".")
		raw, err = extractOpenDocument(data)
	case ".epub":
		kind = "epub"
		raw, err = extractEPUB(data)
	case ".pdf":
		kind = "pdf"
		raw, err = extractPDF(data)
	case ".doc", ".ppt", ".xls":
		kind = strings.TrimPrefix(ext, ".")
		raw = extractLegacyOfficeStrings(data)
	case ".rtf":
		kind = "rtf"
		raw = extractRTF(string(data))
	case ".psd":
		kind = "psd"
		raw = extractPSDMetadata(data)
	default:
		if isLikelyTextBytes(data) || isKnownTextExtension(ext) {
			kind = "text"
			raw = string(data)
		} else {
			kind = "binary"
			raw = fmt.Sprintf("[Binary file: %s, %d bytes. Saved in session workspace for code execution tools.]", filepath.Base(filename), len(data))
		}
	}

	if err != nil {
		return kind, "", false, err
	}

	cleaned := normalizeExtractedWhitespace(raw)
	if len(cleaned) > MaxExtractedDocChars {
		cleaned = cleaned[:MaxExtractedDocChars] + "\n\n[...document text truncated for prompt context; full file is available in the session workspace...]"
		truncated = true
	}
	return kind, cleaned, truncated, nil
}

func isKnownTextExtension(ext string) bool {
	switch ext {
	case ".txt", ".md", ".markdown", ".csv", ".tsv", ".json", ".jsonl", ".xml", ".yaml", ".yml",
		".sql", ".html", ".htm", ".css", ".scss", ".js", ".mjs", ".cjs", ".jsx", ".ts", ".tsx",
		".py", ".go", ".rs", ".java", ".kt", ".c", ".cpp", ".cc", ".h", ".hpp", ".cs", ".php",
		".rb", ".swift", ".sh", ".bash", ".zsh", ".ps1", ".bat", ".ini", ".toml", ".cfg", ".conf",
		".env", ".log", ".svg", ".graphql", ".proto", ".dockerfile", ".tex", ".bib", ".r", ".lua":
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

func extractDOCX(data []byte) (string, error) {
	files, err := readZipFileMap(data)
	if err != nil {
		return "", err
	}
	pTags := map[string]bool{"p": true, "tr": true}
	tTags := map[string]bool{"tab": true, "tc": true}
	var sections []string
	if doc, ok := files["word/document.xml"]; ok {
		sections = append(sections, extractXMLTextTokens(doc, pTags, tTags))
	}
	var extraKeys []string
	for k := range files {
		if strings.HasPrefix(k, "word/header") || strings.HasPrefix(k, "word/footer") {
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
		return "", fmt.Errorf("docx missing word/document.xml")
	}
	return strings.Join(sections, "\n\n"), nil
}

var slideNumRe = regexp.MustCompile(`slide(\d+)\.xml$`)

func extractPPTX(data []byte) (string, error) {
	files, err := readZipFileMap(data)
	if err != nil {
		return "", err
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
	}
	return sb.String(), nil
}

func extractXLSX(data []byte) (string, error) {
	files, err := readZipFileMap(data)
	if err != nil {
		return "", err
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
	return sb.String(), nil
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

// Pure-Go PDF text extractor: decompresses FlateDecode streams and extracts BT..ET Tj/TJ strings.
var (
	pdfStreamRe = regexp.MustCompile(`(?s)stream\r?\n(.*?)\r?\nendstream`)
	pdfBTETRe   = regexp.MustCompile(`(?s)BT(.*?)ET`)
)

func extractPDF(data []byte) (string, error) {
	var chunks []string

	// Scan all PDF streams (compressed & uncompressed)
	matches := pdfStreamRe.FindAllSubmatch(data, -1)
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		streamBytes := m[1]
		decoded := streamBytes
		if zr, err := zlib.NewReader(bytes.NewReader(streamBytes)); err == nil {
			if out, rErr := io.ReadAll(io.LimitReader(zr, 4<<20)); rErr == nil && len(out) > 0 {
				decoded = out
			}
			_ = zr.Close()
		}
		if txt := extractPDFContentStreamText(decoded); txt != "" {
			chunks = append(chunks, txt)
		}
	}

	// Also scan top-level uncompressed PDF content
	if len(chunks) == 0 {
		if txt := extractPDFContentStreamText(data); txt != "" {
			chunks = append(chunks, txt)
		}
	}

	if len(chunks) == 0 {
		return "[PDF file contained no selectable text streams (it may be a scanned image PDF). File is saved in the session workspace.]", nil
	}
	return strings.Join(chunks, "\n\n"), nil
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
	// Latin-1 fallback
	runes := make([]rune, len(b))
	for i, ch := range b {
		runes[i] = rune(ch)
	}
	return string(runes)
}

func extractLegacyOfficeStrings(data []byte) string {
	var runs []string
	// Extract UTF-16LE runs (used by legacy Word/Excel/PowerPoint OLE2 streams)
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

	// Fallback: printable ASCII runs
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
