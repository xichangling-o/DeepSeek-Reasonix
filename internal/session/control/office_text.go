package control

import (
	"archive/zip"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"sort"
	"strconv"
	"strings"
)

// Office documents are zip containers of XML parts, so their text comes out
// with the standard library alone: no external tool, no Python fallback, no
// download. Extraction runs only when a turn actually references the file,
// streams each XML part through a token decoder, and caps every part's read,
// so a 25 MB deck costs milliseconds and a fixed buffer, not a full unzip.
const maxOfficePartBytes = 64 << 20

// extractOfficeText pulls the readable text out of a docx, pptx or xlsx.
// The result is plain text with paragraph breaks — enough for a model to
// answer questions about the document, which is what the @ reference is for.
func extractOfficeText(path, ext string) (string, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return "", err
	}
	defer zr.Close()
	switch ext {
	case ".docx":
		return extractDocxText(&zr.Reader)
	case ".pptx":
		return extractPptxText(&zr.Reader)
	case ".xlsx":
		return extractXlsxText(&zr.Reader)
	}
	return "", fmt.Errorf("unsupported document type %q", ext)
}

// extractDocxText walks word/document.xml: every <w:p> is a paragraph, every
// <w:t> a run of text inside it, <w:tab/> and <w:br/> are whitespace the
// author placed on purpose.
func extractDocxText(zr *zip.Reader) (string, error) {
	f := findPart(zr, "word/document.xml")
	if f == nil {
		return "", fmt.Errorf("word/document.xml not found — not a Word document?")
	}
	rc, err := openCapped(f)
	if err != nil {
		return "", err
	}
	defer rc.Close()

	var b strings.Builder
	paragraph := false
	dec := xml.NewDecoder(rc)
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
			case "p":
				paragraph = true
			case "t":
				writeDecoded(&b, dec)
			case "tab":
				b.WriteByte('\t')
			case "br":
				b.WriteByte('\n')
			}
		case xml.EndElement:
			if t.Name.Local == "p" && paragraph {
				b.WriteByte('\n')
				paragraph = false
			}
		}
	}
	return b.String(), nil
}

// extractPptxText reads each slide's <a:t> runs, slides in numeric order so
// page numbers in the text match the deck.
func extractPptxText(zr *zip.Reader) (string, error) {
	type slide struct {
		n    int
		name string
	}
	var slides []slide
	for _, f := range zr.File {
		base := path.Base(f.Name)
		if strings.HasPrefix(path.Dir(f.Name), "ppt/slides") && strings.HasPrefix(base, "slide") && strings.HasSuffix(base, ".xml") {
			if n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(base, "slide"), ".xml")); err == nil {
				slides = append(slides, slide{n, f.Name})
			}
		}
	}
	if len(slides) == 0 {
		return "", fmt.Errorf("ppt/slides/*.xml not found — not a PowerPoint document?")
	}
	sort.Slice(slides, func(i, j int) bool { return slides[i].n < slides[j].n })

	var b strings.Builder
	for _, s := range slides {
		f := findPart(zr, s.name)
		if f == nil {
			continue
		}
		rc, err := openCapped(f)
		if err != nil {
			return "", err
		}
		var page strings.Builder
		dec := xml.NewDecoder(rc)
		for {
			tok, err := dec.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				rc.Close()
				return "", err
			}
			if t, ok := tok.(xml.StartElement); ok && t.Name.Local == "t" {
				writeDecoded(&page, dec)
			}
		}
		rc.Close()
		if page.Len() > 0 {
			fmt.Fprintf(&b, "\n[slide %d]\n%s", s.n, page.String())
		}
	}
	return b.String(), nil
}

// extractXlsxText reads the shared-string table, which holds every text cell
// in the workbook. Cell positions and formulas are not reconstructed — the
// strings are what a question about the sheet's content needs.
func extractXlsxText(zr *zip.Reader) (string, error) {
	f := findPart(zr, "xl/sharedStrings.xml")
	if f == nil {
		return "", fmt.Errorf("xl/sharedStrings.xml not found — not an Excel document?")
	}
	rc, err := openCapped(f)
	if err != nil {
		return "", err
	}
	defer rc.Close()

	var b strings.Builder
	dec := xml.NewDecoder(rc)
	inItem := false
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
			if t.Name.Local == "si" {
				inItem = true
			} else if inItem && t.Name.Local == "t" {
				writeDecoded(&b, dec)
			}
		case xml.EndElement:
			if t.Name.Local == "si" {
				inItem = false
				b.WriteByte('\n')
			}
		}
	}
	return b.String(), nil
}

func findPart(zr *zip.Reader, name string) *zip.File {
	for _, f := range zr.File {
		if f.Name == name {
			return f
		}
	}
	return nil
}

// readOfficeRef is the @-reference answer for Word, PowerPoint and Excel
// files: extracted text where the binary used to hide, with the same
// truncation and honest-failure wording the PDF path uses.
func readOfficeRef(path, ext string, size int64) string {
	label := strings.ToUpper(strings.TrimPrefix(ext, "."))
	text, err := extractOfficeText(path, ext)
	if err != nil {
		return fmt.Sprintf("[%s file %s, %d bytes — text extraction unavailable: %v]", label, path, size, err)
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return fmt.Sprintf("[%s file %s, %d bytes — no extractable text found. It may contain only images or embedded objects.]", label, path, size)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[%s text extracted from %s", label, path)
	if len(text) > maxFileRefBytes {
		text = text[:maxFileRefBytes]
		fmt.Fprintf(&b, "; truncated to the first %d bytes", maxFileRefBytes)
	}
	b.WriteString("]\n")
	b.WriteString(text)
	return b.String()
}

// openCapped guards against a part whose header lies about its size: the
// reader stops at the cap instead of ballooning the extraction's memory.
func openCapped(f *zip.File) (io.ReadCloser, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	return io.NopCloser(io.LimitReader(rc, maxOfficePartBytes)), nil
}

// writeDecoded copies the character data of the element being read, so XML
// entities (&amp;, &#x2026;) arrive as the characters the author typed.
func writeDecoded(b *strings.Builder, dec *xml.Decoder) {
	for {
		tok, err := dec.Token()
		if err != nil {
			return
		}
		if ch, ok := tok.(xml.CharData); ok {
			b.Write(ch)
			continue
		}
		if _, ok := tok.(xml.EndElement); ok {
			return
		}
	}
}
