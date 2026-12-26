package txrollback

import (
	"go/ast"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/analysis"
)

// walker обходит тело функции от начала к концу и отслеживает состояние одной транзакции.
type walker struct {
	pass *analysis.Pass
	tx   types.Object
	// closed – true, пока транзакция не открыта или уже закрыта.
	closed bool
	// deferred – Rollback отложен через defer, использования tx не открывают транзакцию заново.
	deferred bool
}

// walkList обходит последовательность операторов.
//
// exits – последовательность завершается без выхода в последующий код,
// ok – на пройденных путях не было незакрытой транзакции.
// Если последовательность не завершается, w.closed содержит состояние на её конце.
func (w *walker) walkList(list []ast.Stmt) (exits bool, ok bool) {
	ok = true

	for _, stmt := range list {
		stmtExits, stmtOK := w.walk(stmt)
		ok = ok && stmtOK

		if stmtExits {
			return true, ok
		}
	}

	return false, ok
}

// walk обходит один оператор с той же семантикой возвращаемых значений, что у walkList.
func (w *walker) walk(stmt ast.Stmt) (exits bool, ok bool) {
	switch s := stmt.(type) {
	case nil:
		return false, true
	case *ast.ReturnStmt:
		return true, w.exit(s.Results, s.Pos(), "before return")
	case *ast.BlockStmt:
		return w.walkList(s.List)
	case *ast.IfStmt:
		return w.walkIf(s)
	case *ast.LabeledStmt:
		return w.walk(s.Stmt)
	}

	return w.walkCompound(stmt)
}

// walkIf обходит ветвление: обе ветви начинаются с одного состояния.
func (w *walker) walkIf(stmt *ast.IfStmt) (exits bool, ok bool) {
	w.apply(stmt.Init)
	w.useIn(stmt.Cond)
	base := w.closed

	w.closed = base
	bodyExits, bodyOK := w.walk(stmt.Body)
	bodyClosed := w.closed

	w.closed = base
	elseExits, elseOK := w.walk(stmt.Else)
	elseClosed := w.closed

	ok = bodyOK && elseOK

	switch {
	case bodyExits && elseExits:
		return true, ok
	case bodyExits:
		w.closed = elseClosed
	case elseExits:
		w.closed = bodyClosed
	default:
		w.closed = bodyClosed && elseClosed
	}

	return false, ok
}

// walkCompound обходит циклы, switch и select: их тело может не выполниться,
// поэтому состояние после оператора не меняется, а утечки внутри тела фиксируются.
func (w *walker) walkCompound(stmt ast.Stmt) (exits bool, ok bool) {
	ok = true

	switch s := stmt.(type) {
	case *ast.ForStmt:
		w.apply(s.Init)
		w.useIn(s.Cond, s.Post)
		_, ok = w.walkList(s.Body.List)
	case *ast.RangeStmt:
		w.useIn(s.X)
		_, ok = w.walkList(s.Body.List)
	case *ast.SwitchStmt:
		w.apply(s.Init)
		w.useIn(s.Tag)
		ok = w.walkClauses(s.Body.List)
	case *ast.TypeSwitchStmt:
		w.apply(s.Assign)
		ok = w.walkClauses(s.Body.List)
	case *ast.SelectStmt:
		ok = w.walkCommClauses(s.Body.List)
	case *ast.BranchStmt:
		// После goto путь неизвестен – дальше транзакцию не отслеживаем.
		w.closed = s.Tok == token.GOTO
	default:
		w.apply(stmt)
	}

	return false, ok
}

// walkClauses обходит тела case-ветвей switch: каждая начинается с состояния до switch,
// так как выполнение может пойти по любой ветви.
func (w *walker) walkClauses(list []ast.Stmt) (ok bool) {
	ok = true
	base := w.closed

	for _, clause := range clauses[*ast.CaseClause](list) {
		w.closed = base

		_, clauseOK := w.walkList(clause.Body)
		ok = ok && clauseOK
	}

	w.closed = base

	return ok
}

// walkCommClauses обходит тела case-ветвей select: каждая начинается с состояния до select.
func (w *walker) walkCommClauses(list []ast.Stmt) (ok bool) {
	ok = true
	base := w.closed

	for _, clause := range clauses[*ast.CommClause](list) {
		w.closed = base
		w.useIn(clause.Comm)

		_, clauseOK := w.walkList(clause.Body)
		ok = ok && clauseOK
	}

	w.closed = base

	return ok
}

// exit проверяет путь выхода из функции.
func (w *walker) exit(results []ast.Expr, pos token.Pos, where string) bool {
	if w.closed || w.references(results) {
		return true
	}

	w.pass.Reportf(pos, "transaction is not finished with Rollback or Commit %s", where)

	return false
}

// apply обрабатывает простой оператор и обновляет состояние транзакции.
func (w *walker) apply(stmt ast.Stmt) {
	switch s := stmt.(type) {
	case *ast.AssignStmt:
		if w.references(s.Lhs) {
			// Новое значение tx: транзакция считается закрытой, пока её не начнут использовать.
			w.closed = true
			w.deferred = false

			return
		}

		w.useInExprs(s.Rhs)
	case *ast.DeferStmt:
		// Отложенный Rollback сработает на любом выходе из функции, в том числе внутри замыкания.
		if w.finishIn(s.Call) {
			w.closed = true
			w.deferred = true

			return
		}

		w.useIn(s.Call)
	default:
		w.useIn(stmt)
	}
}

// references сообщает, что среди выражений есть переменная транзакции
// (например, `return tx, nil` передает транзакцию наружу).
func (w *walker) references(exprs []ast.Expr) bool {
	found := false

	inspect(toNodes(exprs), func(node ast.Node) bool {
		found = found || w.isTx(node)

		return !found
	})

	return found
}

// toNodes приводит выражения к слайзу узлов, пропуская nil.
func toNodes(exprs []ast.Expr) []ast.Node {
	nodes := make([]ast.Node, 0, len(exprs))

	for _, expr := range exprs {
		if expr != nil {
			nodes = append(nodes, expr)
		}
	}

	return nodes
}

// finishIn сообщает, что в выражении вызывается Commit или Rollback.
func (w *walker) finishIn(node ast.Node) bool {
	found := false

	ast.Inspect(node, func(node ast.Node) bool {
		if call, isCall := node.(*ast.CallExpr); isCall && w.isFinishCall(call.Fun) {
			found = true
		}

		return !found
	})

	return found
}

// useIn находит использования tx: любое, кроме Commit и Rollback, снова открывает транзакцию.
func (w *walker) useIn(nodes ...ast.Node) {
	inspect(nodes, func(node ast.Node) bool {
		if sel, isSel := node.(*ast.SelectorExpr); isSel && w.isTx(sel.X) {
			w.closed = isFinishMethod(sel.Sel.Name) || w.deferred

			return false
		}

		if w.isTx(node) && !w.deferred {
			w.closed = false
		}

		// Тело замыкания выполняется отдельно и проверяется как своя функция.
		_, isLit := node.(*ast.FuncLit)

		return !isLit
	})
}

// isFinishCall сообщает, что выражение – вызов Commit или Rollback на переменной транзакции.
func (w *walker) isFinishCall(expr ast.Expr) bool {
	sel, isSel := expr.(*ast.SelectorExpr)

	return isSel && isFinishMethod(sel.Sel.Name) && w.isTx(sel.X)
}

// isTx сообщает, что узел – идентификатор переменной транзакции.
func (w *walker) isTx(node ast.Node) bool {
	ident, isIdent := node.(*ast.Ident)

	return isIdent && w.pass.TypesInfo.ObjectOf(ident) == w.tx
}

// useInExprs находит использования tx среди выражений.
func (w *walker) useInExprs(exprs []ast.Expr) {
	for _, expr := range exprs {
		w.useIn(expr)
	}
}

// clauses оставляет в списке операторов switch/select только ветви нужного типа.
func clauses[T ast.Stmt](list []ast.Stmt) []T {
	filtered := make([]T, 0, len(list))

	for _, stmt := range list {
		if clause, isClause := stmt.(T); isClause {
			filtered = append(filtered, clause)
		}
	}

	return filtered
}

// inspect обходит узлы, пропуская nil.
func inspect(nodes []ast.Node, visit func(ast.Node) bool) {
	for _, node := range nodes {
		if node != nil {
			ast.Inspect(node, visit)
		}
	}
}
