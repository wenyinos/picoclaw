package fstools

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeSyntheticZip(t *testing.T, dest string, files map[string][]byte) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("Create(%s): %v", name, err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatalf("Write(%s): %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("Close zip: %v", err)
	}
	if err := os.WriteFile(dest, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("WriteFile(%s): %v", dest, err)
	}
}

func TestReadOfficeTool_DOCX(t *testing.T) {
	dir := t.TempDir()
	docPath := filepath.Join(dir, "sample.docx")
	docXML := `<?xml version="1.0" encoding="UTF-8"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body>
    <w:p><w:r><w:t>Hello World</w:t></w:r></w:p>
    <w:p><w:r><w:t>中文段落</w:t></w:r></w:p>
    <w:tbl>
      <w:tr>
        <w:tc><w:p><w:r><w:t>ColA</w:t></w:r></w:p></w:tc>
        <w:tc><w:p><w:r><w:t>ColB</w:t></w:r></w:p></w:tc>
      </w:tr>
      <w:tr>
        <w:tc><w:p><w:r><w:t>Val1</w:t></w:r></w:p></w:tc>
        <w:tc><w:p><w:r><w:t>Val2</w:t></w:r></w:p></w:tc>
      </w:tr>
    </w:tbl>
  </w:body>
</w:document>`
	writeSyntheticZip(t, docPath, map[string][]byte{
		"word/document.xml": []byte(docXML),
	})

	tool := NewReadOfficeTool(dir, true)
	res := tool.Execute(context.Background(), map[string]any{"path": "sample.docx"})
	if res.IsError {
		t.Fatalf("unexpected error: %s", res.ForLLM)
	}
	for _, want := range []string{"Hello World", "中文段落", "ColA\tColB", "Val1\tVal2"} {
		if !strings.Contains(res.ForLLM, want) {
			t.Errorf("expected %q in output, got:\n%s", want, res.ForLLM)
		}
	}
}

func TestReadOfficeTool_XLSX(t *testing.T) {
	dir := t.TempDir()
	xlsxPath := filepath.Join(dir, "book.xlsx")
	sharedStrings := `<?xml version="1.0" encoding="UTF-8"?>
<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <si><t>Name</t></si>
  <si><t>Score</t></si>
  <si><t>Alice</t></si>
</sst>`
	sheet1 := `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1">
      <c r="A1" t="s"><v>0</v></c>
      <c r="B1" t="s"><v>1</v></c>
    </row>
    <row r="2">
      <c r="A2" t="s"><v>2</v></c>
      <c r="B2"><v>95</v></c>
    </row>
  </sheetData>
</worksheet>`
	sheet2 := `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1">
      <c r="A1" t="inlineStr"><is><t>SecondSheet</t></is></c>
    </row>
  </sheetData>
</worksheet>`
	writeSyntheticZip(t, xlsxPath, map[string][]byte{
		"xl/sharedStrings.xml":     []byte(sharedStrings),
		"xl/worksheets/sheet2.xml": []byte(sheet2),
		"xl/worksheets/sheet1.xml": []byte(sheet1),
	})

	tool := NewReadOfficeTool(dir, true)
	res := tool.Execute(context.Background(), map[string]any{"path": "book.xlsx"})
	if res.IsError {
		t.Fatalf("unexpected error: %s", res.ForLLM)
	}
	idx1 := strings.Index(res.ForLLM, "=== sheet1 ===")
	idx2 := strings.Index(res.ForLLM, "=== sheet2 ===")
	if idx1 < 0 || idx2 < 0 || idx1 > idx2 {
		t.Fatalf("expected sheet1 before sheet2, got:\n%s", res.ForLLM)
	}
	for _, want := range []string{"Name\tScore", "Alice\t95", "SecondSheet"} {
		if !strings.Contains(res.ForLLM, want) {
			t.Errorf("expected %q in output, got:\n%s", want, res.ForLLM)
		}
	}
}

func TestReadOfficeTool_PPTX_Order(t *testing.T) {
	dir := t.TempDir()
	pptxPath := filepath.Join(dir, "deck.pptx")
	makeSlide := func(text string) []byte {
		return []byte(fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<p:sld xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"
       xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:cSld><p:spTree><p:sp><p:txBody>
    <a:p><a:r><a:t>%s</a:t></a:r></a:p>
  </p:txBody></p:sp></p:spTree></p:cSld>
</p:sld>`, text))
	}
	writeSyntheticZip(t, pptxPath, map[string][]byte{
		"ppt/slides/slide10.xml": makeSlide("Ten"),
		"ppt/slides/slide2.xml":  makeSlide("Two"),
		"ppt/slides/slide1.xml":  makeSlide("One"),
	})

	tool := NewReadOfficeTool(dir, true)
	res := tool.Execute(context.Background(), map[string]any{"path": "deck.pptx"})
	if res.IsError {
		t.Fatalf("unexpected error: %s", res.ForLLM)
	}
	i1 := strings.Index(res.ForLLM, "One")
	i2 := strings.Index(res.ForLLM, "Two")
	i10 := strings.Index(res.ForLLM, "Ten")
	if i1 < 0 || i2 < 0 || i10 < 0 || !(i1 < i2 && i2 < i10) {
		t.Fatalf("expected slides ordered 1, 2, 10, got:\n%s", res.ForLLM)
	}
}

func TestReadOfficeTool_RejectsNonStandardZipPaths(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name  string
		entry string
	}{
		{name: "parent traversal", entry: "../evil.xml"},
		{name: "absolute path", entry: "/etc/passwd"},
		{name: "backslash path", entry: `word\document.xml`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(dir, strings.ReplaceAll(tc.name, " ", "_")+".docx")
			writeSyntheticZip(t, p, map[string][]byte{
				tc.entry: []byte("<xml/>"),
			})
			tool := NewReadOfficeTool(dir, true)
			res := tool.Execute(context.Background(), map[string]any{"path": filepath.Base(p)})
			if !res.IsError {
				t.Fatalf("expected error for entry %q, got success", tc.entry)
			}
		})
	}
}

func TestReadOfficeTool_RejectsTooManyEntries(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "many.docx")
	files := make(map[string][]byte, maxOfficeZipEntries+2)
	for i := range maxOfficeZipEntries + 2 {
		files[fmt.Sprintf("item-%d.xml", i)] = []byte("x")
	}
	writeSyntheticZip(t, p, files)

	tool := NewReadOfficeTool(dir, true)
	res := tool.Execute(context.Background(), map[string]any{"path": "many.docx"})
	if !res.IsError || !strings.Contains(res.ForLLM, "too many entries") {
		t.Fatalf("expected too many entries error, got IsError=%v ForLLM=%q", res.IsError, res.ForLLM)
	}
}

func TestReadOfficeTool_RejectsOversizedEntry(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "bomb.docx")
	// Compress > 10 MiB of zeros (tiny on disk, rejected by size guard).
	writeSyntheticZip(t, p, map[string][]byte{
		"word/document.xml": make([]byte, maxOfficeEntryBytes+1),
	})

	tool := NewReadOfficeTool(dir, true)
	res := tool.Execute(context.Background(), map[string]any{"path": "bomb.docx"})
	if !res.IsError || !strings.Contains(res.ForLLM, "byte limit") {
		t.Fatalf("expected byte limit error, got IsError=%v ForLLM=%q", res.IsError, res.ForLLM)
	}
}

func TestReadOfficeTool_WorkspaceBoundaryAndTruncation(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.docx")
	writeSyntheticZip(t, outside, map[string][]byte{
		"word/document.xml": []byte(
			`<w:document><w:body><w:p><w:r><w:t>secret</w:t></w:r></w:p></w:body></w:document>`,
		),
	})
	tool := NewReadOfficeTool(dir, true)
	if res := tool.Execute(context.Background(), map[string]any{"path": outside}); !res.IsError {
		t.Fatalf("expected access denied for outside path, got: %s", res.ForLLM)
	}

	docPath := filepath.Join(dir, "long.docx")
	longText := strings.Repeat("A", 300)
	writeSyntheticZip(t, docPath, map[string][]byte{
		"word/document.xml": []byte(
			`<w:document><w:body><w:p><w:r><w:t>` + longText + `</w:t></w:r></w:p></w:body></w:document>`,
		),
	})
	res := tool.Execute(context.Background(), map[string]any{"path": "long.docx", "max_chars": float64(120)})
	if res.IsError {
		t.Fatalf("unexpected error: %s", res.ForLLM)
	}
	if !strings.Contains(res.ForLLM, "[Content truncated due to size limit]") {
		t.Fatalf("expected truncation notice, got: %s", res.ForLLM)
	}
}
