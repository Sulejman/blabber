package tracer

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
)

// FunctionInfo holds information about a function
type FunctionInfo struct {
	Name       string
	File       string
	Line       int
	Signature  string
	Body       string
	Calls      []string // Functions called by this function
	CalledBy   []string // Functions that call this function (if known)
}

// CallGraph represents the traced call graph
type CallGraph struct {
	Root      string
	Functions map[string]*FunctionInfo
	Trace     []string // Ordered list of traced functions
	MaxDepth  int
}

// Tracer provides Go code tracing capabilities
type Tracer struct {
	fset      *token.FileSet
	packages  map[string]*ast.Package
	functions map[string]*FunctionInfo
	projectRoot string
}

// New creates a new tracer for the given project root
func New(projectRoot string) (*Tracer, error) {
	t := &Tracer{
		fset:        token.NewFileSet(),
		packages:    make(map[string]*ast.Package),
		functions:   make(map[string]*FunctionInfo),
		projectRoot: projectRoot,
	}

	// Parse all Go files in the project
	if err := t.parseProject(); err != nil {
		return nil, err
	}

	return t, nil
}

func (t *Tracer) parseProject() error {
	return filepath.Walk(t.projectRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil // Skip errors
		}

		// Skip vendor, .git, etc.
		base := filepath.Base(path)
		if info.IsDir() && (base == "vendor" || base == ".git" || base == "node_modules" || strings.HasPrefix(base, ".")) {
			return filepath.SkipDir
		}

		// Only process Go files
		if !info.IsDir() && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
			t.parseFile(path)
		}

		return nil
	})
}

func (t *Tracer) parseFile(path string) error {
	file, err := parser.ParseFile(t.fset, path, nil, parser.ParseComments)
	if err != nil {
		return err
	}

	// Extract functions
	ast.Inspect(file, func(n ast.Node) bool {
		switch fn := n.(type) {
		case *ast.FuncDecl:
			info := t.extractFunctionInfo(fn, path)
			t.functions[info.Name] = info
		}
		return true
	})

	return nil
}

func (t *Tracer) extractFunctionInfo(fn *ast.FuncDecl, filePath string) *FunctionInfo {
	pos := t.fset.Position(fn.Pos())

	name := fn.Name.Name
	// Include receiver for methods
	if fn.Recv != nil && len(fn.Recv.List) > 0 {
		if recvType := fn.Recv.List[0].Type; recvType != nil {
			name = fmt.Sprintf("(%s).%s", exprToString(recvType), fn.Name.Name)
		}
	}

	info := &FunctionInfo{
		Name:      name,
		File:      filePath,
		Line:      pos.Line,
		Signature: t.buildSignature(fn),
		Calls:     []string{},
	}

	// Extract function calls from body
	if fn.Body != nil {
		info.Calls = t.extractCalls(fn.Body)
		info.Body = t.extractBodyPreview(fn.Body, filePath)
	}

	return info
}

func (t *Tracer) buildSignature(fn *ast.FuncDecl) string {
	var sb strings.Builder
	sb.WriteString("func ")

	// Receiver
	if fn.Recv != nil && len(fn.Recv.List) > 0 {
		sb.WriteString("(")
		sb.WriteString(exprToString(fn.Recv.List[0].Type))
		sb.WriteString(") ")
	}

	sb.WriteString(fn.Name.Name)
	sb.WriteString("(")

	// Parameters
	if fn.Type.Params != nil {
		params := []string{}
		for _, p := range fn.Type.Params.List {
			paramType := exprToString(p.Type)
			if len(p.Names) > 0 {
				for _, name := range p.Names {
					params = append(params, name.Name+" "+paramType)
				}
			} else {
				params = append(params, paramType)
			}
		}
		sb.WriteString(strings.Join(params, ", "))
	}

	sb.WriteString(")")

	// Return types
	if fn.Type.Results != nil && len(fn.Type.Results.List) > 0 {
		sb.WriteString(" ")
		if len(fn.Type.Results.List) > 1 {
			sb.WriteString("(")
		}
		results := []string{}
		for _, r := range fn.Type.Results.List {
			results = append(results, exprToString(r.Type))
		}
		sb.WriteString(strings.Join(results, ", "))
		if len(fn.Type.Results.List) > 1 {
			sb.WriteString(")")
		}
	}

	return sb.String()
}

func (t *Tracer) extractCalls(body *ast.BlockStmt) []string {
	calls := []string{}
	seen := make(map[string]bool)

	ast.Inspect(body, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			callName := exprToString(call.Fun)
			// Skip if already seen or is a builtin
			if !seen[callName] && !isBuiltin(callName) {
				calls = append(calls, callName)
				seen[callName] = true
			}
		}
		return true
	})

	return calls
}

func (t *Tracer) extractBodyPreview(body *ast.BlockStmt, filePath string) string {
	start := t.fset.Position(body.Pos())
	end := t.fset.Position(body.End())

	content, err := os.ReadFile(filePath)
	if err != nil {
		return ""
	}

	lines := strings.Split(string(content), "\n")

	// Extract body lines (limit to 20 lines)
	startLine := start.Line - 1
	endLine := end.Line
	if endLine-startLine > 20 {
		endLine = startLine + 20
	}

	if startLine >= 0 && endLine <= len(lines) {
		return strings.Join(lines[startLine:endLine], "\n")
	}

	return ""
}

// Trace traces a function and its call chain to the specified depth
func (t *Tracer) Trace(funcName string, maxDepth int) *CallGraph {
	graph := &CallGraph{
		Root:      funcName,
		Functions: make(map[string]*FunctionInfo),
		Trace:     []string{},
		MaxDepth:  maxDepth,
	}

	t.traceRecursive(funcName, 0, maxDepth, graph, make(map[string]bool))

	return graph
}

func (t *Tracer) traceRecursive(funcName string, depth, maxDepth int, graph *CallGraph, visited map[string]bool) {
	if depth > maxDepth || visited[funcName] {
		return
	}
	visited[funcName] = true

	// Find the function (try exact match first, then partial)
	info := t.findFunction(funcName)
	if info == nil {
		return
	}

	graph.Functions[funcName] = info
	graph.Trace = append(graph.Trace, funcName)

	// Trace called functions
	for _, call := range info.Calls {
		t.traceRecursive(call, depth+1, maxDepth, graph, visited)
	}
}

func (t *Tracer) findFunction(name string) *FunctionInfo {
	// Exact match
	if info, ok := t.functions[name]; ok {
		return info
	}

	// Partial match (function name without receiver)
	for fnName, info := range t.functions {
		if strings.HasSuffix(fnName, "."+name) || fnName == name {
			return info
		}
	}

	return nil
}

// ForPrompt returns a formatted string suitable for LLM context
func (g *CallGraph) ForPrompt() string {
	var sb strings.Builder

	sb.WriteString(fmt.Sprintf("=== Call Trace for %s (depth: %d) ===\n\n", g.Root, g.MaxDepth))

	for _, fnName := range g.Trace {
		info := g.Functions[fnName]
		if info == nil {
			continue
		}

		sb.WriteString(fmt.Sprintf("## %s\n", info.Name))
		sb.WriteString(fmt.Sprintf("File: %s:%d\n", info.File, info.Line))
		sb.WriteString(fmt.Sprintf("Signature: %s\n", info.Signature))

		if len(info.Calls) > 0 {
			sb.WriteString(fmt.Sprintf("Calls: %s\n", strings.Join(info.Calls, ", ")))
		}

		if info.Body != "" {
			sb.WriteString("```go\n")
			sb.WriteString(info.Body)
			sb.WriteString("\n```\n")
		}
		sb.WriteString("\n")
	}

	return sb.String()
}

// Helper functions

func exprToString(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return exprToString(e.X) + "." + e.Sel.Name
	case *ast.StarExpr:
		return "*" + exprToString(e.X)
	case *ast.ArrayType:
		return "[]" + exprToString(e.Elt)
	case *ast.MapType:
		return "map[" + exprToString(e.Key) + "]" + exprToString(e.Value)
	case *ast.FuncType:
		return "func(...)"
	case *ast.InterfaceType:
		return "interface{}"
	case *ast.ChanType:
		return "chan " + exprToString(e.Value)
	default:
		return fmt.Sprintf("%T", expr)
	}
}

func isBuiltin(name string) bool {
	builtins := map[string]bool{
		"len": true, "cap": true, "make": true, "new": true,
		"append": true, "copy": true, "delete": true,
		"panic": true, "recover": true, "close": true,
		"print": true, "println": true,
		"complex": true, "real": true, "imag": true,
	}
	return builtins[name]
}

// QuickTrace is a convenience function for one-off tracing
func QuickTrace(projectRoot, funcName string, depth int) (string, error) {
	tracer, err := New(projectRoot)
	if err != nil {
		return "", err
	}

	graph := tracer.Trace(funcName, depth)
	if len(graph.Functions) == 0 {
		return "", fmt.Errorf("function %s not found", funcName)
	}

	return graph.ForPrompt(), nil
}

// ListFunctions returns all functions in the project
func (t *Tracer) ListFunctions() []string {
	names := make([]string, 0, len(t.functions))
	for name := range t.functions {
		names = append(names, name)
	}
	return names
}
