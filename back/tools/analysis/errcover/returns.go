package errcover

import (
	"go/ast"
	"go/types"

	"golang.org/x/tools/go/analysis"
)

// pkgFact – доменные ошибки, которые могут вернуть функции пакета.
//
// Функция идентифицируется по имени и сигнатуре: так метод интерфейса в handler'е
// находится по методу реализации в пакете сервиса.
type pkgFact struct {
	Funcs []funcErrs
}

// funcErrs – доменные ошибки одной функции.
type funcErrs struct {
	// Key – имя и сигнатура функции, см. funcKey.
	Key string
	// Errs – идентификаторы ошибок, см. errorID.
	Errs []string
}

func (*pkgFact) AFact() {}

// entry – вычисленные ошибки функции своего пакета.
type entry struct {
	done bool
	errs []string
}

// registry – доменные ошибки функций по имени и сигнатуре.
type registry struct {
	pass *analysis.Pass
	cfg  config

	// imported – ошибки функций импортируемых пакетов, из pkgFact.
	imported map[string][]string
	// own – свои функции по ключу.
	own map[string][]*types.Func
	// bodies – объявления функций своего пакета с телом.
	bodies map[*types.Func]*ast.FuncDecl
	// errs – вычисленные ошибки своих функций.
	errs map[*types.Func]*entry
}

func newRegistry(pass *analysis.Pass, cfg config) *registry {
	r := &registry{
		pass:     pass,
		cfg:      cfg,
		imported: make(map[string][]string),
		own:      make(map[string][]*types.Func),
		bodies:   make(map[*types.Func]*ast.FuncDecl),
		errs:     make(map[*types.Func]*entry),
	}

	r.indexImported()
	r.indexOwn()

	return r
}

// indexImported – ошибки функций импортируемых пакетов.
func (r *registry) indexImported() {
	for _, imp := range r.pass.Pkg.Imports() {
		var fact pkgFact
		if !r.pass.ImportPackageFact(imp, &fact) {
			continue
		}

		for _, fn := range fact.Funcs {
			r.imported[fn.Key] = append(r.imported[fn.Key], fn.Errs...)
		}
	}
}

// indexOwn – объявления функций своего пакета.
func (r *registry) indexOwn() {
	for _, file := range r.pass.Files {
		for _, decl := range file.Decls {
			fn, isFunc := decl.(*ast.FuncDecl)
			if !isFunc || fn.Body == nil {
				continue
			}

			obj, isFunc := r.pass.TypesInfo.Defs[fn.Name].(*types.Func)
			if !isFunc {
				continue
			}

			r.bodies[obj] = fn

			if key := funcKey(obj); key != "" {
				r.own[key] = append(r.own[key], obj)
			}
		}
	}
}

// export – публикует для импортирующих пакетов ошибки своих функций и функций импортов:
// факт доступен только по прямому импорту, поэтому передаётся всё замыкание.
func (r *registry) export() {
	var fact pkgFact

	for key, errs := range r.imported {
		fact.Funcs = append(fact.Funcs, funcErrs{Key: key, Errs: errs})
	}

	for obj := range r.bodies {
		if errs := r.errsOf(obj); len(errs) > 0 {
			fact.Funcs = append(fact.Funcs, funcErrs{Key: funcKey(obj), Errs: errs})
		}
	}

	if len(fact.Funcs) > 0 {
		r.pass.ExportPackageFact(&fact)
	}
}

// lookup – ошибки функции с ключом key: своей или из импортируемых пакетов.
func (r *registry) lookup(key string) []string {
	if key == "" {
		return nil
	}

	errs := append([]string(nil), r.imported[key]...)
	for _, obj := range r.own[key] {
		errs = append(errs, r.errsOf(obj)...)
	}

	return dedupe(errs)
}

// errsOf – ошибки функции своего пакета; рекурсия возвращает пустой набор.
func (r *registry) errsOf(obj *types.Func) []string {
	if e, ok := r.errs[obj]; ok {
		if !e.done {
			return nil
		}

		return e.errs
	}

	e := &entry{}
	r.errs[obj] = e

	if fn := r.bodies[obj]; fn != nil {
		t := &taint{r: r, vars: make(map[*types.Var][]string), checked: make(map[string]struct{})}
		t.walk(fn.Body)

		for _, ret := range t.returns {
			e.errs = append(e.errs, ret.errs...)
		}

		e.errs = dedupe(e.errs)
	}

	e.done = true

	return e.errs
}
