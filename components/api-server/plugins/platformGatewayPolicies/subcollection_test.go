package platformGatewayPolicies

import (
	"net/url"
	"strings"
	"testing"

	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
)

// Verifies: STD-API-02.01, PLAT-PGP-23.01
func TestSubCollectionSizeBounds(t *testing.T) {
	for _, raw := range []string{"0", "101", "-1", "abc"} {
		_, svcErr := parseSubCollectionQuery(url.Values{"size": {raw}}, gatewaysSubCollection)
		if svcErr == nil {
			t.Fatalf("size=%s: expected a 400", raw)
		}
		if svcErr.HttpCode != 400 || !strings.Contains(svcErr.Reason, "size") {
			t.Fatalf("size=%s: expected a 400 naming size, got %d %q", raw, svcErr.HttpCode, svcErr.Reason)
		}
	}
	q, svcErr := parseSubCollectionQuery(url.Values{}, gatewaysSubCollection)
	if svcErr != nil {
		t.Fatalf("defaults: %v", svcErr)
	}
	if q.Page != 1 || q.Size != 20 {
		t.Fatalf("defaults: got page %d size %d", q.Page, q.Size)
	}
	if len(q.OrderBy) != 1 || q.OrderBy[0].Field != "gateway_name" || q.OrderBy[0].Desc {
		t.Fatalf("default order must be gateway_name asc, got %+v", q.OrderBy)
	}
	q, svcErr = parseSubCollectionQuery(url.Values{"size": {"100"}, "page": {"3"}}, gatewaysSubCollection)
	if svcErr != nil || q.Size != 100 || q.Offset() != 200 {
		t.Fatalf("size=100 page=3: got %+v %v", q, svcErr)
	}
	if _, svcErr := parseSubCollectionQuery(url.Values{"page": {"0"}}, gatewaysSubCollection); svcErr == nil || !strings.Contains(svcErr.Reason, "page") {
		t.Fatalf("page=0 must be rejected naming page, got %v", svcErr)
	}
}

// Verifies: PLAT-PGP-21, PLAT-PGP-23, STD-API-02
func TestSubCollectionOrderBy(t *testing.T) {
	q, svcErr := parseSubCollectionQuery(url.Values{"orderBy": {"condition asc, would_reject_24h desc"}}, gatewaysSubCollection)
	if svcErr != nil {
		t.Fatalf("valid orderBy rejected: %v", svcErr)
	}
	if len(q.OrderBy) != 2 || q.OrderBy[0] != (orderTerm{Field: "condition"}) || q.OrderBy[1] != (orderTerm{Field: "would_reject_24h", Desc: true}) {
		t.Fatalf("unexpected order %+v", q.OrderBy)
	}
	for _, raw := range []string{"name asc", "condition sideways", "condition asc extra", "condition, condition", ","} {
		_, svcErr := parseSubCollectionQuery(url.Values{"orderBy": {raw}}, gatewaysSubCollection)
		if svcErr == nil || svcErr.HttpCode != 400 || !strings.Contains(svcErr.Reason, "orderBy") {
			t.Fatalf("orderBy=%q: expected a 400 naming orderBy, got %v", raw, svcErr)
		}
	}
	// The findings sub-collection accepts only occurred_at, newest first by default.
	q, svcErr = parseSubCollectionQuery(url.Values{}, findingsSubCollection)
	if svcErr != nil || len(q.OrderBy) != 1 || !q.OrderBy[0].Desc || q.OrderBy[0].Field != "occurred_at" {
		t.Fatalf("findings default order must be occurred_at desc, got %+v %v", q.OrderBy, svcErr)
	}
	if _, svcErr := parseSubCollectionQuery(url.Values{"orderBy": {"gateway_id asc"}}, findingsSubCollection); svcErr == nil {
		t.Fatal("findings must reject orderBy on gateway_id")
	}
	if _, svcErr := parseSubCollectionQuery(url.Values{"search": {"gateway_id = 'g'"}}, findingsSubCollection); svcErr == nil || !strings.Contains(svcErr.Reason, "search") {
		t.Fatalf("findings declare no search field, got %v", svcErr)
	}
}

// Verifies: PLAT-PGP-23.02, STD-API-02
func TestSubCollectionSearch(t *testing.T) {
	cases := map[string][]searchTerm{
		"gateway_name like 'team-a%'": {{Field: "gateway_name", Op: "like", Values: []string{"team-a%"}}},
		"condition = 'Pending' and gateway_id in ('a', 'b')": {
			{Field: "condition", Op: "=", Values: []string{"Pending"}},
			{Field: "gateway_id", Op: "in", Values: []string{"a", "b"}},
		},
		"gateway_name = 'it''s'":                   {{Field: "gateway_name", Op: "=", Values: []string{"it's"}}},
		"condition not in ('Applied')":             {{Field: "condition", Op: "not in", Values: []string{"Applied"}}},
		"gateway_id != 'x' AND condition <> 'y'":   {{Field: "gateway_id", Op: "!=", Values: []string{"x"}}, {Field: "condition", Op: "!=", Values: []string{"y"}}},
		"gateway_name ilike '%; DROP TABLE x; --'": {{Field: "gateway_name", Op: "ilike", Values: []string{"%; DROP TABLE x; --"}}},
	}
	for raw, want := range cases {
		q, svcErr := parseSubCollectionQuery(url.Values{"search": {raw}}, gatewaysSubCollection)
		if svcErr != nil {
			t.Fatalf("search %q rejected: %v", raw, svcErr)
		}
		terms := q.Search.terms()
		if len(terms) != len(want) {
			t.Fatalf("search %q: got %+v", raw, terms)
		}
		for i := range want {
			got := terms[i]
			if got.Field != want[i].Field || got.Op != want[i].Op || strings.Join(got.Values, "|") != strings.Join(want[i].Values, "|") {
				t.Fatalf("search %q term %d: got %+v want %+v", raw, i, got, want[i])
			}
		}
	}
	for _, raw := range []string{
		"message = 'x'",
		"gateway_id = x",
		"gateway_id = 'x' xor condition = 'y'",
		"gateway_id = 'unterminated",
		"gateway_id in ()",
		"gateway_id > 'a'",
		"gateway_id = 'a'; DROP TABLE gateways",
		"gateway_id",
		"(gateway_id = 'a'",
		"gateway_id = 'a' or",
		"()",
	} {
		_, svcErr := parseSubCollectionQuery(url.Values{"search": {raw}}, gatewaysSubCollection)
		if svcErr == nil || svcErr.HttpCode != 400 || !strings.Contains(svcErr.Reason, "search") {
			t.Fatalf("search %q: expected a 400 naming search, got %v", raw, svcErr)
		}
	}
}

// Verifies: PLAT-PGP-23, STD-API-02
func TestSubCollectionSearchOrAndParentheses(t *testing.T) {
	raw := "(gateway_name ilike '%abc%' or gateway_id ilike '%abc%') and condition = 'Pending'"
	q, svcErr := parseSubCollectionQuery(url.Values{"search": {raw}}, gatewaysSubCollection)
	if svcErr != nil {
		t.Fatalf("console search rejected: %v", svcErr)
	}
	root := q.Search
	if root.Op != "and" || len(root.Children) != 2 {
		t.Fatalf("expected and of two children, got %+v", root)
	}
	group := root.Children[0]
	if group.Op != "group" || group.Children[0].Op != "or" || len(group.Children[0].Children) != 2 {
		t.Fatalf("expected a parenthesized or, got %+v", group)
	}
	if root.Children[1].Term == nil || root.Children[1].Term.Field != "condition" {
		t.Fatalf("expected condition comparison, got %+v", root.Children[1])
	}

	// The gateway_name comparison is rendered under the caller's visibility.
	var sb sqlBuilder
	scope := GatewayNameScope{IDs: []string{"gw-g"}}
	if err := rolloutSearchClause(&sb, q.Search, scope); err != nil {
		t.Fatalf("render: %v", err)
	}
	sql := sb.b.String()
	if !strings.Contains(sql, "(g.id = ANY(?::text[]) AND g.name ILIKE ?)") || !strings.Contains(sql, " OR ") || !strings.Contains(sql, "s.condition = ?") {
		t.Fatalf("unexpected SQL %q", sql)
	}
	if len(sb.args) != 4 {
		t.Fatalf("expected 4 bound arguments, got %d", len(sb.args))
	}
	if strings.Contains(sql, "abc") || strings.Contains(sql, "Pending") {
		t.Fatalf("values must be bound, not spliced: %q", sql)
	}

	// and binds tighter than or.
	q, svcErr = parseSubCollectionQuery(url.Values{"search": {"gateway_id = 'a' or gateway_id = 'b' and condition = 'Applied'"}}, gatewaysSubCollection)
	if svcErr != nil || q.Search.Op != "or" || q.Search.Children[1].Op != "and" {
		t.Fatalf("precedence: got %+v %v", q.Search, svcErr)
	}
}

// Verifies: SEC-RBAC-30.05, PLAT-PGP-23.03
func TestGatewayNameScopeFromBindings(t *testing.T) {
	g, h := "gw-g", "gw-h"
	scope := nameScopeFromBindings([]rbac.BindingSummary{
		{RoleName: "platform-policy:admin", Scope: "global"},
		{RoleName: "gateway:viewer", Scope: "gateway", GatewayID: &g},
	})
	if scope.All || len(scope.IDs) != 1 || scope.IDs[0] != g {
		t.Fatalf("policy admin with a viewer binding on G may read only G's name, got %+v", scope)
	}
	for _, id := range scope.IDs {
		if id == h {
			t.Fatal("H must not be readable")
		}
	}
	expr, args := scope.visibleExpr()
	if expr != "g.id = ANY(?::text[])" || len(args) != 1 {
		t.Fatalf("unexpected visibility expression %q %v", expr, args)
	}
	for _, role := range []string{"platform:admin", "fleet:reader"} {
		if s := nameScopeFromBindings([]rbac.BindingSummary{{RoleName: role, Scope: "global"}}); !s.All {
			t.Fatalf("%s must read every gateway name", role)
		}
	}
	none := nameScopeFromBindings([]rbac.BindingSummary{{RoleName: "platform-policy:admin", Scope: "global"}})
	if expr, _ := none.visibleExpr(); expr != "FALSE" {
		t.Fatalf("a caller without gateway bindings reads no name, got %q", expr)
	}
}

// Verifies: PLAT-PGP-24
func TestImpactScopeUsesEffectiveMode(t *testing.T) {
	policies := PlatformGatewayPolicyList{
		{Name: "audit-one", EnforcementMode: ModeAudit},
		{Name: "enforced", EnforcementMode: ModeEnforce},
	}
	policies[0].ID, policies[1].ID = "p1", "p2"
	s := impactScope(policies, ModeAudit)
	if len(s.PolicyIDs) != 2 || len(s.AuditNames) != 1 || s.AuditNames[0] != "audit-one" {
		t.Fatalf("unexpected scope under audit toggle: %+v", s)
	}
	s = impactScope(policies, ModeEnforce)
	if len(s.AuditNames) != 0 {
		t.Fatalf("no policy is audit-only when the toggle enforces, got %+v", s.AuditNames)
	}
}
