package table

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// propertyLookup returns the value, optional OData EDM type (e.g. "Edm.Int64"),
// and whether the property exists on the target record.
type propertyLookup func(name string) (val any, edmType string, ok bool)

type filterExpr interface {
	eval(lookup propertyLookup) (bool, error)
}

type tokenKind int

const (
	tokEOF tokenKind = iota
	tokLParen
	tokRParen
	tokString
	tokNumber
	tokBool
	tokNull
	tokDateTime
	tokGuid
	tokBinary
	tokIdent
)

type token struct {
	kind tokenKind
	raw  string
	str  string
	num  float64
	i64  int64
	isI  bool
	b    bool
	t    time.Time
}

type lexer struct {
	src string
	pos int
}

func tokenizeFilter(src string) ([]token, error) {
	l := &lexer{src: src}
	var toks []token
	for {
		tok, err := l.next()
		if err != nil {
			return nil, err
		}
		toks = append(toks, tok)
		if tok.kind == tokEOF {
			return toks, nil
		}
	}
}

func (l *lexer) next() (token, error) {
	for l.pos < len(l.src) && unicode.IsSpace(rune(l.src[l.pos])) {
		l.pos++
	}
	if l.pos >= len(l.src) {
		return token{kind: tokEOF}, nil
	}

	ch := l.src[l.pos]
	switch ch {
	case '(':
		l.pos++
		return token{kind: tokLParen, raw: "("}, nil
	case ')':
		l.pos++
		return token{kind: tokRParen, raw: ")"}, nil
	case '\'':
		s, err := l.readQuotedString()
		if err != nil {
			return token{}, err
		}
		return token{kind: tokString, str: s, raw: s}, nil
	}

	if isNumberStart(l.src, l.pos) {
		return l.readNumber()
	}

	if isIdentStart(ch) {
		start := l.pos
		for l.pos < len(l.src) && isIdentPart(l.src[l.pos]) {
			l.pos++
		}
		word := l.src[start:l.pos]

		// Check typed OData v3 literals: datetime'...', datetimeoffset'...', guid'...', binary'...', X'...'
		if l.pos < len(l.src) && l.src[l.pos] == '\'' {
			lower := strings.ToLower(word)
			if lower == "datetime" || lower == "datetimeoffset" || lower == "guid" || lower == "binary" || word == "X" {
				s, err := l.readQuotedString()
				if err != nil {
					return token{}, err
				}
				switch lower {
				case "datetime", "datetimeoffset":
					tm, err := parseODataTime(s)
					if err != nil {
						return token{}, fmt.Errorf("invalid datetime literal %q: %w", s, err)
					}
					return token{kind: tokDateTime, str: s, t: tm, raw: word + "'" + s + "'"}, nil
				case "guid":
					return token{kind: tokGuid, str: s, raw: word + "'" + s + "'"}, nil
				default:
					return token{kind: tokBinary, str: s, raw: word + "'" + s + "'"}, nil
				}
			}
		}

		switch strings.ToLower(word) {
		case "true":
			return token{kind: tokBool, b: true, raw: word}, nil
		case "false":
			return token{kind: tokBool, b: false, raw: word}, nil
		case "null":
			return token{kind: tokNull, raw: word}, nil
		}
		return token{kind: tokIdent, str: word, raw: word}, nil
	}

	return token{}, fmt.Errorf("unexpected character %q at position %d", ch, l.pos)
}

func (l *lexer) readQuotedString() (string, error) {
	if l.pos >= len(l.src) || l.src[l.pos] != '\'' {
		return "", fmt.Errorf("expected string literal at position %d", l.pos)
	}
	l.pos++ // skip opening quote
	var b strings.Builder
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		if ch == '\'' {
			if l.pos+1 < len(l.src) && l.src[l.pos+1] == '\'' {
				b.WriteByte('\'')
				l.pos += 2
				continue
			}
			l.pos++ // skip closing quote
			return b.String(), nil
		}
		b.WriteByte(ch)
		l.pos++
	}
	return "", fmt.Errorf("unterminated string literal")
}

func isNumberStart(s string, pos int) bool {
	ch := s[pos]
	if ch >= '0' && ch <= '9' {
		return true
	}
	if (ch == '-' || ch == '+') && pos+1 < len(s) && s[pos+1] >= '0' && s[pos+1] <= '9' {
		return true
	}
	return false
}

func (l *lexer) readNumber() (token, error) {
	start := l.pos
	if l.src[l.pos] == '-' || l.src[l.pos] == '+' {
		l.pos++
	}
	hasDot := false
	hasExp := false
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		if ch >= '0' && ch <= '9' {
			l.pos++
			continue
		}
		if ch == '.' && !hasDot && !hasExp {
			hasDot = true
			l.pos++
			continue
		}
		if (ch == 'e' || ch == 'E') && !hasExp {
			hasExp = true
			l.pos++
			if l.pos < len(l.src) && (l.src[l.pos] == '+' || l.src[l.pos] == '-') {
				l.pos++
			}
			continue
		}
		break
	}
	numStr := l.src[start:l.pos]
	// Consume optional OData numeric type suffix (L, l, f, F, d, D, m, M).
	suffix := byte(0)
	if l.pos < len(l.src) {
		switch l.src[l.pos] {
		case 'L', 'l', 'f', 'F', 'd', 'D', 'm', 'M':
			suffix = l.src[l.pos]
			l.pos++
		}
	}
	raw := numStr
	if suffix != 0 {
		raw += string(suffix)
	}
	if suffix == 'L' || suffix == 'l' {
		if hasDot || hasExp {
			return token{}, fmt.Errorf("invalid Int64 literal %q", raw)
		}
		i64, err := strconv.ParseInt(numStr, 10, 64)
		if err != nil {
			return token{}, fmt.Errorf("invalid Int64 literal %q: %w", raw, err)
		}
		return token{kind: tokNumber, i64: i64, num: float64(i64), isI: true, raw: raw}, nil
	}
	if !hasDot && !hasExp && suffix == 0 {
		if i64, err := strconv.ParseInt(numStr, 10, 64); err == nil {
			return token{kind: tokNumber, i64: i64, num: float64(i64), isI: true, raw: raw}, nil
		}
	}
	f, err := strconv.ParseFloat(numStr, 64)
	if err != nil {
		return token{}, fmt.Errorf("invalid number literal %q: %w", raw, err)
	}
	return token{kind: tokNumber, num: f, raw: raw}, nil
}

func isIdentStart(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_'
}

func isIdentPart(ch byte) bool {
	return isIdentStart(ch) || (ch >= '0' && ch <= '9')
}

type filterParser struct {
	toks []token
	pos  int
}

func parseFilter(src string) (filterExpr, error) {
	toks, err := tokenizeFilter(src)
	if err != nil {
		return nil, err
	}
	p := &filterParser{toks: toks}
	expr, err := p.parseOr()
	if err != nil {
		return nil, err
	}
	if p.peek().kind != tokEOF {
		return nil, fmt.Errorf("unexpected token %q in $filter", p.peek().raw)
	}
	return expr, nil
}

func (p *filterParser) peek() token {
	if p.pos >= len(p.toks) {
		return token{kind: tokEOF}
	}
	return p.toks[p.pos]
}

func (p *filterParser) consume() token {
	t := p.peek()
	if p.pos < len(p.toks) {
		p.pos++
	}
	return t
}

func (p *filterParser) matchWord(w string) bool {
	t := p.peek()
	if t.kind == tokIdent && strings.EqualFold(t.str, w) {
		p.pos++
		return true
	}
	return false
}

func (p *filterParser) parseOr() (filterExpr, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for p.matchWord("or") {
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		left = &binaryBoolExpr{op: "or", left: left, right: right}
	}
	return left, nil
}

func (p *filterParser) parseAnd() (filterExpr, error) {
	left, err := p.parseNot()
	if err != nil {
		return nil, err
	}
	for p.matchWord("and") {
		right, err := p.parseNot()
		if err != nil {
			return nil, err
		}
		left = &binaryBoolExpr{op: "and", left: left, right: right}
	}
	return left, nil
}

func (p *filterParser) parseNot() (filterExpr, error) {
	if p.matchWord("not") {
		inner, err := p.parseNot()
		if err != nil {
			return nil, err
		}
		return &notExpr{inner: inner}, nil
	}
	return p.parsePrimary()
}

func (p *filterParser) parsePrimary() (filterExpr, error) {
	if p.peek().kind == tokLParen {
		p.consume()
		inner, err := p.parseOr()
		if err != nil {
			return nil, err
		}
		if p.peek().kind != tokRParen {
			return nil, fmt.Errorf("expected ')' in $filter, got %q", p.peek().raw)
		}
		p.consume()
		return inner, nil
	}

	lhs, err := p.parseOperand()
	if err != nil {
		return nil, err
	}

	if op, ok := p.matchCompOp(); ok {
		rhs, err := p.parseOperand()
		if err != nil {
			return nil, err
		}
		return &compareExpr{op: op, left: lhs, right: rhs}, nil
	}

	return &truthyExpr{operand: lhs}, nil
}

func (p *filterParser) matchCompOp() (string, bool) {
	t := p.peek()
	if t.kind != tokIdent {
		return "", false
	}
	switch strings.ToLower(t.str) {
	case "eq", "ne", "gt", "ge", "lt", "le":
		p.pos++
		return strings.ToLower(t.str), true
	}
	return "", false
}

type operand struct {
	isProp bool
	prop   string
	lit    token
}

func (p *filterParser) parseOperand() (operand, error) {
	t := p.peek()
	switch t.kind {
	case tokIdent:
		// Guard against using a logical/comparison keyword as an operand.
		switch strings.ToLower(t.str) {
		case "and", "or", "not", "eq", "ne", "gt", "ge", "lt", "le":
			return operand{}, fmt.Errorf("unexpected operator %q in $filter", t.raw)
		}
		p.consume()
		return operand{isProp: true, prop: t.str}, nil
	case tokString, tokNumber, tokBool, tokNull, tokDateTime, tokGuid, tokBinary:
		p.consume()
		return operand{lit: t}, nil
	default:
		return operand{}, fmt.Errorf("expected operand in $filter, got %q", t.raw)
	}
}

type binaryBoolExpr struct {
	op    string
	left  filterExpr
	right filterExpr
}

func (e *binaryBoolExpr) eval(lookup propertyLookup) (bool, error) {
	lv, err := e.left.eval(lookup)
	if err != nil {
		return false, err
	}
	if e.op == "and" && !lv {
		return false, nil
	}
	if e.op == "or" && lv {
		return true, nil
	}
	return e.right.eval(lookup)
}

type notExpr struct {
	inner filterExpr
}

func (e *notExpr) eval(lookup propertyLookup) (bool, error) {
	v, err := e.inner.eval(lookup)
	if err != nil {
		return false, err
	}
	return !v, nil
}

type truthyExpr struct {
	operand operand
}

func (e *truthyExpr) eval(lookup propertyLookup) (bool, error) {
	val, _, ok := resolveOperand(e.operand, lookup)
	if !ok || val == nil {
		return false, nil
	}
	b, isBool := val.(bool)
	if !isBool {
		return false, nil
	}
	return b, nil
}

type compareExpr struct {
	op    string
	left  operand
	right operand
}

func (e *compareExpr) eval(lookup propertyLookup) (bool, error) {
	lv, lt, lok := resolveOperand(e.left, lookup)
	rv, rt, rok := resolveOperand(e.right, lookup)

	// Missing properties or null literals.
	if !lok || lv == nil {
		if !rok || rv == nil {
			return e.op == "eq" || e.op == "le" || e.op == "ge", nil
		}
		// Missing property compared to a non-null literal does not match in Azure Table Storage.
		return false, nil
	}
	if !rok || rv == nil {
		// Present non-null property compared to explicit null literal.
		return e.op == "ne", nil
	}

	return compareValues(e.op, lv, lt, rv, rt), nil
}

type guidVal string
type int64Val int64

func resolveOperand(op operand, lookup propertyLookup) (any, string, bool) {
	if op.isProp {
		return lookup(op.prop)
	}
	t := op.lit
	switch t.kind {
	case tokString:
		return t.str, "Edm.String", true
	case tokBool:
		return t.b, "Edm.Boolean", true
	case tokNull:
		return nil, "", true
	case tokDateTime:
		return t.t, "Edm.DateTime", true
	case tokGuid:
		return guidVal(t.str), "Edm.Guid", true
	case tokBinary:
		return t.str, "Edm.Binary", true
	case tokNumber:
		if t.isI {
			return int64Val(t.i64), "Edm.Int64", true
		}
		return t.num, "Edm.Double", true
	}
	return nil, "", false
}

func compareValues(op string, lv any, lt string, rv any, rt string) bool {
	// DateTime comparison
	if lt == "Edm.DateTime" || rt == "Edm.DateTime" {
		t1, ok1 := asTime(lv)
		t2, ok2 := asTime(rv)
		if !ok1 || !ok2 {
			return false
		}
		return applyOrder(op, t1.Compare(t2))
	}

	// Guid comparison (case-insensitive)
	if lt == "Edm.Guid" || rt == "Edm.Guid" {
		s1, ok1 := asString(lv)
		s2, ok2 := asString(rv)
		if !ok1 || !ok2 {
			return false
		}
		return applyOrder(op, strings.Compare(strings.ToLower(s1), strings.ToLower(s2)))
	}

	// Boolean comparison
	if b1, ok1 := lv.(bool); ok1 {
		b2, ok2 := rv.(bool)
		if !ok2 {
			return false
		}
		var cmp int
		switch {
		case b1 == b2:
			cmp = 0
		case !b1 && b2:
			cmp = -1
		default:
			cmp = 1
		}
		return applyOrder(op, cmp)
	}

	// Numeric comparison (includes Edm.Int64 stored as string)
	if isNumericValue(lv, lt) && isNumericValue(rv, rt) {
		if i1, ok1 := asInt64(lv, lt); ok1 {
			if i2, ok2 := asInt64(rv, rt); ok2 {
				return applyOrder(op, cmpInt64(i1, i2))
			}
		}
		f1, ok1 := asFloat64(lv, lt)
		f2, ok2 := asFloat64(rv, rt)
		if !ok1 || !ok2 {
			return false
		}
		return applyOrder(op, cmpFloat64(f1, f2))
	}

	// String comparison (lexicographical)
	if s1, ok1 := asString(lv); ok1 {
		if s2, ok2 := asString(rv); ok2 {
			return applyOrder(op, strings.Compare(s1, s2))
		}
	}

	return false
}

func applyOrder(op string, cmp int) bool {
	switch op {
	case "eq":
		return cmp == 0
	case "ne":
		return cmp != 0
	case "lt":
		return cmp < 0
	case "le":
		return cmp <= 0
	case "gt":
		return cmp > 0
	case "ge":
		return cmp >= 0
	default:
		return false
	}
}

func cmpInt64(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func cmpFloat64(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func asTime(v any) (time.Time, bool) {
	switch x := v.(type) {
	case time.Time:
		return x.UTC(), true
	case string:
		t, err := parseODataTime(x)
		if err != nil {
			return time.Time{}, false
		}
		return t, true
	}
	return time.Time{}, false
}

func parseODataTime(s string) (time.Time, error) {
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05.9999999",
		"2006-01-02T15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("cannot parse time %q", s)
}

func asString(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case guidVal:
		return string(x), true
	}
	return "", false
}

func isNumericValue(v any, edmType string) bool {
	switch v.(type) {
	case int, int32, int64, uint, uint32, uint64, float32, float64, int64Val, json.Number:
		return true
	case string:
		return edmType == "Edm.Int64" || edmType == "Edm.Int32" || edmType == "Edm.Double"
	}
	return false
}

func asInt64(v any, edmType string) (int64, bool) {
	switch x := v.(type) {
	case int64Val:
		return int64(x), true
	case int:
		return int64(x), true
	case int32:
		return int64(x), true
	case int64:
		return x, true
	case float64:
		if float64(int64(x)) == x {
			return int64(x), true
		}
		return 0, false
	case json.Number:
		i, err := x.Int64()
		return i, err == nil
	case string:
		if edmType == "Edm.Int64" || edmType == "Edm.Int32" {
			i, err := strconv.ParseInt(x, 10, 64)
			return i, err == nil
		}
	}
	return 0, false
}

func asFloat64(v any, edmType string) (float64, bool) {
	switch x := v.(type) {
	case int64Val:
		return float64(x), true
	case int:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case float32:
		return float64(x), true
	case float64:
		return x, true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		if edmType == "Edm.Int64" || edmType == "Edm.Int32" || edmType == "Edm.Double" {
			f, err := strconv.ParseFloat(x, 64)
			return f, err == nil
		}
	}
	return 0, false
}
