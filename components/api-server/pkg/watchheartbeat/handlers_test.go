package watchheartbeat_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
)

// specWatchRPCs is the table of CTRL-WHB-01: every Watch* RPC whose response
// carries the shared EventType in a type field.
var specWatchRPCs = []string{
	"WatchAgentRuntimes",
	"WatchAgentWorkspaces",
	"WatchCIProviders",
	"WatchCITrusts",
	"WatchGateways",
	"WatchImportedPlatformServiceAccounts",
	"WatchInferenceRoutes",
	"WatchManagedClusters",
	"WatchPlatformGatewayPolicies",
	"WatchProviderBindings",
	"WatchProviderSpecs",
	"WatchRepositories",
	"WatchRoleBindings",
	"WatchSandboxTemplates",
	"WatchSecretSources",
	"WatchWorkspaceMemberships",
}

// typedWatchRPCs returns, from the registered proto descriptors, every
// server-streaming RPC whose response has a type field of the shared EventType.
func typedWatchRPCs(t *testing.T) []string {
	t.Helper()
	// Reference the generated package so its descriptors are registered.
	eventType := pb.EventType_EVENT_TYPE_HEARTBEAT.Descriptor().FullName()
	var names []string
	protoregistry.GlobalFiles.RangeFilesByPackage("hypershell.v1", func(fd protoreflect.FileDescriptor) bool {
		services := fd.Services()
		for i := range services.Len() {
			methods := services.Get(i).Methods()
			for j := range methods.Len() {
				m := methods.Get(j)
				if !m.IsStreamingServer() || m.IsStreamingClient() {
					continue
				}
				field := m.Output().Fields().ByName("type")
				if field != nil && field.Kind() == protoreflect.EnumKind && field.Enum().FullName() == eventType {
					names = append(names, string(m.Name()))
				}
			}
		}
		return true
	})
	sort.Strings(names)
	return names
}

// The table in CTRL-WHB-01 lists exactly the typed watch RPCs of the proto.
// Verifies: CTRL-WHB-01.02
func TestSpecTableMatchesTypedWatchRPCs(t *testing.T) {
	if got := typedWatchRPCs(t); !slices.Equal(got, specWatchRPCs) {
		t.Fatalf("typed watch RPCs in the proto = %v\nwant the CTRL-WHB-01 table %v", got, specWatchRPCs)
	}
	if pb.EventType_EVENT_TYPE_HEARTBEAT != 4 {
		t.Fatalf("EVENT_TYPE_HEARTBEAT = %d, want 4", pb.EventType_EVENT_TYPE_HEARTBEAT)
	}
}

// handlerCheck is what the source of one Watch* handler shows.
type handlerCheck struct {
	wraps, reassigns, stops bool
	// usedBeforeWrap is true when the stream is sent on, or passed to a
	// helper such as a replay function, before stream = hb, so that frame
	// would not restart the heartbeat timer.
	usedBeforeWrap bool
	// heartbeatCases counts select cases on <-hb.C() that share their select
	// with the <-sub.Events case.
	heartbeatCases int
	// extraCalls lists calls in a heartbeat case other than hb.SendHeartbeat
	// and slog logging.
	extraCalls []string
}

func isSel(e ast.Expr, x, sel string) bool {
	s, ok := e.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok := s.X.(*ast.Ident)
	return ok && id.Name == x && s.Sel.Name == sel
}

// recvFrom returns the channel expression a select case receives from.
func recvFrom(comm ast.Stmt) ast.Expr {
	var expr ast.Expr
	switch s := comm.(type) {
	case *ast.ExprStmt:
		expr = s.X
	case *ast.AssignStmt:
		if len(s.Rhs) == 1 {
			expr = s.Rhs[0]
		}
	}
	if u, ok := expr.(*ast.UnaryExpr); ok && u.Op == token.ARROW {
		return u.X
	}
	return nil
}

func checkHandler(body *ast.BlockStmt) handlerCheck {
	var c handlerCheck
	var reassignPos, firstUse token.Pos
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			if isSel(n.Fun, "watchheartbeat", "Wrap") && len(n.Args) == 2 {
				if id, ok := n.Args[0].(*ast.Ident); ok && id.Name == "stream" {
					c.wraps = true
				}
				return true
			}
			used := isSel(n.Fun, "stream", "Send") || isSel(n.Fun, "stream", "SendHeader") || isSel(n.Fun, "stream", "SetHeader")
			for _, arg := range n.Args {
				if id, ok := arg.(*ast.Ident); ok && id.Name == "stream" {
					used = true
				}
			}
			if used && (firstUse == token.NoPos || n.Pos() < firstUse) {
				firstUse = n.Pos()
			}
		case *ast.AssignStmt:
			if len(n.Lhs) == 1 && len(n.Rhs) == 1 && n.Tok == token.ASSIGN {
				l, lok := n.Lhs[0].(*ast.Ident)
				r, rok := n.Rhs[0].(*ast.Ident)
				if lok && rok && l.Name == "stream" && r.Name == "hb" {
					c.reassigns = true
					reassignPos = n.Pos()
				}
			}
		case *ast.DeferStmt:
			if isSel(n.Call.Fun, "hb", "Stop") {
				c.stops = true
			}
		case *ast.SelectStmt:
			var hbClauses []*ast.CommClause
			events := false
			for _, stmt := range n.Body.List {
				clause := stmt.(*ast.CommClause)
				ch := recvFrom(clause.Comm)
				if call, ok := ch.(*ast.CallExpr); ok && isSel(call.Fun, "hb", "C") {
					hbClauses = append(hbClauses, clause)
				}
				if isSel(ch, "sub", "Events") {
					events = true
				}
			}
			if !events {
				return true
			}
			for _, clause := range hbClauses {
				c.heartbeatCases++
				for _, stmt := range clause.Body {
					ast.Inspect(stmt, func(n ast.Node) bool {
						call, ok := n.(*ast.CallExpr)
						if !ok {
							return true
						}
						if isSel(call.Fun, "hb", "SendHeartbeat") {
							return true
						}
						if s, ok := call.Fun.(*ast.SelectorExpr); ok {
							if id, ok := s.X.(*ast.Ident); ok && id.Name == "slog" {
								return true
							}
						}
						c.extraCalls = append(c.extraCalls, exprName(call.Fun))
						return true
					})
				}
			}
		}
		return true
	})
	c.usedBeforeWrap = firstUse != token.NoPos && (reassignPos == token.NoPos || firstUse < reassignPos)
	return c
}

func exprName(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return exprName(e.X) + "." + e.Sel.Name
	default:
		return "call"
	}
}

// Every typed Watch* handler wraps its stream for heartbeats, sends every frame
// through the wrapper, and sends heartbeats from the select loop that reads the
// event broker subscription, so a blocked loop sends none. The heartbeat case
// does nothing but send the frame and log: no database query, broker call,
// scope lookup, or resource load.
// Verifies: CTRL-WHB-01.02, CTRL-WHB-04.01, CTRL-WHB-04.02
func TestEveryTypedWatchHandlerSendsHeartbeatsFromItsLoop(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "plugins", "*", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	for _, name := range specWatchRPCs {
		want[name] = true
	}
	found := map[string]handlerCheck{}
	fset := token.NewFileSet()
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || fn.Body == nil || !want[fn.Name.Name] {
				continue
			}
			if _, dup := found[fn.Name.Name]; dup {
				t.Fatalf("two handlers named %s", fn.Name.Name)
			}
			found[fn.Name.Name] = checkHandler(fn.Body)
		}
	}
	for _, name := range specWatchRPCs {
		c, ok := found[name]
		if !ok {
			t.Errorf("%s: no handler found under plugins/", name)
			continue
		}
		if !c.wraps || !c.reassigns || !c.stops {
			t.Errorf("%s: wraps stream = %v, sends through the wrapper = %v, stops the timer = %v; want all true", name, c.wraps, c.reassigns, c.stops)
		}
		if c.usedBeforeWrap {
			t.Errorf("%s: the stream is sent on or passed to a helper before stream = hb; that frame would not restart the heartbeat timer", name)
		}
		if c.heartbeatCases != 1 {
			t.Errorf("%s: %d heartbeat cases in the select over sub.Events, want 1", name, c.heartbeatCases)
		}
		if len(c.extraCalls) != 0 {
			t.Errorf("%s: heartbeat case makes other calls %v; a heartbeat must do no resource work", name, c.extraCalls)
		}
	}
}
