package txrollback

import (
	"go/ast"
	"go/types"
	"reflect"
	"strings"

	"golang.org/x/tools/go/analysis"
)

// isBeginMethod сообщает, что метод открывает транзакцию.
func isBeginMethod(name string) bool {
	return name == "Begin" || name == "BeginTx"
}

// isFinishMethod сообщает, что метод закрывает транзакцию.
func isFinishMethod(name string) bool {
	return name == "Commit" || name == "Rollback"
}

// Analyzer проверяет, что после Begin транзакция закрывается (Rollback или Commit)
// на каждом пути выхода из функции, включая неявный return в конце.
//
// Сразу после Begin транзакция считается закрытой, пока tx не начнут использовать:
// ветка `if err != nil { return ... }` после Begin не считается утечкой.
func New() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name:       "txrollback",
		Doc:        "require Rollback or Commit on every exit path after Begin",
		Run:        run,
		ResultType: reflect.TypeOf(struct{}{}),
	}
}

// run – основная логика проверки.
func run(pass *analysis.Pass) (any, error) {
	for _, file := range pass.Files {
		if isGeneratedFile(file) {
			continue
		}

		ast.Inspect(file, func(node ast.Node) bool {
			var body *ast.BlockStmt

			switch fn := node.(type) {
			case *ast.FuncDecl:
				body = fn.Body
			case *ast.FuncLit:
				body = fn.Body
			default:
				return true
			}

			if body != nil {
				checkFunc(pass, body)
			}

			// Вложенные функциональные литералы проверяются отдельно.
			return true
		})
	}

	return struct{}{}, nil
}

// checkFunc находит все Begin в теле функции и проверяет пути выхода для каждой транзакции.
func checkFunc(pass *analysis.Pass, body *ast.BlockStmt) {
	for _, tx := range collectTransactions(pass, body) {
		w := &walker{pass: pass, tx: tx, closed: true}

		exits, _ := w.walkList(body.List)
		if !exits && !w.closed {
			pass.Reportf(body.Rbrace, "transaction is not finished with Rollback or Commit before function end")
		}
	}
}

// collectTransactions возвращает объекты переменных, полученных из Begin, без захода во вложенные литералы.
func collectTransactions(pass *analysis.Pass, body *ast.BlockStmt) []types.Object {
	var txs []types.Object

	ast.Inspect(body, func(node ast.Node) bool {
		if _, isLit := node.(*ast.FuncLit); isLit {
			return false
		}

		assign, isAssign := node.(*ast.AssignStmt)
		if !isAssign || !isBeginCall(assign.Rhs) {
			return true
		}

		for _, lhs := range assign.Lhs {
			ident, isIdent := lhs.(*ast.Ident)
			if !isIdent {
				continue
			}

			obj := pass.TypesInfo.ObjectOf(ident)
			if isTransaction(pass.TypesInfo.TypeOf(ident)) {
				txs = append(txs, obj)
			}
		}

		return true
	})

	return txs
}

// isBeginCall сообщает, что среди выражений есть вызов Begin или BeginTx.
func isBeginCall(exprs []ast.Expr) bool {
	for _, expr := range exprs {
		call, isCall := expr.(*ast.CallExpr)
		if !isCall {
			continue
		}

		var name string

		switch fun := call.Fun.(type) {
		case *ast.SelectorExpr:
			name = fun.Sel.Name
		case *ast.Ident:
			name = fun.Name
		default:
			continue
		}

		if isBeginMethod(name) {
			return true
		}
	}

	return false
}

// isTransaction сообщает, что тип имеет методы Commit и Rollback.
func isTransaction(typ types.Type) bool {
	return hasMethod(typ, "Commit") && hasMethod(typ, "Rollback")
}

// hasMethod ищет метод в множестве методов типа и указателя на него.
func hasMethod(typ types.Type, name string) bool {
	if typ == nil {
		return false
	}

	if types.NewMethodSet(typ).Lookup(nil, name) != nil {
		return true
	}

	return types.NewMethodSet(types.NewPointer(typ)).Lookup(nil, name) != nil
}

// isGeneratedFile возвращает true, если файл помечен как сгенерированный
// стандартным маркером "// Code generated ... DO NOT EDIT.".
func isGeneratedFile(file *ast.File) bool {
	for _, group := range file.Comments {
		for _, comment := range group.List {
			if strings.Contains(comment.Text, "Code generated") {
				return true
			}
		}
	}

	return false
}
