package workflows

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"unicode"
)

const (
	maxConditionLength = 512
	maxConditionTokens = 64
	maxConditionDepth  = 16
)

type condTokenKind int

const (
	tokEOF condTokenKind = iota
	tokLParen
	tokRParen
	tokOr
	tokAnd
	tokNot
	tokEq
	tokNeq
	tokGt
	tokGte
	tokLt
	tokLte
	tokContains
	tokString
	tokNumber
	tokBool
	tokNull
	tokPath
)

type condToken struct {
	kind condTokenKind
	text string
	num  float64
	bval bool
}

// ValidateCondition checks that expr is syntactically valid and within
// complexity bounds. Empty or whitespace-only expressions are valid.
func ValidateCondition(expr string) error {
	if strings.TrimSpace(expr) == "" {
		return nil
	}
	_, err := compileCondition(expr)
	return err
}

// EvalCondition safely evaluates a declarative YAML `when:` expression
// against workflow variables (`event`, `steps`, `run`). Empty expressions return true.
func EvalCondition(expr string, vars map[string]any) (bool, error) {
	if strings.TrimSpace(expr) == "" {
		return true, nil
	}
	node, err := compileCondition(expr)
	if err != nil {
		return false, err
	}
	return toTruthy(node.eval(vars)), nil
}

func compileCondition(expr string) (condNode, error) {
	if len(expr) > maxConditionLength {
		return nil, fmt.Errorf("condition exceeds maximum length of %d characters", maxConditionLength)
	}
	tokens, err := tokenizeCondition(expr)
	if err != nil {
		return nil, err
	}
	p := &condParser{tokens: tokens}
	node, err := p.parseOr(0)
	if err != nil {
		return nil, err
	}
	if p.peek().kind != tokEOF {
		return nil, fmt.Errorf("unexpected token %q in condition", p.peek().text)
	}
	return node, nil
}

func tokenizeCondition(expr string) ([]condToken, error) {
	var tokens []condToken
	i := 0
	for i < len(expr) {
		ch := expr[i]
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
			i++
			continue
		}
		if len(tokens) >= maxConditionTokens {
			return nil, fmt.Errorf("condition exceeds maximum of %d tokens", maxConditionTokens)
		}

		tok, next, err := scanConditionToken(expr, i)
		if err != nil {
			return nil, err
		}
		tokens = append(tokens, tok)
		i = next
	}
	tokens = append(tokens, condToken{kind: tokEOF})
	return tokens, nil
}

func scanConditionToken(expr string, i int) (condToken, int, error) {
	rest := expr[i:]
	twoChar := []struct {
		prefix string
		kind   condTokenKind
	}{
		{"||", tokOr},
		{"&&", tokAnd},
		{"==", tokEq},
		{"!=", tokNeq},
		{">=", tokGte},
		{"<=", tokLte},
	}
	for _, op := range twoChar {
		if strings.HasPrefix(rest, op.prefix) {
			return condToken{kind: op.kind, text: op.prefix}, i + 2, nil
		}
	}

	switch expr[i] {
	case '(':
		return condToken{kind: tokLParen, text: "("}, i + 1, nil
	case ')':
		return condToken{kind: tokRParen, text: ")"}, i + 1, nil
	case '!':
		return condToken{kind: tokNot, text: "!"}, i + 1, nil
	case '>':
		return condToken{kind: tokGt, text: ">"}, i + 1, nil
	case '<':
		return condToken{kind: tokLt, text: "<"}, i + 1, nil
	case '"', '\'':
		return scanStringToken(expr, i)
	case '{':
		if strings.HasPrefix(rest, "{{") {
			return scanMustachePath(expr, i)
		}
		return condToken{}, 0, fmt.Errorf("unexpected character %q at position %d", expr[i], i)
	}

	if isNumberStart(expr, i) {
		return scanNumberToken(expr, i)
	}
	if isIdentStart(expr[i]) {
		return scanIdentToken(expr, i)
	}
	return condToken{}, 0, fmt.Errorf("unexpected character %q at position %d", expr[i], i)
}

func scanStringToken(expr string, start int) (condToken, int, error) {
	quote := expr[start]
	var b strings.Builder
	i := start + 1
	for i < len(expr) {
		ch := expr[i]
		if ch == '\\' {
			if i+1 >= len(expr) {
				return condToken{}, 0, errors.New("unterminated escape sequence in string literal")
			}
			next := expr[i+1]
			switch next {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			case '\\', '"', '\'':
				b.WriteByte(next)
			default:
				b.WriteByte(next)
			}
			i += 2
			continue
		}
		if ch == quote {
			return condToken{kind: tokString, text: b.String()}, i + 1, nil
		}
		b.WriteByte(ch)
		i++
	}
	return condToken{}, 0, errors.New("unterminated string literal")
}

func scanMustachePath(expr string, start int) (condToken, int, error) {
	end := strings.Index(expr[start+2:], "}}")
	if end < 0 {
		return condToken{}, 0, errors.New("unterminated '{{' template path")
	}
	inner := strings.TrimSpace(expr[start+2 : start+2+end])
	if !isValidDotPath(inner) {
		return condToken{}, 0, fmt.Errorf("invalid template path %q", inner)
	}
	return condToken{kind: tokPath, text: inner}, start + 2 + end + 2, nil
}

func isNumberStart(expr string, i int) bool {
	if expr[i] >= '0' && expr[i] <= '9' {
		return true
	}
	return expr[i] == '-' && i+1 < len(expr) && expr[i+1] >= '0' && expr[i+1] <= '9'
}

func scanNumberToken(expr string, start int) (condToken, int, error) {
	i := start
	if expr[i] == '-' {
		i++
	}
	seenDot := false
	for i < len(expr) {
		ch := expr[i]
		if ch >= '0' && ch <= '9' {
			i++
			continue
		}
		if ch == '.' && !seenDot && i+1 < len(expr) && expr[i+1] >= '0' && expr[i+1] <= '9' {
			seenDot = true
			i++
			continue
		}
		break
	}
	raw := expr[start:i]
	val, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return condToken{}, 0, fmt.Errorf("invalid number literal %q: %w", raw, err)
	}
	return condToken{kind: tokNumber, text: raw, num: val}, i, nil
}

func isIdentStart(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_'
}

func isIdentPart(ch byte) bool {
	return isIdentStart(ch) || (ch >= '0' && ch <= '9') || ch == '.' || ch == '-'
}

func isValidDotPath(s string) bool {
	if s == "" || strings.HasPrefix(s, ".") || strings.HasSuffix(s, ".") || strings.Contains(s, "..") {
		return false
	}
	if !isIdentStart(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if !isIdentPart(s[i]) {
			return false
		}
	}
	return true
}

func scanIdentToken(expr string, start int) (condToken, int, error) {
	i := start
	for i < len(expr) && isIdentPart(expr[i]) {
		i++
	}
	ident := expr[start:i]
	switch ident {
	case "contains":
		return condToken{kind: tokContains, text: ident}, i, nil
	case "true":
		return condToken{kind: tokBool, text: ident, bval: true}, i, nil
	case "false":
		return condToken{kind: tokBool, text: ident, bval: false}, i, nil
	case "null", "nil":
		return condToken{kind: tokNull, text: ident}, i, nil
	default:
		if !isValidDotPath(ident) {
			return condToken{}, 0, fmt.Errorf("invalid identifier %q", ident)
		}
		return condToken{kind: tokPath, text: ident}, i, nil
	}
}

type condParser struct {
	tokens []condToken
	pos    int
}

func (p *condParser) peek() condToken {
	if p.pos >= len(p.tokens) {
		return condToken{kind: tokEOF}
	}
	return p.tokens[p.pos]
}

func (p *condParser) next() condToken {
	tok := p.peek()
	if p.pos < len(p.tokens) {
		p.pos++
	}
	return tok
}

func (p *condParser) parseOr(depth int) (condNode, error) {
	if depth > maxConditionDepth {
		return nil, fmt.Errorf("condition nesting exceeds maximum depth of %d", maxConditionDepth)
	}
	left, err := p.parseAnd(depth)
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokOr {
		p.next()
		right, err := p.parseAnd(depth)
		if err != nil {
			return nil, err
		}
		left = condLogicalNode{op: tokOr, left: left, right: right}
	}
	return left, nil
}

func (p *condParser) parseAnd(depth int) (condNode, error) {
	left, err := p.parseUnary(depth)
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokAnd {
		p.next()
		right, err := p.parseUnary(depth)
		if err != nil {
			return nil, err
		}
		left = condLogicalNode{op: tokAnd, left: left, right: right}
	}
	return left, nil
}

func (p *condParser) parseUnary(depth int) (condNode, error) {
	if depth > maxConditionDepth {
		return nil, fmt.Errorf("condition nesting exceeds maximum depth of %d", maxConditionDepth)
	}
	if p.peek().kind == tokNot {
		p.next()
		inner, err := p.parseUnary(depth + 1)
		if err != nil {
			return nil, err
		}
		return condNotNode{inner: inner}, nil
	}
	return p.parseCompare(depth)
}

func (p *condParser) parseCompare(depth int) (condNode, error) {
	left, err := p.parsePrimary(depth)
	if err != nil {
		return nil, err
	}
	op := p.peek().kind
	switch op {
	case tokEq, tokNeq, tokGt, tokGte, tokLt, tokLte, tokContains:
		p.next()
		right, err := p.parsePrimary(depth)
		if err != nil {
			return nil, err
		}
		return condCompareNode{op: op, left: left, right: right}, nil
	default:
		return left, nil
	}
}

func (p *condParser) parsePrimary(depth int) (condNode, error) {
	if depth > maxConditionDepth {
		return nil, fmt.Errorf("condition nesting exceeds maximum depth of %d", maxConditionDepth)
	}
	tok := p.next()
	switch tok.kind {
	case tokLParen:
		inner, err := p.parseOr(depth + 1)
		if err != nil {
			return nil, err
		}
		if p.peek().kind != tokRParen {
			return nil, errors.New("missing closing ')' in condition")
		}
		p.next()
		return inner, nil
	case tokString:
		return condLiteralNode{val: tok.text}, nil
	case tokNumber:
		return condLiteralNode{val: tok.num}, nil
	case tokBool:
		return condLiteralNode{val: tok.bval}, nil
	case tokNull:
		return condLiteralNode{val: nil}, nil
	case tokPath:
		return condPathNode{path: tok.text}, nil
	case tokEOF:
		return nil, errors.New("unexpected end of condition expression")
	default:
		return nil, fmt.Errorf("unexpected token %q in condition", tok.text)
	}
}

type condNode interface {
	eval(vars map[string]any) any
}

type condLiteralNode struct {
	val any
}

func (n condLiteralNode) eval(_ map[string]any) any {
	return n.val
}

type condPathNode struct {
	path string
}

func (n condPathNode) eval(vars map[string]any) any {
	val, ok := lookupDotPath(vars, n.path)
	if !ok {
		return nil
	}
	return val
}

type condNotNode struct {
	inner condNode
}

func (n condNotNode) eval(vars map[string]any) any {
	return !toTruthy(n.inner.eval(vars))
}

type condLogicalNode struct {
	op    condTokenKind
	left  condNode
	right condNode
}

func (n condLogicalNode) eval(vars map[string]any) any {
	l := toTruthy(n.left.eval(vars))
	if n.op == tokOr {
		if l {
			return true
		}
		return toTruthy(n.right.eval(vars))
	}
	if !l {
		return false
	}
	return toTruthy(n.right.eval(vars))
}

type condCompareNode struct {
	op    condTokenKind
	left  condNode
	right condNode
}

func (n condCompareNode) eval(vars map[string]any) any {
	lv := n.left.eval(vars)
	rv := n.right.eval(vars)
	switch n.op {
	case tokEq:
		return condValuesEqual(lv, rv)
	case tokNeq:
		return !condValuesEqual(lv, rv)
	case tokGt, tokGte, tokLt, tokLte:
		return compareOrder(n.op, lv, rv)
	case tokContains:
		return evalContains(lv, rv)
	default:
		return false
	}
}

func toTruthy(v any) bool {
	if v == nil {
		return false
	}
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return strings.TrimFunc(x, unicode.IsSpace) != ""
	case json.Number:
		f, err := x.Float64()
		return err == nil && f != 0
	}
	if f, ok := toFloat64(v); ok {
		return f != 0
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Slice, reflect.Array, reflect.Map:
		return rv.Len() > 0
	default:
		return true
	}
}

func condValuesEqual(a, b any) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if af, aok := toFloat64(a); aok {
		if bf, bok := toFloat64(b); bok {
			return af == bf
		}
		return false
	}
	if ab, aok := a.(bool); aok {
		bb, bok := b.(bool)
		return bok && ab == bb
	}
	if as, aok := a.(string); aok {
		bs, bok := b.(string)
		return bok && as == bs
	}
	return reflect.DeepEqual(a, b)
}

func compareOrder(op condTokenKind, a, b any) bool {
	if a == nil || b == nil {
		return false
	}
	if af, aok := toFloat64(a); aok {
		bf, bok := toFloat64(b)
		if !bok {
			return false
		}
		switch op {
		case tokGt:
			return af > bf
		case tokGte:
			return af >= bf
		case tokLt:
			return af < bf
		case tokLte:
			return af <= bf
		}
	}
	as, aok := a.(string)
	bs, bok := b.(string)
	if aok && bok {
		switch op {
		case tokGt:
			return as > bs
		case tokGte:
			return as >= bs
		case tokLt:
			return as < bs
		case tokLte:
			return as <= bs
		}
	}
	return false
}

func evalContains(haystack, needle any) bool {
	if haystack == nil || needle == nil {
		return false
	}
	switch items := haystack.(type) {
	case []string:
		for _, item := range items {
			if condValuesEqual(item, needle) {
				return true
			}
		}
		return false
	case []any:
		for _, item := range items {
			if condValuesEqual(item, needle) {
				return true
			}
		}
		return false
	}
	rv := reflect.ValueOf(haystack)
	if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
		for i := 0; i < rv.Len(); i++ {
			if condValuesEqual(rv.Index(i).Interface(), needle) {
				return true
			}
		}
		return false
	}
	return strings.Contains(fmt.Sprint(haystack), fmt.Sprint(needle))
}

func toFloat64(v any) (float64, bool) {
	switch x := v.(type) {
	case int:
		return float64(x), true
	case int8:
		return float64(x), true
	case int16:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint:
		return float64(x), true
	case uint8:
		return float64(x), true
	case uint16:
		return float64(x), true
	case uint32:
		return float64(x), true
	case uint64:
		return float64(x), true
	case float32:
		return float64(x), true
	case float64:
		return x, true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}
