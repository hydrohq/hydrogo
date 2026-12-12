package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	defaultMaxBytes = 5 << 20
	defaultMaxRows  = 5000
	maxColumns      = 100
	maxCellBytes    = 16 << 10
)

var ErrInvalidWorkbook = errors.New("invalid xlsx workbook")

type sharedStringsXML struct {
	Items []struct {
		Text string `xml:"t"`
		Runs []struct {
			Text string `xml:"t"`
		} `xml:"r"`
	} `xml:"si"`
}

type worksheetXML struct {
	Rows []struct {
		Cells []struct {
			Ref    string `xml:"r,attr"`
			Type   string `xml:"t,attr"`
			Value  string `xml:"v"`
			Inline struct {
				Text string `xml:"t"`
			} `xml:"is"`
		} `xml:"c"`
	} `xml:"sheetData>row"`
}

// Read parses the first worksheet of a bounded XLSX workbook without external
// runtimes. It guards against zip bombs by bounding both compressed and
// uncompressed sizes to maxBytes.
func Read(src io.Reader, maxBytes int64, maxRows int) ([][]string, error) {
	if src == nil {
		return nil, ErrInvalidWorkbook
	}
	if maxBytes <= 0 {
		maxBytes = defaultMaxBytes
	}
	if maxRows <= 0 {
		maxRows = defaultMaxRows
	}
	raw, err := io.ReadAll(io.LimitReader(src, maxBytes+1))
	if err != nil || int64(len(raw)) > maxBytes {
		return nil, ErrInvalidWorkbook
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, ErrInvalidWorkbook
	}
	files := make(map[string]*zip.File, len(zr.File))
	var totalExpanded uint64
	limit := uint64(maxBytes)
	for _, f := range zr.File {
		if totalExpanded > limit || f.UncompressedSize64 > limit-totalExpanded {
			return nil, ErrInvalidWorkbook
		}
		totalExpanded += f.UncompressedSize64
		files[f.Name] = f
	}
	readXML := func(name string, dst any) error {
		f := files[name]
		if f == nil {
			return ErrInvalidWorkbook
		}
		rc, openErr := f.Open()
		if openErr != nil {
			return openErr
		}
		defer rc.Close()
		data, readErr := io.ReadAll(io.LimitReader(rc, maxBytes+1))
		if readErr != nil || int64(len(data)) > maxBytes {
			return ErrInvalidWorkbook
		}
		return xml.Unmarshal(data, dst)
	}
	var shared sharedStringsXML
	if files["xl/sharedStrings.xml"] != nil {
		if err := readXML("xl/sharedStrings.xml", &shared); err != nil {
			return nil, ErrInvalidWorkbook
		}
	}
	var sheet worksheetXML
	if err := readXML("xl/worksheets/sheet1.xml", &sheet); err != nil {
		return nil, ErrInvalidWorkbook
	}
	rows := make([][]string, 0, len(sheet.Rows))
	for _, row := range sheet.Rows {
		if len(rows) > maxRows {
			return nil, ErrInvalidWorkbook
		}
		values := make([]string, 0, len(row.Cells))
		for _, cell := range row.Cells {
			col, colErr := parseColumnIndex(cell.Ref)
			if colErr != nil || col >= maxColumns {
				return nil, ErrInvalidWorkbook
			}
			for len(values) <= col {
				values = append(values, "")
			}
			value, valErr := decodeCellValue(cell.Type, cell.Value, cell.Inline.Text, &shared)
			if valErr != nil || len(value) > maxCellBytes || !utf8.ValidString(value) {
				return nil, ErrInvalidWorkbook
			}
			values[col] = value
		}
		rows = append(rows, values)
	}
	if len(rows) == 0 {
		return nil, ErrInvalidWorkbook
	}
	width := len(rows[0])
	for _, row := range rows {
		if len(row) > width {
			width = len(row)
		}
	}
	if width == 0 {
		return nil, ErrInvalidWorkbook
	}
	for i := range rows {
		for len(rows[i]) < width {
			rows[i] = append(rows[i], "")
		}
	}
	return rows, nil
}

func decodeCellValue(cellType, rawValue, inlineText string, shared *sharedStringsXML) (string, error) {
	switch cellType {
	case "s":
		index, err := strconv.Atoi(rawValue)
		if err != nil || index < 0 || index >= len(shared.Items) {
			return "", ErrInvalidWorkbook
		}
		item := shared.Items[index]
		if len(item.Runs) == 0 {
			return item.Text, nil
		}
		var b strings.Builder
		for _, run := range item.Runs {
			b.WriteString(run.Text)
		}
		return b.String(), nil
	case "inlineStr":
		return inlineText, nil
	case "", "str", "b":
		return rawValue, nil
	default:
		return "", ErrInvalidWorkbook
	}
}

func parseColumnIndex(ref string) (int, error) {
	n := 0
	seen := false
	for _, r := range strings.ToUpper(ref) {
		if r >= 'A' && r <= 'Z' {
			n = n*26 + int(r-'A'+1)
			seen = true
			continue
		}
		break
	}
	if !seen {
		return 0, fmt.Errorf("invalid cell reference %q", ref)
	}
	return n - 1, nil
}
