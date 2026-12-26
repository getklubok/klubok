package errcover

import (
	"go/ast"
	"go/types"

	"golang.org/x/tools/go/analysis"
)

// uncovered – вызовы сервисов с доменными ошибками, на которые handler-метод отвечает 500.
//
// Нарушение: сервис может вернуть ошибку, внутри открытой по ней ветки (`if err != nil`,
// `switch`) есть return, а сама ошибка нигде не проверена – ни в теле метода, ни в функциях
// своего пакета, которые он вызывает (errors.Is, errors.As, подстановка в сообщение ответа).
// Ошибка, которую handler просто глотает, нарушением не считается.
func uncovered(r *registry, fn *ast.FuncDecl) []serviceCall {
	if fn.Body == nil {
		return nil
	}

	t := &taint{
		r:       r,
		handler: true,
		vars:    make(map[*types.Var][]string),
		checked: make(map[string]struct{}),
	}

	t.walk(fn.Body)

	for i := 0; i < len(t.helpers); i++ { // helpers растёт по ходу обхода
		if body := r.bodies[t.helpers[i]].Body; body != nil {
			t.walk(body)
		}
	}

	var calls []serviceCall
	for _, call := range t.record {
		call.errs = filter(call.errs, func(id string) bool {
			_, checked := t.checked[id]

			return !checked && t.answered(id)
		})

		if len(call.errs) > 0 {
			calls = append(calls, call)
		}
	}

	return calls
}

// assignedVar – переменная в левой части присваивания; _ не считается.
func assignedVar(pass *analysis.Pass, lhs ast.Expr) (*types.Var, bool) {
	ident, isIdent := lhs.(*ast.Ident)
	if !isIdent || ident.Name == "_" {
		return nil, false
	}

	info := pass.TypesInfo
	if used, isVar := info.Uses[ident].(*types.Var); isVar {
		return used, true
	}

	defined, isVar := info.Defs[ident].(*types.Var)

	return defined, isVar
}
