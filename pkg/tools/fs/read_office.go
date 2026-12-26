package fstools

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	defaultReadOfficeMaxChars = 50000
	maxReadOfficeChars        = 200000
	maxOfficeZipEntries       = 1000
	maxOfficeEntryBytes       = 10 << 20 // 10 MiB per entry
	maxOfficeTotalBytes       = 32 << 20 // 32 MiB total uncompressed
)

// ReadOfficeTool extracts plain text from OOXML Office documents (.docx, .xlsx, .pptx)
// using only the Go standard library.
type ReadOfficeTool struct {
	workspace  string
	restrict   bool
	allowPaths []*regexp.Regexp
}

func NewReadOfficeTool(workspace string, restrict bool, allowPaths ...[]*regexp.Regexp) *ReadOfficeTool {
	var patterns []*regexp.Regexp
	if len(allowPaths) > 0 {
		patterns = allowPaths[0]
	}
	return &ReadOfficeTool{
		workspace:  workspace,
		restrict:   restrict,
		allowPaths: patterns,
	}
}

func (t *ReadOfficeTool) Name() string { return "read_office" }

func (t *ReadOfficeTool) Description() string {
	return "Extract readable text from Office documents (.docx, .xlsx, .pptx) within the workspace or allowed paths."
}

func (t *ReadOfficeTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path": map[string]any{
				"type":        "string",
				"description": "Path to the Office document (.docx, .xlsx, or .pptx). Relative paths are resolved from workspace.",
			},
			"max_chars": map[string]any{
				"type":        "integer",
				"description": "Maximum number of characters to return (default 50000, max 200000).",
				"minimum":     100.0,
				"maximum":     float64(maxReadOfficeChars),
			},
		},
		"required": []string{"path"},
	}
}

func (t *ReadOfficeTool) Execute(_ context.Context, args map[string]any) *ToolResult {
	rawPath, _ := args["path"].(string)
	if strings.TrimSpace(rawPath) == "" {
		return ErrorResult("path is required")
	}

	resolvedPath, err := validatePathWithAllowPaths(rawPath, t.workspace, t.restrict, t.allowPaths)
	if err != nil {
		return ErrorResult(err.Error())
	}

	maxChars := defaultReadOfficeMaxChars
	if mc, ok := args["max_chars"].(float64); ok {
		if int(mc) > 0 {
			maxChars = int(mc)
		}
	}
	if maxChars > maxReadOfficeChars {
		maxChars = maxReadOfficeChars
	}

	ext := strings.ToLower(filepath.Ext(resolvedPath))
	switch ext {
	case ".docx", ".xlsx", ".pptx":
	default:
		return ErrorResult(fmt.Sprintf("unsupported office file extension %q (supported: .docx, .xlsx, .pptx)", ext))
	}

	zr, err := zip.OpenReader(resolvedPath)
	if err != nil {
		return ErrorResult(fmt.Sprintf("failed to open office document: %v", err))
	}
	defer zr.Close()

	entries, err := validateOfficeZip(&zr.Reader)
	if err != nil {
		return ErrorResult(fmt.Sprintf("invalid office document archive: %v", err))
	}

	var totalRead int64
	readEntry := func(f *zip.File) ([]byte, error) {
		return readOfficeZipEntry(f, &totalRead)
	}

	var text string
	switch ext {
	case ".docx":
		text, err = extractDOCXText(entries, readEntry)
	case ".xlsx":
		text, err = extractXLSXText(entries, readEntry)
	case ".pptx":
		text, err = extractPPTXText(entries, readEntry)
	}
	if err != nil {
		return ErrorResult(fmt.Sprintf("failed to extract %s text: %v", ext, err))
	}

	runes := []rune(text)
	truncated := len(runes) > maxChars
	if truncated {
		text = string(runes[:maxChars]) + "\n[Content truncated due to size limit]"
	}

	return NewToolResult(text)
}

func validateOfficeZip(zr *zip.Reader) (map[string]*zip.File, error) {
	if len(zr.File) > maxOfficeZipEntries {
		return nil, fmt.Errorf("archive has too many entries (%d > %d)", len(zr.File), maxOfficeZipEntries)
	}
	entries := make(map[string]*zip.File, len(zr.File))
	var declaredTotal uint64
	for _, f := range zr.File {
		if err := validateOfficeZipEntryName(f.Name); err != nil {
			return nil, err
		}
		if f.UncompressedSize64 > maxOfficeEntryBytes {
			return nil, fmt.Errorf("entry %q exceeds %d byte limit", f.Name, maxOfficeEntryBytes)
		}
		if declaredTotal > maxOfficeTotalBytes-f.UncompressedSize64 {
			return nil, fmt.Errorf("archive total uncompressed size exceeds %d byte limit", maxOfficeTotalBytes)
		}
		declaredTotal += f.UncompressedSize64
		entries[path.Clean(f.Name)] = f
	}
	return entries, nil
}

func validateOfficeZipEntryName(name string) error {
	if name == "" {
		return fmt.Errorf("archive contains empty entry name")
	}
	if strings.ContainsRune(name, '\x00') || strings.Contains(name, `\`) {
		return fmt.Errorf("archive contains invalid entry path %q", name)
	}
	if strings.HasPrefix(name, "/") {
		return fmt.Errorf("archive contains absolute entry path %q", name)
	}
	cleaned := path.Clean(name)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return fmt.Errorf("archive contains non-standard entry path %q", name)
	}
	return nil
}

func readOfficeZipEntry(f *zip.File, totalRead *int64) ([]byte, error) {
	remainingTotal := int64(maxOfficeTotalBytes) - *totalRead
	if remainingTotal <= 0 {
		return nil, fmt.Errorf("archive total uncompressed size exceeds %d byte limit", maxOfficeTotalBytes)
	}
	entryLimit := min(int64(maxOfficeEntryBytes), remainingTotal)

	rc, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("open zip entry %q: %w", f.Name, err)
	}
	defer rc.Close()

	data, err := io.ReadAll(io.LimitReader(rc, entryLimit+1))
	if err != nil {
		return nil, fmt.Errorf("read zip entry %q: %w", f.Name, err)
	}
	if int64(len(data)) > entryLimit {
		if int64(len(data)) > maxOfficeEntryBytes {
			return nil, fmt.Errorf("entry %q exceeds %d byte limit", f.Name, maxOfficeEntryBytes)
		}
		return nil, fmt.Errorf("archive total uncompressed size exceeds %d byte limit", maxOfficeTotalBytes)
	}
	*totalRead += int64(len(data))
	return data, nil
}

func extractDOCXText(entries map[string]*zip.File, readEntry func(*zip.File) ([]byte, error)) (string, error) {
	docFile, ok := entries["word/document.xml"]
	if !ok {
		return "", fmt.Errorf("missing word/document.xml")
	}
	data, err := readEntry(docFile)
	if err != nil {
		return "", err
	}
	return parseDOCXDocumentXML(data)
}

func parseDOCXDocumentXML(data []byte) (string, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var out strings.Builder
	var cellBuf strings.Builder
	var rowCells []string
	var inText, inTableCell, inTableRow bool

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("parse xml: %w", err)
		}
		switch elem := tok.(type) {
		case xml.StartElement:
			switch elem.Name.Local {
			case "tr":
				inTableRow = true
				rowCells = rowCells[:0]
			case "tc":
				inTableCell = true
				cellBuf.Reset()
			case "t":
				inText = true
			case "tab":
				target := &out
				if inTableCell {
					target = &cellBuf
				}
				target.WriteByte('\t')
			case "br", "cr":
				target := &out
				if inTableCell {
					target = &cellBuf
				}
				target.WriteByte('\n')
			}
		case xml.CharData:
			if !inText {
				continue
			}
			if inTableCell {
				cellBuf.Write(elem)
			} else {
				out.Write(elem)
			}
		case xml.EndElement:
			switch elem.Name.Local {
			case "t":
				inText = false
			case "p":
				if inTableCell {
					if cellBuf.Len() > 0 && !strings.HasSuffix(cellBuf.String(), "\n") {
						cellBuf.WriteByte(' ')
					}
				} else if out.Len() > 0 && !strings.HasSuffix(out.String(), "\n") {
					out.WriteByte('\n')
				}
			case "tc":
				if inTableRow {
					rowCells = append(rowCells, strings.TrimSpace(cellBuf.String()))
				}
				inTableCell = false
			case "tr":
				if inTableRow && len(rowCells) > 0 {
					out.WriteString(strings.Join(rowCells, "\t"))
					out.WriteByte('\n')
				}
				inTableRow = false
			}
		}
	}
	return strings.TrimSpace(out.String()), nil
}

func extractXLSXText(entries map[string]*zip.File, readEntry func(*zip.File) ([]byte, error)) (string, error) {
	var sharedStrings []string
	if ssFile, ok := entries["xl/sharedStrings.xml"]; ok {
		data, err := readEntry(ssFile)
		if err != nil {
			return "", err
		}
		sharedStrings, err = parseXLSXSharedStrings(data)
		if err != nil {
			return "", err
		}
	}

	sheetNames := sortedNumberedEntries(entries, "xl/worksheets/sheet", ".xml")
	if len(sheetNames) == 0 {
		return "", fmt.Errorf("missing xl/worksheets/sheet*.xml")
	}

	var sections []string
	for _, name := range sheetNames {
		data, err := readEntry(entries[name])
		if err != nil {
			return "", err
		}
		sheetText, err := parseXLSXSheetXML(data, sharedStrings)
		if err != nil {
			return "", fmt.Errorf("%s: %w", name, err)
		}
		base := strings.TrimSuffix(path.Base(name), ".xml")
		if sheetText != "" {
			sections = append(sections, fmt.Sprintf("=== %s ===\n%s", base, sheetText))
		}
	}
	return strings.TrimSpace(strings.Join(sections, "\n\n")), nil
}

func parseXLSXSharedStrings(data []byte) ([]string, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var stringsOut []string
	var buf strings.Builder
	var inItem, inText bool

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse sharedStrings.xml: %w", err)
		}
		switch elem := tok.(type) {
		case xml.StartElement:
			switch elem.Name.Local {
			case "si":
				inItem = true
				buf.Reset()
			case "t":
				if inItem {
					inText = true
				}
			}
		case xml.CharData:
			if inItem && inText {
				buf.Write(elem)
			}
		case xml.EndElement:
			switch elem.Name.Local {
			case "t":
				inText = false
			case "si":
				stringsOut = append(stringsOut, buf.String())
				inItem = false
			}
		}
	}
	return stringsOut, nil
}

func parseXLSXSheetXML(data []byte, sharedStrings []string) (string, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var out strings.Builder
	var rowVals []string
	var cellVal strings.Builder
	var cellType string
	var inRow, inCell, inValue, inInlineText bool

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("parse worksheet xml: %w", err)
		}
		switch elem := tok.(type) {
		case xml.StartElement:
			switch elem.Name.Local {
			case "row":
				inRow = true
				rowVals = rowVals[:0]
			case "c":
				if inRow {
					inCell = true
					cellVal.Reset()
					cellType = ""
					for _, attr := range elem.Attr {
						if attr.Name.Local == "t" {
							cellType = attr.Value
						}
					}
				}
			case "v":
				if inCell {
					inValue = true
				}
			case "t":
				if inCell && cellType == "inlineStr" {
					inInlineText = true
				}
			}
		case xml.CharData:
			if inValue || inInlineText {
				cellVal.Write(elem)
			}
		case xml.EndElement:
			switch elem.Name.Local {
			case "v":
				inValue = false
			case "t":
				inInlineText = false
			case "c":
				if inCell {
					val := cellVal.String()
					if cellType == "s" {
						if idx, err := strconv.Atoi(strings.TrimSpace(val)); err == nil &&
							idx >= 0 && idx < len(sharedStrings) {
							val = sharedStrings[idx]
						}
					}
					rowVals = append(rowVals, val)
					inCell = false
				}
			case "row":
				if inRow && len(rowVals) > 0 {
					out.WriteString(strings.Join(rowVals, "\t"))
					out.WriteByte('\n')
				}
				inRow = false
			}
		}
	}
	return strings.TrimSpace(out.String()), nil
}

func extractPPTXText(entries map[string]*zip.File, readEntry func(*zip.File) ([]byte, error)) (string, error) {
	slideNames := sortedNumberedEntries(entries, "ppt/slides/slide", ".xml")
	if len(slideNames) == 0 {
		return "", fmt.Errorf("missing ppt/slides/slide*.xml")
	}

	var slides []string
	for i, name := range slideNames {
		data, err := readEntry(entries[name])
		if err != nil {
			return "", err
		}
		slideText, err := parsePPTXSlideXML(data)
		if err != nil {
			return "", fmt.Errorf("%s: %w", name, err)
		}
		if slideText != "" {
			slides = append(slides, fmt.Sprintf("=== Slide %d ===\n%s", i+1, slideText))
		}
	}
	return strings.TrimSpace(strings.Join(slides, "\n\n")), nil
}

func parsePPTXSlideXML(data []byte) (string, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var out strings.Builder
	var inText bool

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("parse slide xml: %w", err)
		}
		switch elem := tok.(type) {
		case xml.StartElement:
			switch elem.Name.Local {
			case "t":
				inText = true
			case "br":
				out.WriteByte('\n')
			}
		case xml.CharData:
			if inText {
				out.Write(elem)
			}
		case xml.EndElement:
			switch elem.Name.Local {
			case "t":
				inText = false
			case "p":
				if out.Len() > 0 && !strings.HasSuffix(out.String(), "\n") {
					out.WriteByte('\n')
				}
			}
		}
	}
	return strings.TrimSpace(out.String()), nil
}

func sortedNumberedEntries(entries map[string]*zip.File, prefix, suffix string) []string {
	type numberedEntry struct {
		name string
		num  int
	}
	var matched []numberedEntry
	for name := range entries {
		if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, suffix) {
			continue
		}
		numPart := strings.TrimSuffix(strings.TrimPrefix(name, prefix), suffix)
		num, err := strconv.Atoi(numPart)
		if err != nil {
			continue
		}
		matched = append(matched, numberedEntry{name: name, num: num})
	}
	sort.Slice(matched, func(i, j int) bool {
		if matched[i].num != matched[j].num {
			return matched[i].num < matched[j].num
		}
		return matched[i].name < matched[j].name
	})
	names := make([]string, len(matched))
	for i, m := range matched {
		names[i] = m.name
	}
	return names
}
