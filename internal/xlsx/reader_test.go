package xlsx

import (
	"archive/zip"
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestReadRoundTripWithWrite(t *testing.T) {
	want := [][]string{
		{"name", "qty", "notes"},
		{"Türkçe Ürün", "12.5", "line 1 & <tag>"},
		{"Widget", "3", ""},
	}
	var buf bytes.Buffer
	if err := Write(&buf, want); err != nil {
		t.Fatalf("Write: %v", err)
	}
	got, err := Read(&buf, 1<<20, 100)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(got) != len(want) {
		t.Fatalf("rows = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if len(got[i]) != len(want[i]) {
			t.Fatalf("row %d len = %d, want %d", i, len(got[i]), len(want[i]))
		}
		for j := range want[i] {
			if got[i][j] != want[i][j] {
				t.Fatalf("cell[%d][%d] = %q, want %q", i, j, got[i][j], want[i][j])
			}
		}
	}
}

func TestReadSupportsSharedStringsAndSparseCells(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files := map[string]string{
		"xl/sharedStrings.xml": `<?xml version="1.0" encoding="UTF-8"?><sst><si><t>name</t></si><si><t>status</t></si><si><r><t>Alpha</t></r><r><t> Beta</t></r></si></sst>`,
		"xl/worksheets/sheet1.xml": `<?xml version="1.0" encoding="UTF-8"?><worksheet><sheetData>` +
			`<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c></row>` +
			`<row r="2"><c r="A2" t="s"><v>2</v></c></row>` +
			`</sheetData></worksheet>`,
	}
	for name, body := range files {
		f, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	rows, err := Read(&buf, 1<<20, 100)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(rows) != 2 || rows[0][0] != "name" || rows[0][1] != "status" || rows[1][0] != "Alpha Beta" || rows[1][1] != "" {
		t.Fatalf("unexpected rows: %#v", rows)
	}
}

func TestReadRejectsOversizedOrMalformedWorkbooks(t *testing.T) {
	if _, err := Read(strings.NewReader("not-a-zip"), 1<<20, 100); !errors.Is(err, ErrInvalidWorkbook) {
		t.Fatalf("corrupt zip err = %v", err)
	}
	var buf bytes.Buffer
	if err := Write(&buf, [][]string{{"a"}, {"1"}, {"2"}, {"3"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(bytes.NewReader(buf.Bytes()), 1<<20, 2); !errors.Is(err, ErrInvalidWorkbook) {
		t.Fatalf("row limit err = %v", err)
	}
	if _, err := Read(bytes.NewReader(buf.Bytes()), 16, 100); !errors.Is(err, ErrInvalidWorkbook) {
		t.Fatalf("byte limit err = %v", err)
	}
}
