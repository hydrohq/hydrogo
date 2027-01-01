package xlsx

import (
	"bytes"
	"testing"
)

func FuzzReadXLSX(f *testing.F) {
	var valid bytes.Buffer
	if err := Write(&valid, [][]string{{"id", "name"}, {"1", "Alpha"}}); err == nil {
		f.Add(valid.Bytes())
	}
	f.Add([]byte("PK\x03\x04corrupt"))
	f.Add([]byte("not a zip"))
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<20 {
			return
		}
		_, _ = Read(bytes.NewReader(data), 1<<20, 500)
	})
}
