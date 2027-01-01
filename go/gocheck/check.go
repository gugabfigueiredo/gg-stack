package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Finding is one style violation identified by a stable rule ID and remediation.
type Finding struct {
	File        string
	Line        int
	Rule        string
	Message     string
	Remediation string
}

func (f Finding) String() string {
	return fmt.Sprintf("%s:%d: [%s] %s — %s", f.File, f.Line, f.Rule, f.Message, f.Remediation)
}

var (
	reFailedTo  = regexp.MustCompile(`^(?i)(?:failed to|error |unable to|could not )`)
	reUppercase = regexp.MustCompile(`^[A-Z][a-z]`)
	reIPrefix   = regexp.MustCompile(`^I[A-Z][a-z]`)
	reWrites    = regexp.MustCompile(`^(?i:write)|^Fprint|^New(?:Writer|Encoder)`)
	notAnOutput = regexp.MustCompile(`Dial|Client|[Cc]onn|Accept|Upgrade|Hijack|Pipe|Reader|Query|FormFile|Repository|Pool|DB|Buffer|^Open(File)?$|^New$`)
	reTestCase  = regexp.MustCompile(`^.+ - should .+$`)
	layerNames  = map[string]bool{
		"domain": true, "service": true, "services": true,
		"adapter": true, "adapters": true, "model": true, "models": true,
		"util": true, "utils": true, "helper": true, "helpers": true, "common": true,
	}
	writeOpenFlags = map[string]bool{
		"O_WRONLY": true, "O_RDWR": true, "O_CREATE": true, "O_APPEND": true,
	}
	firstLogKey = map[string]int{
		"Debug": 1, "Info": 1, "Warn": 1, "Error": 1,
		"DebugContext": 2, "InfoContext": 2, "WarnContext": 2, "ErrorContext": 2,
		"Log": 3, "With": 0, "Any": 0, "String": 0, "Group": 1,
	}
	logMethods = map[string]bool{
		"Error": true, "ErrorContext": true, "Warn": true, "WarnContext": true,
		"Printf": true, "Println": true, "Print": true,
	}
)

// CheckSource parses one Go source file and returns its style findings.
func CheckSource(path string, src any) ([]Finding, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	isTest := strings.HasSuffix(path, "_test.go")
	c := &checker{fset: fset, path: path, file: file, isTest: isTest}
	c.checkPackage()
	c.checkDecls()
	if isTest {
		c.checkTestCases()
	}
	sort.Slice(c.findings, func(i, j int) bool {
		if c.findings[i].Line != c.findings[j].Line {
			return c.findings[i].Line < c.findings[j].Line
		}
		if c.findings[i].Rule != c.findings[j].Rule {
			return c.findings[i].Rule < c.findings[j].Rule
		}
		return c.findings[i].Message < c.findings[j].Message
	})
	return c.findings, nil
}

// CheckPath walks a file or directory and checks all non-vendor Go files.
func CheckPath(root string) ([]Finding, error) {
	var all []Finding
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if name == "vendor" || name == ".git" || (strings.HasPrefix(name, ".") && path != root) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		findings, err := CheckSource(path, nil)
		if err != nil {
			return err
		}
		all = append(all, findings...)
		return nil
	})
	return all, err
}

type checker struct {
	fset     *token.FileSet
	path     string
	file     *ast.File
	isTest   bool
	findings []Finding
}

func (c *checker) add(pos token.Pos, rule, msg, fix string) {
	c.findings = append(c.findings, Finding{
		File:        c.path,
		Line:        c.fset.Position(pos).Line,
		Rule:        rule,
		Message:     msg,
		Remediation: fix,
	})
}

func (c *checker) checkPackage() {
	if c.isTest || c.file.Name == nil {
		return
	}
	if layerNames[c.file.Name.Name] {
		c.add(
			c.file.Name.Pos(),
			"layer-package-name",
			fmt.Sprintf("package %q is named after a layer", c.file.Name.Name),
			"name the package after what it provides",
		)
	}
}

func (c *checker) checkDecls() {
	for _, decl := range c.file.Decls {
		switch d := decl.(type) {
		case *ast.GenDecl:
			c.checkGenDecl(d)
		case *ast.FuncDecl:
			c.checkFuncDecl(d)
		}
	}
}

func (c *checker) checkGenDecl(d *ast.GenDecl) {
	for _, spec := range d.Specs {
		switch s := spec.(type) {
		case *ast.TypeSpec:
			if _, ok := s.Type.(*ast.InterfaceType); ok && reIPrefix.MatchString(s.Name.Name) {
				c.add(
					s.Name.Pos(),
					"interface-i-prefix",
					fmt.Sprintf("interface %q uses an I-prefix", s.Name.Name),
					"drop the I-prefix and declare small interfaces at the consumer",
				)
			}
		case *ast.ValueSpec:
			for _, val := range s.Values {
				c.checkPackageValue(val)
			}
			if c.isTest || d.Tok != token.VAR {
				continue
			}
			c.checkPackageVar(s)
		}
	}
}

func (c *checker) checkPackageVar(s *ast.ValueSpec) {
	if isSlogLoggerType(s.Type) {
		c.add(
			s.Pos(),
			"package-logger-or-clock",
			"package-level logger variable",
			"inject *slog.Logger through constructor or options",
		)
		return
	}
	for _, val := range s.Values {
		if isGlobalLoggerOrClockInit(val) {
			c.add(
				s.Pos(),
				"package-logger-or-clock",
				"package-level logger or clock variable",
				"inject logger or Now func through options or parameters",
			)
			return
		}
	}
}

func (c *checker) checkFuncDecl(fn *ast.FuncDecl) {
	if !c.isTest && fn.Recv == nil && fn.Name.Name == "init" {
		c.add(
			fn.Name.Pos(),
			"init-func",
			"func init() hides startup work",
			"move initialization into a constructor or main",
		)
	}
	if fn.Body == nil {
		return
	}
	if !c.isTest {
		c.checkUnusedCloseError(fn.Body)
	}
	c.checkCode(fn.Body, fn.Body)
}

func (c *checker) checkPackageValue(val ast.Expr) {
	ast.Inspect(val, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.FuncLit:
			if !c.isTest {
				c.checkUnusedCloseError(node.Body)
			}
			c.checkCode(node.Body, node.Body)
			return false
		case *ast.CallExpr:
			c.checkCall(node)
		case *ast.CompositeLit:
			if !c.isTest {
				c.checkHTTPClientLit(node, &ast.BlockStmt{})
			}
		}
		return true
	})
}

func (c *checker) checkCode(code ast.Node, scope *ast.BlockStmt) {
	ast.Inspect(code, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.CallExpr:
			c.checkCall(node)
		case *ast.CompositeLit:
			if !c.isTest {
				c.checkHTTPClientLit(node, scope)
			}
		case *ast.IfStmt:
			if !c.isTest {
				c.checkLogAndReturn(node.Cond, node.Body.List)
			}
		case *ast.CaseClause:
			if !c.isTest && len(node.List) == 1 {
				c.checkLogAndReturn(node.List[0], node.Body)
			}
		}
		return true
	})
}

func (c *checker) checkCall(call *ast.CallExpr) {
	if ident, ok := call.Fun.(*ast.Ident); ok && !c.isTest && ident.Name == "panic" {
		c.add(
			call.Pos(),
			"panic",
			"panic() in non-test code",
			"return an error instead",
		)
		return
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return
	}
	if !c.isTest {
		c.checkLogErrorKey(sel, call)
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return
	}
	c.checkErrorCall(pkg.Name, sel.Sel.Name, call)
	if !c.isTest {
		c.checkUnboundedBody(pkg.Name, sel.Sel.Name, call)
		c.checkDefaultHTTPFunc(pkg.Name, sel.Sel.Name, call)
	}
}

func (c *checker) checkErrorCall(pkg, fn string, call *ast.CallExpr) {
	isErrorf := pkg == "fmt" && fn == "Errorf"
	isNewErr := pkg == "errors" && fn == "New"
	if (!isErrorf && !isNewErr) || len(call.Args) == 0 {
		return
	}
	lit, ok := call.Args[0].(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return
	}
	msg, err := strconv.Unquote(lit.Value)
	if err != nil {
		return
	}
	if reFailedTo.MatchString(msg) {
		c.add(
			call.Pos(),
			"error-failed-to",
			fmt.Sprintf("error message %q starts with filler prefix", msg),
			"state the operation directly, e.g. \"open config: %w\"",
		)
	} else if reUppercase.MatchString(msg) {
		c.add(
			call.Pos(),
			"error-uppercase",
			fmt.Sprintf("error message %q starts with uppercase", msg),
			"use lowercase without a trailing period",
		)
	}
	if !c.isTest && isErrorf && !strings.Contains(msg, "%w") &&
		(strings.Contains(msg, "%v") || strings.Contains(msg, "%s")) &&
		hasErrArg(call.Args[1:]) {
		c.add(
			call.Pos(),
			"error-not-wrapped",
			"fmt.Errorf formats err with %v/%s instead of %w",
			"use %w so errors.Is and errors.As preserve the cause",
		)
	}
}

func (c *checker) checkLogErrorKey(sel *ast.SelectorExpr, call *ast.CallExpr) {
	first, ok := firstLogKey[sel.Sel.Name]
	pkg, _ := sel.X.(*ast.Ident)
	if !ok || (pkg != nil && (pkg.Name == "http" || pkg.Name == "flag")) {
		return
	}
	for i := first; i < len(call.Args); i++ {
		if attr, ok := call.Args[i].(*ast.CallExpr); ok && isSlogCall(attr) {
			continue
		}
		key := call.Args[i]
		i++
		lit, ok := key.(*ast.BasicLit)
		if !ok || lit.Value != `"err"` {
			continue
		}
		c.add(
			lit.Pos(),
			"log-error-key",
			`structured log uses "err" instead of "error"`,
			`use "error" as the structured log key`,
		)
	}
}

func isSlogCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "slog"
}

func (c *checker) checkUnboundedBody(pkg, fn string, call *ast.CallExpr) {
	if len(call.Args) != 1 {
		return
	}
	isReadAll := pkg == "io" && fn == "ReadAll"
	isJSONDec := pkg == "json" && fn == "NewDecoder"
	if !isReadAll && !isJSONDec {
		return
	}
	if sel, ok := call.Args[0].(*ast.SelectorExpr); ok && sel.Sel.Name == "Body" {
		c.add(
			call.Pos(),
			"unbounded-read",
			fmt.Sprintf("%s.%s reads .Body without a size limit", pkg, fn),
			"wrap with http.MaxBytesReader or io.LimitReader",
		)
	}
}

func (c *checker) checkDefaultHTTPFunc(pkg, fn string, call *ast.CallExpr) {
	if pkg != "http" {
		return
	}
	switch fn {
	case "Get", "Post", "PostForm", "Head":
		c.add(
			call.Pos(),
			"http-client-timeout",
			fmt.Sprintf("http.%s uses http.DefaultClient with no timeout", fn),
			"use an http.Client with an explicit Timeout",
		)
	}
}

func (c *checker) checkHTTPClientLit(lit *ast.CompositeLit, body *ast.BlockStmt) {
	sel, ok := lit.Type.(*ast.SelectorExpr)
	if !ok {
		return
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok || pkg.Name != "http" || sel.Sel.Name != "Client" {
		return
	}
	for _, elt := range lit.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "Timeout" {
				return
			}
		}
	}
	if hasTimeoutAssignment(body) {
		return
	}
	c.add(
		lit.Pos(),
		"http-client-timeout",
		"http.Client literal without Timeout",
		"set Timeout on http.Client (defaulting opts.Timeout in NewClient)",
	)
}

func (c *checker) checkLogAndReturn(cond ast.Expr, stmts []ast.Stmt) {
	if !isErrNotNil(cond) {
		return
	}
	var logPos token.Pos
	var hasErrReturn bool
	for _, stmt := range stmts {
		if exprStmt, ok := stmt.(*ast.ExprStmt); ok {
			if call, ok := exprStmt.X.(*ast.CallExpr); ok && isLogCall(call) {
				logPos = call.Pos()
			}
		}
		if ret, ok := stmt.(*ast.ReturnStmt); ok && returnsNonNilErr(ret) {
			hasErrReturn = true
		}
	}
	if logPos.IsValid() && hasErrReturn {
		c.add(
			logPos,
			"log-and-return",
			"logs an error and also returns it in the same branch",
			"either log and handle the error, or return it to the boundary",
		)
	}
}

func (c *checker) checkUnusedCloseError(body *ast.BlockStmt) {
	writable := writersIn(body)
	if len(writable) == 0 {
		return
	}
	dropped, closes, synced := map[string][]token.Pos{}, map[string]int{}, map[string]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.DeferStmt:
			if name := closed(node.Call); writable[name] {
				dropped[name] = append(dropped[name], node.Pos())
			}
		case *ast.ExprStmt:
			if name := closed(node.X); writable[name] {
				dropped[name] = append(dropped[name], node.Pos())
			}
		case *ast.AssignStmt:
			blank, ok := node.Lhs[0].(*ast.Ident)
			if name := closed(node.Rhs[0]); ok && blank.Name == "_" && writable[name] {
				closes[name]--
			}
		case *ast.CallExpr:
			closes[closed(node)]++
			if sel, ok := node.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Sync" {
				if ident, ok := sel.X.(*ast.Ident); ok {
					synced[ident.Name] = true
				}
			}
		}
		return true
	})
	for name, positions := range dropped {
		if closes[name] > len(positions) || synced[name] {
			continue
		}
		for _, pos := range positions {
			c.add(
				pos,
				"close-error-unused",
				fmt.Sprintf("the error of %s.Close() is not used, and %s was written to", name, name),
				"use the error of "+name+".Close(): return it, or log it where nothing can be returned; "+
					"if writing failed and Close would publish the output, abort instead",
			)
		}
	}
}

func writersIn(body *ast.BlockStmt) map[string]bool {
	writers, made := map[string]bool{}, map[string]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.AssignStmt:
			if len(node.Rhs) != 1 {
				return true
			}
			call, isCall := node.Rhs[0].(*ast.CallExpr)
			ident, isIdent := node.Lhs[0].(*ast.Ident)
			if !isCall || !isIdent || ident.Name == "_" {
				return true
			}
			made[ident.Name] = !notAnOutput.MatchString(calledName(call))
			if isWritableOpen(call) || isNewWriter(call) {
				writers[ident.Name] = true
			}
		case *ast.CallExpr:
			if name := writtenBy(node); made[name] {
				writers[name] = true
			}
		}
		return true
	})
	return writers
}

func writtenBy(call *ast.CallExpr) string {
	name := calledName(call)
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok && strings.HasPrefix(name, "Write") {
		if ident, ok := sel.X.(*ast.Ident); ok {
			return ident.Name
		}
	}
	if !reWrites.MatchString(name) {
		return ""
	}
	for _, arg := range call.Args {
		ident, ok := arg.(*ast.Ident)
		if ok && ident.Name == "ctx" {
			continue
		}
		if ok {
			return ident.Name
		}
		break
	}
	return ""
}

func calledName(call *ast.CallExpr) string {
	fun := call.Fun
	switch generic := fun.(type) {
	case *ast.IndexExpr:
		fun = generic.X
	case *ast.IndexListExpr:
		fun = generic.X
	}
	switch fun := fun.(type) {
	case *ast.Ident:
		return fun.Name
	case *ast.SelectorExpr:
		return fun.Sel.Name
	}
	return ""
}

func isNewWriter(call *ast.CallExpr) bool {
	return strings.HasPrefix(calledName(call), "NewWriter")
}

func closed(expr ast.Expr) string {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return ""
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Close" {
		return ""
	}
	ident, ok := sel.X.(*ast.Ident)
	if !ok {
		return ""
	}
	return ident.Name
}

func (c *checker) checkTestCases() {
	ast.Inspect(c.file, func(n ast.Node) bool {
		kv, ok := n.(*ast.KeyValueExpr)
		if !ok {
			return true
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok || key.Name != "name" {
			return true
		}
		lit, ok := kv.Value.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		name, err := strconv.Unquote(lit.Value)
		if err != nil || name == "" || reTestCase.MatchString(name) {
			return true
		}
		c.add(
			lit.Pos(),
			"test-case-name",
			fmt.Sprintf("test case %q does not match \"<scenario> - should <expectation>\"", name),
			"rename to \"<scenario> - should <expectation>\"",
		)
		return true
	})
}

func isSlogLoggerType(expr ast.Expr) bool {
	star, ok := expr.(*ast.StarExpr)
	if !ok {
		return false
	}
	sel, ok := star.X.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "slog" && sel.Sel.Name == "Logger"
}

func isGlobalLoggerOrClockInit(expr ast.Expr) bool {
	if call, ok := expr.(*ast.CallExpr); ok {
		expr = call.Fun
	}
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	if pkg.Name == "slog" || pkg.Name == "log" {
		return true
	}
	return pkg.Name == "time" && sel.Sel.Name == "Now"
}

func hasErrArg(args []ast.Expr) bool {
	for _, arg := range args {
		if ident, ok := arg.(*ast.Ident); ok && ident.Name == "err" {
			return true
		}
	}
	return false
}

func hasTimeoutAssignment(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found {
			return false
		}
		assign, ok := n.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for _, lhs := range assign.Lhs {
			if sel, ok := lhs.(*ast.SelectorExpr); ok && sel.Sel.Name == "Timeout" {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func isErrNotNil(cond ast.Expr) bool {
	bin, ok := cond.(*ast.BinaryExpr)
	if !ok || bin.Op != token.NEQ {
		return false
	}
	lhs, lok := bin.X.(*ast.Ident)
	rhs, rok := bin.Y.(*ast.Ident)
	return lok && rok && lhs.Name == "err" && rhs.Name == "nil"
}

func isLogCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || !logMethods[sel.Sel.Name] {
		return false
	}
	var recv string
	switch x := sel.X.(type) {
	case *ast.Ident:
		recv = x.Name
	case *ast.SelectorExpr:
		recv = x.Sel.Name
	}
	lower := strings.ToLower(recv)
	return lower == "log" || lower == "logger" || lower == "slog" || strings.HasSuffix(lower, "log")
}

func returnsNonNilErr(ret *ast.ReturnStmt) bool {
	for _, res := range ret.Results {
		switch r := res.(type) {
		case *ast.Ident:
			if r.Name == "err" {
				return true
			}
		case *ast.CallExpr:
			if sel, ok := r.Fun.(*ast.SelectorExpr); ok {
				if pkg, ok := sel.X.(*ast.Ident); ok &&
					((pkg.Name == "fmt" && sel.Sel.Name == "Errorf") ||
						(pkg.Name == "errors" && (sel.Sel.Name == "New" || sel.Sel.Name == "Join"))) {
					return true
				}
			}
		}
	}
	return false
}

func isWritableOpen(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok || pkg.Name != "os" {
		return false
	}
	switch sel.Sel.Name {
	case "Create", "CreateTemp":
		return true
	case "OpenFile":
		if len(call.Args) < 2 {
			return false
		}
		found := false
		ast.Inspect(call.Args[1], func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && writeOpenFlags[sel.Sel.Name] {
				found = true
				return false
			}
			return !found
		})
		return found
	}
	return false
}
