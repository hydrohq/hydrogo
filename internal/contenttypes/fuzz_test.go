package contenttypes

import (
	"testing"

	"gopkg.in/yaml.v3"
)

func FuzzDefinitionYAML(f *testing.F) {
	seeds := [][]byte{
		[]byte("id: widgets\nlabel: Widgets\nfields:\n  - {id: name, label: Name, kind: text, required: true}\n"),
		[]byte(`id: invoices
label: Invoices
fields:
  - {id: code, label: Code, kind: text, sequence: {prefix: "INV-{yyyy}-", pad: 5}}
  - {id: total, label: Total, kind: number, decimals: 2, help: "Exact total", placeholder: "0.00"}
  - {id: status, label: Status, kind: select, options: [draft, approved, void]}
rules:
  - {when: "status == 'void'", readonly: true}
states:
  field: status
  initial: draft
  transitions:
    - {from: draft, to: approved}
    - {from: approved, to: void}
actions:
  - id: void
    label: Void
    scope: record
    workflow: invoice_void
    style: danger
    confirm:
      titles: {en: "Void invoice?"}
      require_text: VOID
`),
		[]byte("id: bad\nfields: not-a-list\n"),
		[]byte(""),
		[]byte(":\n  - [\n"),
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var def Definition
		if err := yaml.Unmarshal(data, &def); err != nil {
			return
		}
		if err := def.Validate(); err != nil {
			return
		}
		_, _ = def.Schema()
	})
}
