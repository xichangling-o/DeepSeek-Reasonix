package builtin

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	pdf "github.com/dslipak/pdf"

	"reasonix/internal/contract/tool"
)

// Identities of the refusals read_document owns, so a caller never classifies
// on a sentence.
const (
	CodeDocumentUnsupported = "document.unsupported"
	CodeDocumentTooLarge    = "document.too_large"
	CodeDocumentEncrypted   = "document.encrypted"
	CodeDocumentNoText      = "document.no_text_layer"
)

const (
	// readDocumentMaxBytes keeps a hostile file from being slurped whole; the
	// parsers below buffer (DOCX/XLSX zip entries), so the cap has to bound
	// memory, not just runtime.
	readDocumentMaxBytes = 64 << 20
	// readDocumentDefaultLines mirrors read_file's window so the first call
	// behaves the way every other read does.
	readDocumentDefaultLines = 2000
	// readDocumentSniffBytes is the header window the format sniffer reads.
	readDocumentSniffBytes = 8
	// readDocumentCellBudget bounds one XLSX sheet's rendered text so a wide
	// sheet cannot push the response past the tool-result budget on its own.
	readDocumentCellBudget = 1 << 20
)

func init() { tool.RegisterBuiltin(readDocument{}) }

// readDocument extracts the text layer of a PDF, Word (.docx) or Excel
// (.xlsx/.csv) document. It reads one confined file, never renders pictures and
// never runs code, so a scanned page reports its lack instead of returning
// nothing.
type readDocument struct {
	workDir     string
	netRoots    []string
	readRoots   []string
	paths       *PathResolver
	forbidRoots []string
	// maxBytes is for tests; zero means the real one.
	maxBytes int64
	// openPDF is for tests; zero means the real parser.
	openPDF func(path string) (*pdf.Reader, error)
}

func (readDocument) Name() string { return "read_document" }

func (readDocument) Description() string {
	return "Read the text layer of a document: PDF, Word (.docx), Excel (.xlsx) or CSV. Extracts text only — pictures, layout and scanned pages without a text layer are not read. Use offset/limit to page through long output like read_file."
}

func (readDocument) Schema() json.RawMessage {
	return json.RawMessage(`{
"type":"object",
"properties":{
  "path":{"type":"string","description":"Document path (.pdf, .docx, .xlsx or .csv)"},
  "sheet":{"type":"string","description":"xlsx only: sheet name to read (default first)"},
  "offset":{"type":"integer","description":"0-based line offset (default 0)","minimum":0},
  "limit":{"type":"integer","description":"Maximum lines to return (default 2000)","minimum":1}
},
"required":["path"]
}`)
}

func (readDocument) ReadOnly() bool { return true }

func (readDocument) Reach() tool.Reach { return tool.ReachLocalRead }

// SnipHint mirrors read_file: document text reads best from the head, with a
// short tail kept when an old read is shortened.
func (readDocument) SnipHint() tool.SnipHint {
	return tool.SnipHint{Head: 120, Tail: 12, HeadChars: 12000, TailChars: 2000}
}

func (readDocument) Paged() bool { return true }

// RootsFor names the folder the call acts under, like every other read tool.
func (r readDocument) RootsFor(args json.RawMessage) []tool.Root {
	return pathRoots(r.workDir, r.paths, pathArg(args, "path"))
}

// ReadTarget resolves the same path Execute will, so a spilled result is
// recognised by where it points.
func (r readDocument) ReadTarget(args json.RawMessage) string {
	var p struct {
		Path string `json:"path"`
	}
	if json.Unmarshal(args, &p) != nil || p.Path == "" {
		return ""
	}
	return resolveReadablePath(r.workDir, p.Path, r.paths).Path
}

func (r readDocument) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	var p struct {
		Path   string `json:"path"`
		Sheet  string `json:"sheet"`
		Offset int    `json:"offset,omitempty"`
		Limit  int    `json:"limit,omitempty"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("invalid args: %w", err)
	}
	if p.Path == "" {
		return "", fmt.Errorf("path is required")
	}
	rp := resolveReadablePath(r.workDir, p.Path, r.paths)
	if err := rp.refuseNetwork(r.netRoots); err != nil {
		return "", err
	}
	if err := confineScope(r.readRoots, rp.Path); err != nil {
		return "", err
	}
	if confineRead(r.forbidRoots, rp.Path) {
		return "", &os.PathError{Op: "open", Path: rp.Path, Err: os.ErrNotExist}
	}

	limit := r.maxBytes
	if limit <= 0 {
		limit = readDocumentMaxBytes
	}
	st, err := os.Stat(rp.Path)
	if err != nil {
		if rp.External {
			return "", fmt.Errorf("read %s: %s", rp.DisplayPath, rp.ErrorText(err))
		}
		return "", fmt.Errorf("read %s: %w", rp.DisplayPath, err)
	}
	if st.IsDir() {
		return "", fmt.Errorf("%s is a directory, not a document — use the ls tool to list it, or read a file inside it", rp.DisplayPath)
	}
	if st.Size() > limit {
		return "", tool.Refusal{Code: CodeDocumentTooLarge, Message: fmt.Sprintf("%s is %d bytes; read_document reads files up to %d bytes", rp.DisplayPath, st.Size(), limit)}
	}

	kind, err := r.sniffDocument(rp.Path)
	if err != nil {
		return "", err
	}

	var text string
	switch kind {
	case "pdf":
		text, err = r.readPDF(rp.Path, ctx)
	case "docx":
		text, err = readDocx(rp.Path)
	case "xlsx":
		text, err = readXlsx(rp.Path, p.Sheet)
	case "csv":
		text, err = r.readCsvPage(rp)
	default:
		return "", tool.Refusal{Code: CodeDocumentUnsupported, Message: fmt.Sprintf("%s is not a format read_document reads (PDF, .docx, .xlsx, .csv); use read_file for plain text", rp.DisplayPath)}
	}
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(text) == "" {
		if kind == "pdf" {
			return "", tool.Refusal{Code: CodeDocumentNoText, Message: fmt.Sprintf("%s has no extractable text layer — it is likely scanned images; OCR is not built in", rp.DisplayPath)}
		}
		return "", tool.Refusal{Code: CodeDocumentNoText, Message: fmt.Sprintf("%s has no text content", rp.DisplayPath)}
	}

	if p.Offset < 0 {
		p.Offset = 0
	}
	if p.Limit <= 0 {
		p.Limit = readDocumentDefaultLines
	}
	return pageText(text, p.Offset, p.Limit, rp.DisplayPath, kind)
}

// sniffDocument names the format from the file's own bytes: an extension lie
// must not decide which parser runs.
func (r readDocument) sniffDocument(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	defer f.Close()
	if err := confineOpened(r.readRoots, f); err != nil {
		return "", err
	}
	head := make([]byte, readDocumentSniffBytes)
	n, _ := io.ReadFull(f, head)
	switch {
	case n >= 5 && string(head[:5]) == "%PDF-":
		return "pdf", nil
	case n >= 4 && bytes.Equal(head[:4], []byte{'P', 'K', 3, 4}):
		// OOXML is a zip; name the part inside rather than trusting the suffix.
		return zipDocumentKind(path)
	case n > 0 && bytes.ContainsRune(head[:n], 0):
		return "", tool.Refusal{Code: CodeDocumentUnsupported, Message: fmt.Sprintf("%s is a binary format read_document does not read (PDF, .docx, .xlsx, .csv only)", path)}
	default:
		if strings.EqualFold(filepath.Ext(path), ".csv") {
			return "csv", nil
		}
		// Text-like files are read by read_file, not here: keep the refusal
		// pointed at formats this tool owns.
		return "", tool.Refusal{Code: CodeDocumentUnsupported, Message: fmt.Sprintf("%s is not a format read_document reads (PDF, .docx, .xlsx, .csv); use read_file for plain text", path)}
	}
}

// zipDocumentKind looks for the OOXML marker parts inside a zip container.
func zipDocumentKind(path string) (string, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		switch f.Name {
		case "word/document.xml":
			return "docx", nil
		case "xl/workbook.xml":
			return "xlsx", nil
		}
	}
	return "", tool.Refusal{Code: CodeDocumentUnsupported, Message: fmt.Sprintf("%s is a zip archive but not a .docx or .xlsx document", path)}
}

func (r readDocument) readPDF(path string, ctx context.Context) (string, error) {
	open := r.openPDF
	if open == nil {
		open = pdf.Open
	}
	reader, err := open(path)
	if err != nil {
		if errors.Is(err, pdf.ErrInvalidPassword) {
			return "", tool.Refusal{Code: CodeDocumentEncrypted, Message: fmt.Sprintf("%s is encrypted; read_document cannot open it without a password", path)}
		}
		return "", fmt.Errorf("read %s: %w", path, err)
	}

	var buf bytes.Buffer
	for i := 1; i <= reader.NumPage(); i++ {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		// Page() is 1-based here despite its num--; Page(0) walks the page tree
		// into a spin, so the loop runs over the documented numbering.
		page := reader.Page(i)
		text, err := page.GetPlainText(nil)
		if err != nil {
			continue // a page without a text layer must not sink the document
		}
		buf.WriteString(fmt.Sprintf("\n--- page %d ---\n", i))
		buf.WriteString(text)
	}
	return buf.String(), nil
}

// readDocx extracts paragraphs from word/document.xml: each <w:p> is one line,
// <w:tab>/<w:br> become spacing, everything else is literal text.
func readDocx(path string) (string, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name != "word/document.xml" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return "", fmt.Errorf("read %s: %w", path, err)
		}
		defer rc.Close()
		dec := xml.NewDecoder(rc)
		var buf bytes.Buffer
		var para strings.Builder
		for {
			tok, err := dec.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				return "", fmt.Errorf("read %s: %w", path, err)
			}
			switch t := tok.(type) {
			case xml.StartElement:
				switch t.Name.Local {
				case "p":
					para.Reset()
				case "tab", "br":
					para.WriteByte(' ')
				case "t":
					var s string
					if err := dec.DecodeElement(&s, &t); err == nil {
						para.WriteString(s)
					}
				}
			case xml.EndElement:
				if t.Name.Local == "p" {
					line := strings.TrimRight(para.String(), " ")
					buf.WriteString(line)
					buf.WriteByte('\n')
				}
			}
		}
		return buf.String(), nil
	}
	return "", fmt.Errorf("read %s: word/document.xml not found", path)
}

// readXlsx renders one sheet as pipe-delimited rows. Shared strings are read
// once; inline cells fall back to their own text.
func readXlsx(path, sheet string) (string, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	defer zr.Close()

	shared, err := xlsxSharedStrings(&zr.Reader)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	names, files := xlsxSheets(&zr.Reader)
	if len(names) == 0 {
		return "", fmt.Errorf("read %s: no worksheets found", path)
	}
	idx := 0
	if sheet != "" {
		idx = -1
		for i, n := range names {
			if strings.EqualFold(n, sheet) {
				idx = i
				break
			}
		}
		if idx < 0 {
			return "", tool.Refusal{Code: CodeDocumentUnsupported, Message: fmt.Sprintf("%s has no sheet named %q; sheets: %s", path, sheet, strings.Join(names, ", "))}
		}
	}
	return renderXlsxSheet(files[idx], shared)
}

func xlsxSharedStrings(zr *zip.Reader) ([]string, error) {
	for _, f := range zr.File {
		if f.Name != "xl/sharedStrings.xml" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		dec := xml.NewDecoder(rc)
		var out []string
		var cur strings.Builder
		inSi, inT := false, false
		for {
			tok, err := dec.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			switch t := tok.(type) {
			case xml.StartElement:
				switch t.Name.Local {
				case "si":
					inSi, cur = true, strings.Builder{}
				case "t":
					inT = true
				}
			case xml.EndElement:
				switch t.Name.Local {
				case "t":
					inT = false
				case "si":
					if inSi {
						out = append(out, cur.String())
					}
					inSi = false
				}
			case xml.CharData:
				if inSi && inT {
					cur.Write(t)
				}
			}
		}
		return out, nil
	}
	return nil, nil
}

func xlsxSheets(zr *zip.Reader) ([]string, []*zip.File) {
	var names []*zip.File
	var files []string
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "xl/worksheets/sheet") && strings.HasSuffix(f.Name, ".xml") {
			base := strings.TrimSuffix(strings.TrimPrefix(f.Name, "xl/worksheets/sheet"), ".xml")
			files = append(files, "sheet"+base)
			names = append(names, f)
		}
	}
	return files, names
}

func renderXlsxSheet(f *zip.File, shared []string) (string, error) {
	rc, err := f.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	dec := xml.NewDecoder(rc)
	var buf bytes.Buffer
	var row strings.Builder
	var cell strings.Builder
	wrote := 0
	flushRow := func() {
		if row.Len() > 0 {
			buf.WriteString(strings.TrimRight(row.String(), "|"))
			buf.WriteByte('\n')
			wrote += row.Len()
			row.Reset()
		}
	}
	depth := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "row":
				row.Reset()
			case "c":
				cell.Reset()
				depth++
			case "v", "t":
				if depth > 0 {
					var s string
					if err := dec.DecodeElement(&s, &t); err == nil {
						cell.WriteString(s)
					}
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "c":
				if depth > 0 {
					depth--
					text := cell.String()
					if ref, err := strconv.Atoi(text); err == nil && ref >= 0 && ref < len(shared) {
						text = shared[ref]
					}
					row.WriteString(text)
					row.WriteByte('|')
				}
			case "row":
				flushRow()
				if wrote > readDocumentCellBudget {
					break
				}
			}
		}
	}
	flushRow()
	return buf.String(), nil
}

// readCsvPage passes a CSV through with its own line structure; it exists so
// "read this table" has one tool answer regardless of delimiter.
func (r readDocument) readCsvPage(rp ResolvedPath) (string, error) {
	f, err := os.Open(rp.Path)
	if err != nil {
		if rp.External {
			return "", fmt.Errorf("read %s: %s", rp.DisplayPath, rp.ErrorText(err))
		}
		return "", fmt.Errorf("read %s: %w", rp.DisplayPath, err)
	}
	defer f.Close()
	if err := confineOpened(r.readRoots, f); err != nil {
		return "", err
	}
	data, err := io.ReadAll(io.LimitReader(f, readDocumentCellBudget))
	if err != nil {
		return "", fmt.Errorf("read %s: %w", rp.DisplayPath, err)
	}
	return string(data), nil
}

// pageText windows the extracted text like read_file windows a text file and
// stamps the same numbered-line shape edit tools target.
func pageText(text string, offset, limit int, displayPath, kind string) (string, error) {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	total := len(lines)
	if offset >= total {
		return "", fmt.Errorf("offset %d is past the end of %s (%d lines)", offset, displayPath, total)
	}
	end := offset + limit
	if end > total {
		end = total
	}
	var buf bytes.Buffer
	for i := offset; i < end; i++ {
		fmt.Fprintf(&buf, "%6d→%s\n", i+1, lines[i])
	}
	fmt.Fprintf(&buf, "[%d lines total; showing %d-%d of %s (%s)]", total, offset+1, end, displayPath, kind)
	if end < total {
		fmt.Fprintf(&buf, "\n[continue with offset=%d]", end)
	}
	return buf.String(), nil
}
