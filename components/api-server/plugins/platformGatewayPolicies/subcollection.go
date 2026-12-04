package platformGatewayPolicies

import (
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

// Sub-collection pagination bounds (STD-API-02).
const (
	subCollectionDefaultSize = 20
	subCollectionMaxSize     = 100
)

// orderTerm is one validated orderBy term.
type orderTerm struct {
	Field string
	Desc  bool
}

// searchTerm is one validated search comparison. Op is one of =, !=, like,
// ilike, in, or not in; Values holds one value except for in and not in.
type searchTerm struct {
	Field  string
	Op     string
	Values []string
}

// subCollectionQuery is a validated sub-collection request (STD-API-02).
type subCollectionQuery struct {
	Page    int
	Size    int
	OrderBy []orderTerm
	Search  *searchNode
}

// Offset is the row offset of the requested page.
func (q subCollectionQuery) Offset() int { return (q.Page - 1) * q.Size }

// subCollectionSpec declares the sortable and searchable fields of one
// sub-collection and its default order.
type subCollectionSpec struct {
	Sortable       map[string]bool
	Searchable     map[string]bool
	DefaultOrderBy []orderTerm
}

// gatewaysSubCollection is the policy gateways sub-collection (PLAT-PGP-23).
var gatewaysSubCollection = subCollectionSpec{
	Sortable: map[string]bool{
		"gateway_name": true, "gateway_id": true, "condition": true,
		"would_reject_24h": true, "updated_at": true,
	},
	Searchable:     map[string]bool{"gateway_id": true, "gateway_name": true, "condition": true},
	DefaultOrderBy: []orderTerm{{Field: "gateway_name"}},
}

// findingsSubCollection is the per-policy findings sub-collection
// (PLAT-PGP-21): occurred_at is the only sortable field and no field is
// searchable.
var findingsSubCollection = subCollectionSpec{
	Sortable:       map[string]bool{"occurred_at": true},
	Searchable:     map[string]bool{},
	DefaultOrderBy: []orderTerm{{Field: "occurred_at", Desc: true}},
}

// parseSubCollectionQuery validates page, size, orderBy, and search against
// spec. Every rejection is a 400 that names the parameter (STD-API-02).
func parseSubCollectionQuery(q url.Values, spec subCollectionSpec) (subCollectionQuery, *errors.ServiceError) {
	out := subCollectionQuery{Page: 1, Size: subCollectionDefaultSize}
	if raw, ok := q["page"]; ok && len(raw) > 0 {
		n, err := strconv.Atoi(strings.TrimSpace(raw[0]))
		if err != nil || n < 1 {
			return out, errors.Validation("page must be an integer of 1 or greater")
		}
		out.Page = n
	}
	if raw, ok := q["size"]; ok && len(raw) > 0 {
		n, err := strconv.Atoi(strings.TrimSpace(raw[0]))
		if err != nil || n < 1 || n > subCollectionMaxSize {
			return out, errors.Validation("size must be an integer from 1 to %d", subCollectionMaxSize)
		}
		out.Size = n
	}
	order, svcErr := parseOrderBy(q.Get("orderBy"), spec)
	if svcErr != nil {
		return out, svcErr
	}
	out.OrderBy = order
	search, svcErr := parseSearch(q.Get("search"), spec)
	if svcErr != nil {
		return out, svcErr
	}
	out.Search = search
	return out, nil
}

// parseOrderBy parses comma-separated "<field> [asc|desc]" terms over the
// declared sortable fields. An empty value yields the declared default.
func parseOrderBy(raw string, spec subCollectionSpec) ([]orderTerm, *errors.ServiceError) {
	if strings.TrimSpace(raw) == "" {
		return append([]orderTerm{}, spec.DefaultOrderBy...), nil
	}
	var out []orderTerm
	seen := map[string]bool{}
	for _, part := range strings.Split(raw, ",") {
		fields := strings.Fields(part)
		if len(fields) == 0 || len(fields) > 2 {
			return nil, errors.Validation("orderBy must be comma-separated '<field> asc' or '<field> desc' terms")
		}
		term := orderTerm{Field: fields[0]}
		if !spec.Sortable[term.Field] {
			return nil, errors.Validation("orderBy field %q is not sortable", term.Field)
		}
		if len(fields) == 2 {
			switch strings.ToLower(fields[1]) {
			case "asc":
			case "desc":
				term.Desc = true
			default:
				return nil, errors.Validation("orderBy direction must be asc or desc, got %q", fields[1])
			}
		}
		if seen[term.Field] {
			return nil, errors.Validation("orderBy names field %q more than once", term.Field)
		}
		seen[term.Field] = true
		out = append(out, term)
	}
	return out, nil
}

// parseSearch parses the subset of the collection search language that the
// sub-collections support: comparisons "<field> = 'v'", "<field> != 'v'",
// "<field> like 'v%'", "<field> ilike 'v%'", "<field> in ('a', 'b')", and
// "<field> not in ('a')", combined with "and", "or", and parentheses ("and"
// binds tighter than "or"). Values are always single-quoted
// strings (a quote inside a value is doubled) and are bound as parameters,
// never spliced into SQL. Anything else is a 400 naming search.
func parseSearch(raw string, spec subCollectionSpec) (*searchNode, *errors.ServiceError) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	toks, svcErr := tokenizeSearch(raw)
	if svcErr != nil {
		return nil, svcErr
	}
	p := &searchParser{toks: toks, spec: spec}
	node, svcErr := p.parseOr(0)
	if svcErr != nil {
		return nil, svcErr
	}
	if p.i != len(p.toks) {
		return nil, searchInvalid("terms must be joined by and or or")
	}
	return node, nil
}

// maxSearchDepth bounds parenthesis nesting.
const maxSearchDepth = 16

func searchInvalid(format string, args ...interface{}) *errors.ServiceError {
	return errors.Validation("search is invalid: "+format, args...)
}

type searchParser struct {
	toks []token
	i    int
	spec subCollectionSpec
}

func (p *searchParser) keyword(word string) bool {
	if p.i < len(p.toks) && p.toks[p.i].kind == tokWord && strings.EqualFold(p.toks[p.i].text, word) {
		p.i++
		return true
	}
	return false
}

func (p *searchParser) parseOr(depth int) (*searchNode, *errors.ServiceError) {
	first, svcErr := p.parseAnd(depth)
	if svcErr != nil {
		return nil, svcErr
	}
	children := []*searchNode{first}
	for p.keyword("or") {
		next, svcErr := p.parseAnd(depth)
		if svcErr != nil {
			return nil, svcErr
		}
		children = append(children, next)
	}
	if len(children) == 1 {
		return first, nil
	}
	return &searchNode{Op: "or", Children: children}, nil
}

func (p *searchParser) parseAnd(depth int) (*searchNode, *errors.ServiceError) {
	first, svcErr := p.parsePrimary(depth)
	if svcErr != nil {
		return nil, svcErr
	}
	children := []*searchNode{first}
	for p.keyword("and") {
		next, svcErr := p.parsePrimary(depth)
		if svcErr != nil {
			return nil, svcErr
		}
		children = append(children, next)
	}
	if len(children) == 1 {
		return first, nil
	}
	return &searchNode{Op: "and", Children: children}, nil
}

func (p *searchParser) parsePrimary(depth int) (*searchNode, *errors.ServiceError) {
	if p.i < len(p.toks) && p.toks[p.i].kind == tokLParen {
		if depth >= maxSearchDepth {
			return nil, searchInvalid("parentheses are nested too deeply")
		}
		p.i++
		inner, svcErr := p.parseOr(depth + 1)
		if svcErr != nil {
			return nil, svcErr
		}
		if p.i >= len(p.toks) || p.toks[p.i].kind != tokRParen {
			return nil, searchInvalid("expected ')'")
		}
		p.i++
		return &searchNode{Op: "group", Children: []*searchNode{inner}}, nil
	}
	term, svcErr := p.parseComparison()
	if svcErr != nil {
		return nil, svcErr
	}
	return &searchNode{Term: term}, nil
}

// parseComparison parses one "<field> <op> <value>" comparison.
func (p *searchParser) parseComparison() (*searchTerm, *errors.ServiceError) {
	toks, spec := p.toks, p.spec
	i := p.i
	invalid := searchInvalid
	{
		if i >= len(toks) || toks[i].kind != tokWord {
			return nil, invalid("expected a field name")
		}
		field := toks[i].text
		if !spec.Searchable[field] {
			return nil, errors.Validation("search field %q is not searchable", field)
		}
		i++
		if i >= len(toks) {
			return nil, invalid("expected an operator after %q", field)
		}
		op := ""
		switch {
		case toks[i].kind == tokOp:
			op = toks[i].text
			i++
		case toks[i].kind == tokWord && strings.EqualFold(toks[i].text, "not") && i+1 < len(toks) && strings.EqualFold(toks[i+1].text, "in"):
			op = "not in"
			i += 2
		case toks[i].kind == tokWord:
			switch strings.ToLower(toks[i].text) {
			case "like", "ilike", "in":
				op = strings.ToLower(toks[i].text)
				i++
			}
		}
		if op == "" {
			return nil, invalid("unsupported operator after %q", field)
		}
		term := searchTerm{Field: field, Op: op}
		if op == "in" || op == "not in" {
			if i >= len(toks) || toks[i].kind != tokLParen {
				return nil, invalid("expected '(' after %s", op)
			}
			i++
			for {
				if i >= len(toks) || toks[i].kind != tokString {
					return nil, invalid("expected a quoted value in the %s list", op)
				}
				term.Values = append(term.Values, toks[i].text)
				i++
				if i < len(toks) && toks[i].kind == tokComma {
					i++
					continue
				}
				break
			}
			if i >= len(toks) || toks[i].kind != tokRParen {
				return nil, invalid("expected ')' to close the %s list", op)
			}
			i++
		} else {
			if i >= len(toks) || toks[i].kind != tokString {
				return nil, invalid("expected a quoted value after %s", op)
			}
			term.Values = []string{toks[i].text}
			i++
		}
		p.i = i
		return &term, nil
	}
}

// searchNode is a parsed search expression: a comparison (Term), an "and" or
// "or" of children, or a parenthesized "group" of one child.
type searchNode struct {
	Term     *searchTerm
	Op       string
	Children []*searchNode
}

// terms returns the comparisons of the expression in source order.
func (n *searchNode) terms() []searchTerm {
	if n == nil {
		return nil
	}
	if n.Term != nil {
		return []searchTerm{*n.Term}
	}
	var out []searchTerm
	for _, c := range n.Children {
		out = append(out, c.terms()...)
	}
	return out
}

type tokKind int

const (
	tokWord tokKind = iota
	tokString
	tokOp
	tokLParen
	tokRParen
	tokComma
)

type token struct {
	kind tokKind
	text string
}

func tokenizeSearch(raw string) ([]token, *errors.ServiceError) {
	var toks []token
	rs := []rune(raw)
	for i := 0; i < len(rs); {
		r := rs[i]
		switch {
		case unicode.IsSpace(r):
			i++
		case r == '(':
			toks = append(toks, token{kind: tokLParen})
			i++
		case r == ')':
			toks = append(toks, token{kind: tokRParen})
			i++
		case r == ',':
			toks = append(toks, token{kind: tokComma})
			i++
		case r == '=':
			toks = append(toks, token{kind: tokOp, text: "="})
			i++
		case r == '!' && i+1 < len(rs) && rs[i+1] == '=':
			toks = append(toks, token{kind: tokOp, text: "!="})
			i += 2
		case r == '<' && i+1 < len(rs) && rs[i+1] == '>':
			toks = append(toks, token{kind: tokOp, text: "!="})
			i += 2
		case r == '\'':
			var b strings.Builder
			i++
			closed := false
			for i < len(rs) {
				if rs[i] == '\'' {
					if i+1 < len(rs) && rs[i+1] == '\'' {
						b.WriteRune('\'')
						i += 2
						continue
					}
					i++
					closed = true
					break
				}
				b.WriteRune(rs[i])
				i++
			}
			if !closed {
				return nil, errors.Validation("search is invalid: unterminated quoted value")
			}
			toks = append(toks, token{kind: tokString, text: b.String()})
		case r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r):
			start := i
			for i < len(rs) && (rs[i] == '_' || unicode.IsLetter(rs[i]) || unicode.IsDigit(rs[i])) {
				i++
			}
			toks = append(toks, token{kind: tokWord, text: string(rs[start:i])})
		default:
			return nil, errors.Validation("search is invalid: unexpected character %q", string(r))
		}
	}
	return toks, nil
}
