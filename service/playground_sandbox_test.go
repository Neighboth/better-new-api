package service

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExtractDocumentTextFormats(t *testing.T) {
	// 1. DOCX
	var docxBuf bytes.Buffer
	zw := zip.NewWriter(&docxBuf)
	w, err := zw.Create("word/document.xml")
	require.NoError(t, err)
	_, _ = w.Write([]byte(`<w:document><w:body><w:p><w:r><w:t>Hello Word Document</w:t></w:r></w:p></w:body></w:document>`))
	require.NoError(t, zw.Close())

	kind, txt, _, err := ExtractDocumentText("report.docx", docxBuf.Bytes())
	require.NoError(t, err)
	assert.Equal(t, "docx", kind)
	assert.Contains(t, txt, "Hello Word Document")

	// 2. XLSX
	var xlsxBuf bytes.Buffer
	xz := zip.NewWriter(&xlsxBuf)
	ss, err := xz.Create("xl/sharedStrings.xml")
	require.NoError(t, err)
	_, _ = ss.Write([]byte(`<sst><si><t>Revenue</t></si><si><t>Q4</t></si></sst>`))
	sh, err := xz.Create("xl/worksheets/sheet1.xml")
	require.NoError(t, err)
	_, _ = sh.Write([]byte(`<worksheet><sheetData><row><c t="s"><v>0</v></c><c t="s"><v>1</v></c><c><v>4200</v></c></row></sheetData></worksheet>`))
	require.NoError(t, xz.Close())

	kind, txt, _, err = ExtractDocumentText("metrics.xlsx", xlsxBuf.Bytes())
	require.NoError(t, err)
	assert.Equal(t, "xlsx", kind)
	assert.Contains(t, txt, "Revenue\tQ4\t4200")

	// 3. PPTX
	var pptxBuf bytes.Buffer
	pz := zip.NewWriter(&pptxBuf)
	sl, err := pz.Create("ppt/slides/slide1.xml")
	require.NoError(t, err)
	_, _ = sl.Write([]byte(`<p:sld><a:p><a:r><a:t>Launch Deck Slide One</a:t></a:r></a:p></p:sld>`))
	require.NoError(t, pz.Close())

	kind, txt, _, err = ExtractDocumentText("deck.pptx", pptxBuf.Bytes())
	require.NoError(t, err)
	assert.Equal(t, "pptx", kind)
	assert.Contains(t, txt, "Slide 1")
	assert.Contains(t, txt, "Launch Deck Slide One")

	// 4. PDF uncompressed BT..ET stream
	pdfRaw := []byte("%PDF-1.4\n1 0 obj\n<< /Length 36 >>\nstream\nBT (Invoice Total 99 USD) Tj ET\nendstream\nendobj\n")
	kind, txt, _, err = ExtractDocumentText("invoice.pdf", pdfRaw)
	require.NoError(t, err)
	assert.Equal(t, "pdf", kind)
	assert.Contains(t, txt, "Invoice Total 99 USD")

	// 5. RTF
	kind, txt, _, err = ExtractDocumentText("note.rtf", []byte(`{\rtf1\ansi{\fonttbl\f0 Arial;}Hello\par World}`))
	require.NoError(t, err)
	assert.Equal(t, "rtf", kind)
	assert.Contains(t, txt, "Hello")
	assert.Contains(t, txt, "World")

	// 6. PSD Header
	psd := make([]byte, 30)
	copy(psd[0:4], "8BPS")
	binary.BigEndian.PutUint16(psd[4:6], 1)
	binary.BigEndian.PutUint16(psd[12:14], 4)
	binary.BigEndian.PutUint32(psd[14:18], 1080)
	binary.BigEndian.PutUint32(psd[18:22], 1920)
	binary.BigEndian.PutUint16(psd[22:24], 8)
	binary.BigEndian.PutUint16(psd[24:26], 3)
	kind, txt, _, err = ExtractDocumentText("banner.psd", psd)
	require.NoError(t, err)
	assert.Equal(t, "psd", kind)
	assert.Contains(t, txt, "1920x1080 px")
	assert.Contains(t, txt, "RGB")
}

func TestExecutePlaygroundCodeEmbeddedEnginesAndJail(t *testing.T) {
	if detectBwrapBinary() == "" {
		t.Skip("requires bubblewrap to exercise the isolated worker")
	}
	setting := operation_setting.GetPlaygroundSetting()
	origEnabled := setting.CodeExecutionEnabled
	setting.CodeExecutionEnabled = true
	defer func() { setting.CodeExecutionEnabled = origEnabled }()

	ws := t.TempDir()

	// 1. JavaScript + workspace file write + env var
	res, err := ExecutePlaygroundCode(context.Background(), SandboxExecRequest{
		UserID:       1,
		ChatUUID:     "chat1",
		Language:     "javascript",
		Code:         `fs.writeFileSync("out.txt", "val=" + process.env.MY_KEY); console.log(fs.readFileSync("out.txt", "utf8"));`,
		WorkspaceDir: ws,
		Env:          map[string]string{"MY_KEY": "secret-42"},
	})
	require.NoError(t, err)
	assert.Equal(t, 0, res.ExitCode, "%s", res.Stderr)
	assert.Contains(t, res.Stdout, "val=secret-42")
	assert.Contains(t, res.FilesCreated, "out.txt")

	// 2. A real OS image has its own /etc. Check a known host-only file,
	// rather than relying on the image lacking a particular public file.
	outside := filepath.Join(t.TempDir(), "host-only.txt")
	require.NoError(t, os.WriteFile(outside, []byte("host-canary"), 0600))
	resEscape, err := ExecutePlaygroundCode(context.Background(), SandboxExecRequest{
		UserID:       1,
		ChatUUID:     "chat1",
		Language:     "javascript",
		Env:          map[string]string{"OUTSIDE": "../.." + outside},
		Code:         `console.log(fs.readFileSync(process.env.OUTSIDE, "utf8"))`,
		WorkspaceDir: ws,
	})
	require.NoError(t, err)
	assert.NotEqual(t, 0, resEscape.ExitCode)
	assert.Contains(t, resEscape.Stderr, "ENOENT")
	assert.NotContains(t, resEscape.Stdout, "host-canary")

	// 3. Python embedded evaluator
	resPy, err := ExecutePlaygroundCode(context.Background(), SandboxExecRequest{
		UserID:       1,
		ChatUUID:     "chat1",
		Language:     "python",
		Code:         "nums = [1, 2, 3, 4]\nprint('sum =', sum(nums))",
		WorkspaceDir: ws,
	})
	require.NoError(t, err)
	assert.Equal(t, 0, resPy.ExitCode)
	assert.Contains(t, resPy.Stdout, "sum = 10")

	// 4. Go (Yaegi)
	resGo, err := ExecutePlaygroundCode(context.Background(), SandboxExecRequest{
		UserID:       1,
		ChatUUID:     "chat1",
		Language:     "go",
		Code:         `fmt.Println("hello-yaegi", 6*7)`,
		WorkspaceDir: ws,
	})
	require.NoError(t, err)
	assert.Equal(t, 0, resGo.ExitCode, "%s", resGo.Stderr)
	assert.Contains(t, resGo.Stdout, "hello-yaegi 42")

	// 5. Lua (Gopher-Lua)
	resLua, err := ExecutePlaygroundCode(context.Background(), SandboxExecRequest{
		UserID:       1,
		ChatUUID:     "chat1",
		Language:     "lua",
		Code:         `print("lua:" .. ENV.TAG)`,
		WorkspaceDir: ws,
		Env:          map[string]string{"TAG": "ok"},
	})
	require.NoError(t, err)
	assert.Equal(t, 0, resLua.ExitCode)
	assert.Contains(t, resLua.Stdout, "lua:ok")

	// 6. Embedded SQLite SQL
	resSQL, err := ExecutePlaygroundCode(context.Background(), SandboxExecRequest{
		UserID:       1,
		ChatUUID:     "chat1",
		Language:     "sql",
		Code:         `CREATE TABLE items(name TEXT, qty INT); INSERT INTO items VALUES ('apple', 5); SELECT name, qty FROM items;`,
		WorkspaceDir: ws,
	})
	require.NoError(t, err)
	assert.Equal(t, 0, resSQL.ExitCode)
	assert.Contains(t, resSQL.Stdout, "apple\t5")

	// 7. Virtual Shell
	resSh, err := ExecutePlaygroundCode(context.Background(), SandboxExecRequest{
		UserID:       1,
		ChatUUID:     "chat1",
		Language:     "sh",
		Code:         "ls\ncat out.txt",
		WorkspaceDir: ws,
	})
	require.NoError(t, err)
	assert.Equal(t, 0, resSh.ExitCode)
	assert.Contains(t, resSh.Stdout, "out.txt")
	assert.Contains(t, resSh.Stdout, "val=secret-42")

	// 8. Real Wazero WASI empty valid WebAssembly module (magic + version)
	minimalWasm := []byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00}
	resWasm, err := ExecutePlaygroundCode(context.Background(), SandboxExecRequest{
		UserID:       1,
		ChatUUID:     "chat1",
		Language:     "wasm",
		WasmBase64:   base64.StdEncoding.EncodeToString(minimalWasm),
		WorkspaceDir: ws,
	})
	require.NoError(t, err)
	assert.Equal(t, 0, resWasm.ExitCode)

	// Confirm created file lives strictly inside temp dir
	_, statErr := os.Stat(filepath.Join(ws, "out.txt"))
	assert.NoError(t, statErr)
}

func TestSandboxPublicHTTPFetchUsesCheckedBroker(t *testing.T) {
	if detectBwrapBinary() == "" {
		t.Skip("requires bubblewrap to exercise the isolated worker")
	}
	setting := operation_setting.GetPlaygroundSetting()
	oldEnabled := setting.CodeExecutionEnabled
	setting.CodeExecutionEnabled = true
	t.Cleanup(func() { setting.CodeExecutionEnabled = oldEnabled })

	result, err := ExecutePlaygroundCode(context.Background(), SandboxExecRequest{
		UserID:       1,
		ChatUUID:     "sandbox-public-fetch",
		Language:     "javascript",
		Code:         `await fetch("https://example.com").then((r) => console.log(r.status))`,
		WorkspaceDir: t.TempDir(),
	})
	require.NoError(t, err)
	assert.Equal(t, 0, result.ExitCode, "%s", result.Stderr)
	assert.Contains(t, result.Stdout, "200")
}

func TestSandboxPythonPublicHTTPSUsesCheckedProxy(t *testing.T) {
	if detectBwrapBinary() == "" {
		t.Skip("requires bubblewrap to exercise the isolated worker")
	}
	setting := operation_setting.GetPlaygroundSetting()
	oldEnabled := setting.CodeExecutionEnabled
	setting.CodeExecutionEnabled = true
	t.Cleanup(func() { setting.CodeExecutionEnabled = oldEnabled })

	result, err := ExecutePlaygroundCode(context.Background(), SandboxExecRequest{
		UserID:       1,
		ChatUUID:     "sandbox-python-https",
		Language:     "python",
		Code:         "import urllib.request\nwith urllib.request.urlopen('https://example.com', timeout=10) as response:\n print(response.status)",
		WorkspaceDir: t.TempDir(),
	})
	require.NoError(t, err)
	assert.Equal(t, 0, result.ExitCode)
	assert.Contains(t, result.Stdout, "200")
}

func TestUnwrapDDGRedirect(t *testing.T) {
	got := unwrapDDGRedirect("//duckduckgo.com/l/?uddg=https%3A%2F%2Fen.wikipedia.org%2Fwiki%2FWikipedia&rut=abc")
	assert.Equal(t, "https://en.wikipedia.org/wiki/Wikipedia", got)
}
