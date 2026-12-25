package collections

import (
	"math/big"
	"testing"

	"gopkg.in/yaml.v3"
)

func FuzzParseExpr(f *testing.F) {
	seeds := []string{
		"",
		"quantity * unit_price",
		"total > 0 && status != 'void'",
		"round(abs(-1.25), 1)",
		"empty(name)",
		"min(a, max(b, c))",
		"(a + b) / (c - d)",
		"1 / 0",
		"flag == true || !other",
		"((unclosed",
		"'unterminated string",
		"a < b && b <= c && c > d && d >= e",
	}
	for _, s := range seeds {
		f.Add(s)
	}
	vars := func(name string) Value {
		switch name {
		case "quantity", "a", "b":
			return big.NewRat(3, 2)
		case "unit_price", "c":
			return big.NewRat(1999, 100)
		case "total", "d", "e":
			return big.NewRat(0, 1)
		case "status":
			return "draft"
		case "name":
			return ""
		case "flag", "other":
			return true
		default:
			return nil
		}
	}
	f.Fuzz(func(t *testing.T, input string) {
		expr, err := ParseExpr(input)
		if err != nil || expr == nil {
			return
		}
		_ = expr.Fields()
		_, _ = expr.EvalBool(vars)
		_, _ = expr.EvalNumber(vars)
	})
}

func FuzzConfirmPromptYAML(f *testing.F) {
	seeds := [][]byte{
		[]byte("true"),
		[]byte("false"),
		[]byte(`{titles: {en: "Void?", tr: "İptal?"}, messages: {en: "Type VOID"}, buttons: {en: "Confirm"}, style: danger, require_text: VOID}`),
		[]byte(`style: primary`),
		[]byte(`title: "Confirm action"`),
		[]byte(`[invalid, yaml`),
		[]byte(`{require_text: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`),
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var cp ConfirmPrompt
		if err := yaml.Unmarshal(data, &cp); err != nil {
			return
		}
		_ = cp.Validate()
	})
}
