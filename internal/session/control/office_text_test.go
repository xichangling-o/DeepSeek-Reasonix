package control

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reasonix/internal/base/testenv"
)

// A minimal docx: two paragraphs, one with a tab and a line break, so the
// extraction must show the author's layout, not raw XML.
func writeZip(t *testing.T, dir, name string, parts map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	names := make([]string, 0, len(parts))
	for n := range parts {
		names = append(names, n)
	}
	for _, n := range names {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(parts[n])); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestExtractDocxParagraphs(t *testing.T) {
	p := writeZip(t, testenv.TempDir(t), "doc.docx", map[string]string{
		"word/document.xml": `<w:document xmlns:w="w"><w:body>` +
			`<w:p><w:r><w:t>first paragraph</w:t></w:r></w:p>` +
			`<w:p><w:r><w:t>a</w:t></w:r><w:tab/><w:r><w:t>b</w:t><w:br/><w:t>c</w:t></w:r></w:p>` +
			`</w:body></w:document>`,
	})
	text, err := extractOfficeText(p, ".docx")
	if err != nil {
		t.Fatal(err)
	}
	want := "first paragraph\na\tb\nc\n"
	if text != want {
		t.Fatalf("docx text = %q, want %q", text, want)
	}
}

func TestExtractPptxSlidesInNumericOrder(t *testing.T) {
	p := writeZip(t, testenv.TempDir(t), "deck.pptx", map[string]string{
		// slide10 sorts before slide2 alphabetically; the deck must not.
		"ppt/slides/slide2.xml":  `<p:sld xmlns:p="p"><p:txBody><a:p><a:t>second slide</a:t></a:p></p:txBody></p:sld>`,
		"ppt/slides/slide10.xml": `<p:sld xmlns:p="p"><p:txBody><a:p><a:t>tenth slide</a:t></a:p></p:txBody></p:sld>`,
		"ppt/slides/slide1.xml":  `<p:sld xmlns:p="p"><p:txBody><a:p><a:t>first slide</a:t></a:p></p:txBody></p:sld>`,
	})
	text, err := extractOfficeText(p, ".pptx")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"[slide 1]\nfirst slide", "[slide 2]\nsecond slide", "[slide 10]\ntenth slide"} {
		if !strings.Contains(text, want) {
			t.Fatalf("pptx text missing %q:\n%s", want, text)
		}
	}
	if strings.Index(text, "tenth slide") < strings.Index(text, "second slide") {
		t.Fatal("slide 10 must come after slide 2, not string order")
	}
}

func TestExtractXlsxSharedStrings(t *testing.T) {
	p := writeZip(t, testenv.TempDir(t), "book.xlsx", map[string]string{
		"xl/sharedStrings.xml": `<sst xmlns="x"><si><t>plain cell</t></si><si><r><t>rich </t></r><r><t>text</t></r></si></sst>`,
	})
	text, err := extractOfficeText(p, ".xlsx")
	if err != nil {
		t.Fatal(err)
	}
	want := "plain cell\nrich text\n"
	if text != want {
		t.Fatalf("xlsx text = %q, want %q", text, want)
	}
}

func TestExtractOfficeTextRefusesCorruptArchive(t *testing.T) {
	p := filepath.Join(testenv.TempDir(t), "broken.docx")
	if err := os.WriteFile(p, []byte("PK\x03\x04 garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := extractOfficeText(p, ".docx"); err == nil {
		t.Fatal("a corrupt archive must be an error, not empty text")
	}
}

func TestOfficeXMLText(t *testing.T) {
	// The quick check above shows whether the text lands in the model's view.
	t.Run("docx", func(t *testing.T) {
		dir := testenv.TempDir(t)
		p := writeZip(t, dir, "report.docx", map[string]string{
			"word/document.xml": `<w:document xmlns:w="w"><w:body><w:p><w:r><w:t>budget &amp; forecast</w:t></w:r></w:p></w:body></w:document>`,
		})
		out := readOfficeRef(p, ".docx", 1234)
		if !strings.Contains(out, "budget & forecast") {
			t.Fatalf("entities must decode to characters:\n%s", out)
		}
		if !strings.HasPrefix(out, "[DOCX text extracted from") {
			t.Fatalf("missing provenance note:\n%s", out)
		}
	})
}
