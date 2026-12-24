package builtin

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reasonix/internal/base/testenv"
)

// A tiny but structurally valid PDF: one page, one font, one text-showing
// operator. Built by hand so the test does not carry a binary fixture.
func writeMinimalPDF(t *testing.T, path, text string) {
	t.Helper()
	stream := "BT /F1 12 Tf 72 720 Td (" + text + ") Tj ET"
	objects := []string{
		"1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n",
		"2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n",
		"3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>\nendobj\n",
		"4 0 obj\n<< /Length " + itoa(len(stream)) + " >>\nstream\n" + stream + "\nendstream\nendobj\n",
		"5 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n",
	}
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, obj := range objects {
		offsets[i] = buf.Len()
		buf.WriteString(obj)
	}
	xref := buf.Len()
	buf.WriteString("xref\n0 6\n0000000000 65535 f \n")
	for _, off := range offsets {
		buf.WriteString(pad10(off) + " 00000 n \n")
	}
	buf.WriteString("trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n" + itoa(xref) + "\n%%EOF\n")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("write pdf: %v", err)
	}
}

func itoa(n int) string { return strings.TrimSpace(strings.Join([]string{pad10(n)}, "")) }

func pad10(n int) string {
	s := []byte(strings.Repeat(" ", 10))
	d := []byte(strings.TrimSpace(strings.Repeat("x", 0) + intToString(n)))
	copy(s[10-len(d):], d)
	return string(s)
}

func intToString(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// writeMinimalDocx builds a .docx whose word/document.xml carries the given
// paragraphs — enough structure for the extractor, no Word required.
func writeMinimalDocx(t *testing.T, path string, paragraphs ...string) {
	t.Helper()
	var doc bytes.Buffer
	doc.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`)
	for _, p := range paragraphs {
		doc.WriteString(`<w:p><w:r><w:t>` + xmlEscape(p) + `</w:t></w:r></w:p>`)
	}
	doc.WriteString(`</w:body></w:document>`)
	writeZip(t, path, map[string]string{"word/document.xml": doc.String()})
}

// writeMinimalXlsx builds a workbook with one sheet, one inline row of cells.
func writeMinimalXlsx(t *testing.T, path string, cells ...string) {
	t.Helper()
	workbook := `<?xml version="1.0"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets></workbook>`
	var sheet bytes.Buffer
	sheet.WriteString(`<?xml version="1.0"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1">`)
	for _, c := range cells {
		sheet.WriteString(`<c t="inlineStr"><is><t>` + xmlEscape(c) + `</t></is></c>`)
	}
	sheet.WriteString(`</row></sheetData></worksheet>`)
	writeZip(t, path, map[string]string{
		"xl/workbook.xml":         workbook,
		"xl/worksheets/sheet1.xml": sheet.String(),
	})
}

func writeZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create: %v", err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("zip write: %v", err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("write zip: %v", err)
	}
}

func xmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return r.Replace(s)
}

func TestReadDocumentExtractsPDFText(t *testing.T) {
	dir := testenv.TempDir(t)
	path := filepath.Join(dir, "doc.pdf")
	writeMinimalPDF(t, path, "hello from the text layer")

	rd := readDocument{workDir: dir}
	out, err := rd.Execute(context.Background(), argsJSON(t, map[string]any{"path": path}))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(out, "hello from the text layer") {
		t.Fatalf("output missing text: %q", out)
	}
	if !strings.Contains(out, "--- page 1 ---") {
		t.Fatalf("output missing page marker: %q", out)
	}
}

func TestReadDocumentExtractsDocxParagraphs(t *testing.T) {
	dir := testenv.TempDir(t)
	path := filepath.Join(dir, "doc.docx")
	writeMinimalDocx(t, path, "first paragraph", "second paragraph")

	rd := readDocument{workDir: dir}
	out, err := rd.Execute(context.Background(), argsJSON(t, map[string]any{"path": path}))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	for _, want := range []string{"first paragraph", "second paragraph"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q: %q", want, out)
		}
	}
}

func TestReadDocumentExtractsXlsxCells(t *testing.T) {
	dir := testenv.TempDir(t)
	path := filepath.Join(dir, "book.xlsx")
	writeMinimalXlsx(t, path, "name", "value")

	rd := readDocument{workDir: dir}
	out, err := rd.Execute(context.Background(), argsJSON(t, map[string]any{"path": path}))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(out, "name") || !strings.Contains(out, "value") {
		t.Fatalf("output missing cells: %q", out)
	}
}

func TestReadDocumentPassesCsvThrough(t *testing.T) {
	dir := testenv.TempDir(t)
	path := filepath.Join(dir, "table.csv")
	if err := os.WriteFile(path, []byte("a,b\n1,2\n"), 0o600); err != nil {
		t.Fatalf("write csv: %v", err)
	}

	rd := readDocument{workDir: dir}
	out, err := rd.Execute(context.Background(), argsJSON(t, map[string]any{"path": path}))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(out, "a,b") || !strings.Contains(out, "1,2") {
		t.Fatalf("output missing csv rows: %q", out)
	}
}

func TestReadDocumentRefusals(t *testing.T) {
	dir := testenv.TempDir(t)
	rd := readDocument{workDir: dir}

	// A text file is read_file's job, not this tool's.
	plain := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(plain, []byte("just text"), 0o600); err != nil {
		t.Fatalf("write txt: %v", err)
	}
	if _, err := rd.Execute(context.Background(), argsJSON(t, map[string]any{"path": plain})); err == nil {
		t.Fatal("txt should be refused")
	} else if !strings.Contains(err.Error(), "read_file") {
		t.Fatalf("refusal should point at read_file: %v", err)
	}

	// A zip that is neither docx nor xlsx is refused by name.
	zipPath := filepath.Join(dir, "archive.zip")
	writeZip(t, zipPath, map[string]string{"other.txt": "x"})
	if _, err := rd.Execute(context.Background(), argsJSON(t, map[string]any{"path": zipPath})); err == nil {
		t.Fatal("zip should be refused")
	}

	// Offset past the end names the line count.
	pdfPath := filepath.Join(dir, "doc.pdf")
	writeMinimalPDF(t, pdfPath, "short")
	if _, err := rd.Execute(context.Background(), argsJSON(t, map[string]any{"path": pdfPath, "offset": 999})); err == nil {
		t.Fatal("offset past end should fail")
	}
}

func TestReadDocumentPagesLikeReadFile(t *testing.T) {
	dir := testenv.TempDir(t)
	path := filepath.Join(dir, "doc.docx")
	writeMinimalDocx(t, path, "alpha", "beta", "gamma")

	rd := readDocument{workDir: dir}
	out, err := rd.Execute(context.Background(), argsJSON(t, map[string]any{"path": path, "offset": 1, "limit": 1}))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(out, "beta") || strings.Contains(out, "alpha") {
		t.Fatalf("windowed read wrong rows: %q", out)
	}
	if !strings.Contains(out, "offset=2") {
		t.Fatalf("output missing continuation hint: %q", out)
	}
}

func TestReadDocumentInWorkspaceTools(t *testing.T) {
	dir := testenv.TempDir(t)
	tools := byName((Workspace{Dir: dir}).Tools())
	rd, ok := tools["read_document"]
	if !ok {
		t.Fatal("read_document not registered in workspace tools")
	}
	if !rd.ReadOnly() {
		t.Fatal("read_document must be read-only")
	}
}
