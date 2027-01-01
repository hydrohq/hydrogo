package contenttypes

import (
	"encoding/json"
	"testing"
)

// FuzzParseDefinition exercises JSON decoding, validation, and schema compilation
// for content type definitions without panicking on malformed inputs.
func FuzzParseDefinition(f *testing.F) {
	seeds := [][]byte{
		[]byte(`{"id":"posts","label":"Posts","fields":[{"id":"title","label":"Title","kind":"text","required":true}]}`),
		[]byte(`{"id":"orders","label":"Orders","fields":[{"id":"total","label":"Total","kind":"number","decimals":2},{"id":"status","label":"Status","kind":"select","options":["new","paid"]}],"states":{"field":"status","initial":"new","transitions":[{"from":"new","to":"paid"}]}}`),
		[]byte(`{"id":"bad/id","fields":"oops"}`),
		[]byte(`{}`),
		[]byte(``),
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var def Definition
		if err := json.Unmarshal(data, &def); err != nil {
			return
		}
		if err := def.Validate(); err != nil {
			return
		}
		_, _ = def.Schema()
	})
}
