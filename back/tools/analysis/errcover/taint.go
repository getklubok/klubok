package errcover

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

// errorsIsArgs – число аргументов errors.Is.
const errorsIsArgs = 2

// errorInterface – интерфейс error; nil – во Universe его нет.
func errorInterface() *types.Interface {
	iface, isInterface := types.Universe.Lookup("error").Type().Underlying().(*types.Interface)
	if !isInterface {
		return nil
	}

	return iface
}

// taint – обходит тело функции и следит за ошибками, которые проходят через него.
type taint struct {
	r *registry
	// vars – переменная и ошибки, которые она может нести.
	vars map[*types.Var][]string
	// checked – доменные ошибки, использованные в теле.
	checked map[string]struct{}
	// returns – ошибки, вернувшиеся через return, и позиция оператора.
	returns []returnErrs
	// guards – ветки if/switch, открытые из-за ошибки.
	guards []guard

	// handler – идёт обход handler-метода: вызовы сервисов запоминаются.
	handler bool
	// record – вызовы сервисов, которые могут вернуть доменную ошибку.
	record []serviceCall
	// helpers – функции своего пакета, вызванные из handler-метода.
	helpers []*types.Func
}

// returnErrs – ошибки одного оператора return.
type returnErrs struct {
	pos  token.Pos
	errs []string
}

// guard – ветка if/switch, открытая из-за ошибки.
type guard struct {
	body *ast.BlockStmt
	// errs – ошибки, из-за которых ветка могла открыться.
	errs []string
	// excluded – ошибки, которые условие ветки исключило (`!errors.Is(err, X)`).
	excluded []string
}

// serviceCall – вызов сервиса, который может вернуть доменную ошибку.
type serviceCall struct {
	pos  ast.Node
	name string
	errs []string
}

func (t *taint) visit(node ast.Node) bool {
	switch n := node.(type) {
	case *ast.Ident:
		if id, isSentinel := t.r.sentinel(n); isSentinel {
			t.checked[id] = struct{}{}
		}
	case *ast.AssignStmt:
		t.assign(n)
	case *ast.IfStmt:
		// Инициализация `if err := f(); err != nil` ещё не посещена, её ошибки берутся из выражения.
		errs := append(t.exprErrs(n.Cond), t.exprErrs(n.Init)...)
		kept, excluded := t.condErrs(n.Cond, errs)
		t.addGuard(n.Body, kept, excluded)
	case *ast.SwitchStmt:
		// switch без выражения открывается переменными из условий case.
		t.addGuard(n.Body, t.tagErrs(n), nil)
	case *ast.TypeSwitchStmt:
		t.addGuard(n.Body, t.exprErrs(n.Assign), nil)
	case *ast.ReturnStmt:
		errs := t.resultsErrs(n)

		// В handler любой return внутри ветки по ошибке – ответ на неё (например, 500),
		// а return самой ошибки (`return h.svc.Get(...)`) – ответ и без ветки.
		if t.handler {
			t.returns = append(t.returns, returnErrs{pos: n.Pos(), errs: errs})

			break
		}

		errs = exclude(errs, t.excludedAt(n.Pos()))
		if len(errs) > 0 {
			t.returns = append(t.returns, returnErrs{pos: n.Pos(), errs: dedupe(errs)})
		}
	case *ast.CallExpr:
		if t.handler {
			t.addCall(n)
		}
	default:
	}

	return true
}

// resultsErrs – ошибки выражений оператора return.
func (t *taint) resultsErrs(n *ast.ReturnStmt) []string {
	var errs []string

	for _, res := range n.Results {
		if isErrorType(t.r.pass.TypesInfo.TypeOf(res)) {
			errs = append(errs, t.exprErrs(res)...)
		}
	}

	return errs
}

// walk – обходит тело функции.
func (t *taint) walk(body *ast.BlockStmt) {
	ast.Inspect(body, t.visit)
}

// addGuard – запоминает ветку, открытую по ошибке.
func (t *taint) addGuard(body *ast.BlockStmt, errs []string, excluded []string) {
	if len(errs) > 0 || len(excluded) > 0 {
		t.guards = append(t.guards, guard{body: body, errs: dedupe(errs), excluded: dedupe(excluded)})
	}
}

// condErrs – уточняет ошибки ветки по её условию: `errors.Is(err, X)` оставляет только X,
// `!errors.Is(err, X)` исключает X. Возвращает ошибки ветки и исключённые.
func (t *taint) condErrs(cond ast.Expr, errs []string) (kept []string, excluded []string) {
	positive, negative := t.condChecks(cond)

	if len(positive) > 0 {
		return intersect(errs, positive), nil
	}

	return exclude(errs, negative), negative
}

// condChecks – доменные ошибки в проверках условия: положительные и отрицательные.
func (t *taint) condChecks(cond ast.Expr) (positive []string, negative []string) {
	ast.Inspect(cond, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.UnaryExpr:
			if n.Op == token.NOT {
				if id, isCheck := t.isCheck(n.X); isCheck {
					negative = append(negative, id)

					return false
				}
			}
		case *ast.CallExpr:
			if id, isCheck := t.isCheck(n); isCheck {
				positive = append(positive, id)

				return false
			}
		default:
		}

		return true
	})

	return positive, negative
}

// isCheck – условие `errors.Is(err, X)` или `err == X` возвращает доменную ошибку X.
func (t *taint) isCheck(node ast.Node) (string, bool) {
	switch n := node.(type) {
	case *ast.CallExpr:
		if len(n.Args) != errorsIsArgs {
			return "", false
		}

		if obj := t.callee(n); obj == nil || obj.Name() != "Is" {
			return "", false
		}

		return t.r.sentinel(sentinelArg(n.Args[1]))
	case *ast.BinaryExpr:
		if n.Op == token.EQL {
			if id, isSentinel := t.r.sentinel(sentinelArg(n.Y)); isSentinel {
				return id, true
			}

			return t.r.sentinel(sentinelArg(n.X))
		}
	default:
	}

	return "", false
}

// sentinelArg – ident доменной ошибки в выражении (domain.ErrNotFound).
func sentinelArg(expr ast.Expr) *ast.Ident {
	if sel, isSelector := expr.(*ast.SelectorExpr); isSelector {
		return sel.Sel
	}

	ident, isIdent := expr.(*ast.Ident)
	if isIdent {
		return ident
	}

	return nil
}

// excludedAt – ошибки, исключённые условиями веток, в которых стоит позиция.
func (t *taint) excludedAt(pos token.Pos) []string {
	var excluded []string

	for _, g := range t.guards {
		if g.body.Pos() <= pos && pos <= g.body.End() {
			excluded = append(excluded, g.excluded...)
		}
	}

	return excluded
}

// tagErrs – ошибки, по которым открыт switch: выражение или переменные из условий case.
func (t *taint) tagErrs(n *ast.SwitchStmt) []string {
	if n.Tag != nil {
		return t.exprErrs(n.Tag)
	}

	var errs []string
	for _, stmt := range n.Body.List {
		clause, isCase := stmt.(*ast.CaseClause)
		if !isCase {
			continue
		}

		for _, expr := range clause.List {
			errs = append(errs, t.exprErrs(expr)...)
		}
	}

	return errs
}

// assign – переносит ошибки из правой части присваивания в переменные левой.
func (t *taint) assign(n *ast.AssignStmt) {
	rhs := make([][]string, len(n.Rhs))
	for i, expr := range n.Rhs {
		rhs[i] = t.exprErrs(expr)
	}

	for i, lhs := range n.Lhs {
		obj, isVar := assignedVar(t.r.pass, lhs)
		if !isVar {
			continue
		}

		var errs []string
		if len(n.Rhs) == 1 {
			errs = rhs[0]
		} else if i < len(rhs) {
			errs = rhs[i]
		}

		if len(errs) > 0 {
			t.vars[obj] = errs
		} else {
			delete(t.vars, obj)
		}
	}
}

// exprErrs – ошибки выражения: доменные ошибки напрямую, из испорченных переменных и из вызовов.
func (t *taint) exprErrs(node ast.Node) []string {
	if node == nil { // switch без выражения
		return nil
	}

	var errs []string

	ast.Inspect(node, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.Ident:
			if id, isSentinel := t.r.sentinel(n); isSentinel {
				errs = append(errs, id)
			} else if obj, isVar := t.r.pass.TypesInfo.Uses[n].(*types.Var); isVar {
				errs = append(errs, t.vars[obj]...)
			}
		case *ast.CallExpr:
			errs = append(errs, t.callErrs(n)...)
		default:
		}

		return true
	})

	return errs
}

// callErrs – ошибки результата вызова типа error.
func (t *taint) callErrs(n *ast.CallExpr) []string {
	if !isErrorType(t.r.pass.TypesInfo.TypeOf(n)) {
		return nil
	}

	if isWrapFunc(t.calleeName(n)) {
		var errs []string
		for _, arg := range n.Args {
			errs = append(errs, t.exprErrs(arg)...)
		}

		return errs
	}

	return t.r.lookup(t.calleeKey(n))
}

// calleeKey – ключ вызываемой функции.
func (t *taint) calleeKey(n *ast.CallExpr) string {
	if obj := t.callee(n); obj != nil {
		return funcKey(obj)
	}

	return ""
}

// calleeName – полное имя вызываемой функции: errors.Is, service/diagram.Service.Delete.
func (t *taint) calleeName(n *ast.CallExpr) string {
	obj := t.callee(n)
	if obj == nil {
		return ""
	}

	if pkg := obj.Pkg(); pkg != nil {
		return pkg.Path() + "." + obj.Name()
	}

	return obj.Name()
}

// callee – вызываемая функция или метод, nil – не функция (builtin, приведение типа).
func (t *taint) callee(n *ast.CallExpr) *types.Func {
	switch fun := n.Fun.(type) {
	case *ast.Ident:
		obj, isFunc := t.r.pass.TypesInfo.Uses[fun].(*types.Func)
		if isFunc {
			return obj
		}

		return nil
	case *ast.SelectorExpr:
		if sel := t.r.pass.TypesInfo.Selections[fun]; sel != nil {
			if fn, isFunc := sel.Obj().(*types.Func); isFunc {
				return fn
			}

			return nil
		}

		obj, isFunc := t.r.pass.TypesInfo.Uses[fun.Sel].(*types.Func)
		if isFunc {
			return obj
		}

		return nil
	default:
		return nil
	}
}

// addCall – запоминает вызов сервиса или функцию своего пакета для обхода.
func (t *taint) addCall(n *ast.CallExpr) {
	obj := t.callee(n)
	if obj == nil {
		return
	}

	if _, own := t.r.bodies[obj]; own {
		// Функция своего пакета нужна, если возвращает ошибку или получает её аргументом (h.code(err)).
		if isErrorType(t.r.pass.TypesInfo.TypeOf(n)) || t.taintedArgs(n) {
			t.helpers = append(t.helpers, obj)
		}

		return
	}

	if !isErrorType(t.r.pass.TypesInfo.TypeOf(n)) {
		return
	}

	if errs := t.r.lookup(funcKey(obj)); len(errs) > 0 {
		name := t.calleeName(n)
		if sel, isSelector := n.Fun.(*ast.SelectorExpr); isSelector {
			name = types.ExprString(sel) // h.diagramService.Info
		}

		t.record = append(t.record, serviceCall{pos: n, name: name, errs: errs})
	}
}

// taintedArgs – есть ли среди аргументов вызова переменная с ошибкой.
func (t *taint) taintedArgs(n *ast.CallExpr) bool {
	for _, arg := range n.Args {
		if len(t.exprErrs(arg)) > 0 {
			return true
		}
	}

	return false
}

// answered – handler отвечает на ошибку: return возвращает её или стоит внутри открытой по ней ветки.
func (t *taint) answered(id string) bool {
	for _, ret := range t.returns {
		if slices.Contains(ret.errs, id) {
			return true
		}
	}

	for _, g := range t.guards {
		if !slices.Contains(g.errs, id) {
			continue
		}

		for _, ret := range t.returns {
			if g.body.Pos() <= ret.pos && ret.pos <= g.body.End() && (len(ret.errs) == 0 || overlaps(g.errs, ret.errs)) {
				return true
			}
		}
	}

	return false
}

// isErrorType – тип является error или кортежем, последний элемент которого error.
func isErrorType(typ types.Type) bool {
	switch t := typ.(type) {
	case nil:
		return false
	case *types.Tuple:
		return t.Len() > 0 && isErrorType(t.At(t.Len()-1).Type())
	default:
		return types.Implements(typ, errorInterface())
	}
}

// sentinel – идентификатор доменной ошибки по ident (ErrDiagramNotFound), см. errorID.
func (r *registry) sentinel(ident *ast.Ident) (string, bool) {
	obj, isVar := r.pass.TypesInfo.Uses[ident].(*types.Var)
	if !isVar || !strings.HasPrefix(obj.Name(), "Err") || obj.Pkg() == nil || !r.cfg.pkgs.MatchString(obj.Pkg().Path()) {
		return "", false
	}

	if !types.Implements(obj.Type(), errorInterface()) {
		return "", false
	}

	return errorID(obj), true
}

// isWrapFunc – функция возвращает ошибку из своих аргументов.
func isWrapFunc(name string) bool {
	return name == "errors.Join" || name == "fmt.Errorf"
}
