package permguard

import (
	"go/ast"
	"go/token"
	"regexp"
	"strings"
)

// Directive в doc-комментарии метода отключает проверку для публичных endpoint'ов.
//
//	//permguard:allow embed is public by token.
const Directive = "permguard:allow"

// config – параметры линтера, см. flags в New.
type config struct {
	// ids – имена полей (DiagramId, UserId), по которым метод считается работающим с чужим объектом.
	ids map[string]struct{}
	// check – regexp имени проверки прав (поля-сервиса или метода).
	check *regexp.Regexp
	// serviceSuffix – суффикс полей-сервисов, вызовы которых требуют проверки прав.
	serviceSuffix string
	// allow – методы из allowlist.
	allow map[string]struct{}
	// isPackage – X в selector является пакетом (oas.DiagramId), nil – считать, что пакетов нет.
	isPackage func(ast.Expr) bool
}

// facts – что нашлось в теле метода.
type facts struct {
	// ID – имя первого найденного поля-идентификатора (DiagramId, UserId).
	ID string
	// Service – первый вызов сервиса, nil – метод сервисы не вызывает.
	Service *ast.CallExpr
	// Checked – перед первым вызовом сервиса есть вызов проверки прав.
	Checked bool
}

// callKind – чем является вызов вида h.field.Method(...).
type callKind int

const (
	callOther callKind = iota
	callCheck
	callService
)

// inspectFunc обходит тело метода в порядке исходника и собирает facts.
func inspectFunc(fn *ast.FuncDecl, cfg config) facts {
	var c collector

	c.cfg = cfg
	if fn.Body != nil {
		ast.Inspect(fn.Body, c.visit)
	}

	c.f.Checked = c.checkedBeforeService()

	return c.f
}

// collector – накопитель фактов по телу одного метода.
type collector struct {
	cfg    config
	f      facts
	checks []token.Pos
}

func (c *collector) visit(node ast.Node) bool {
	switch n := node.(type) {
	case *ast.SelectorExpr:
		if c.f.ID == "" {
			c.f.ID = subjectID(n, c.cfg)
		}
	case *ast.CallExpr:
		c.addCall(n)
	default:
	}

	return true
}

func (c *collector) addCall(n *ast.CallExpr) {
	switch classifyCall(n, c.cfg) {
	case callCheck:
		c.checks = append(c.checks, n.Pos())
	case callService:
		if c.f.Service == nil {
			c.f.Service = n
		}
	default:
	}
}

// checkedBeforeService – был ли вызов проверки до первого вызова сервиса.
func (c *collector) checkedBeforeService() bool {
	if c.f.Service == nil {
		return false
	}

	for _, pos := range c.checks {
		if pos < c.f.Service.Pos() {
			return true
		}
	}

	return false
}

// subjectID – имя поля-идентификатора в selector (params.DiagramId), иначе "".
// Пакет (oas.DiagramId) не считается.
func subjectID(n *ast.SelectorExpr, cfg config) string {
	ident, ok := n.X.(*ast.Ident)
	if !ok || !isLower(ident.Name) || cfg.isPackage(ident) {
		return ""
	}

	if _, known := cfg.ids[n.Sel.Name]; !known {
		return ""
	}

	return n.Sel.Name
}

// classifyCall классифицирует вызов: проверка прав, вызов сервиса или что-то другое.
func classifyCall(n *ast.CallExpr, cfg config) callKind {
	fun, ok := n.Fun.(*ast.SelectorExpr)
	if !ok {
		return callOther
	}

	field, ok := fun.X.(*ast.SelectorExpr)
	if !ok {
		return callOther
	}

	recv, ok := field.X.(*ast.Ident)
	if !ok || !isLower(recv.Name) || cfg.isPackage(recv) {
		return callOther
	}

	if cfg.check.MatchString(field.Sel.Name) || cfg.check.MatchString(fun.Sel.Name) {
		return callCheck
	}

	if strings.HasSuffix(field.Sel.Name, cfg.serviceSuffix) {
		return callService
	}

	return callOther
}

// hasAllowDirective – есть ли Directive в doc-комментарии метода.
func hasAllowDirective(doc *ast.CommentGroup) bool {
	if doc == nil {
		return false
	}

	for _, comment := range doc.List {
		if strings.HasPrefix(comment.Text, "//"+Directive) {
			return true
		}
	}

	return false
}

func isLower(s string) bool {
	return s != "" && s[0] >= 'a' && s[0] <= 'z'
}
