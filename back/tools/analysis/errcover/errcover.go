// Package errcover – линтер, который не даёт доменной ошибке сервиса дойти до handler'а
// непроверенной: такая ошибка превращается в 500.
package errcover

import (
	"fmt"
	"go/ast"
	"go/types"
	"reflect"
	"regexp"
	"strings"

	"golang.org/x/tools/go/analysis"
)

// handlerSuffix – суффикс интерфейсов (oas.DiagramHandler), методы которых считаются endpoint'ами.
const handlerSuffix = "Handler"

// Directive в doc-комментарии метода отключает проверку.
//
//	//errcover:allow 500 здесь допустим.
const Directive = "errcover:allow"

// config – параметры линтера, см. flags в New.
type config struct {
	// pkgs – regexp путей пакетов, чьи переменные Err* считаются доменными ошибками.
	pkgs *regexp.Regexp
	// allow – методы из allowlist.
	allow map[string]struct{}
}

// New создаёт analyzer.
//
// Handler-методом считается метод с именем из интерфейса *Handler (своего или импортируемого пакета).
// Нарушение: метод вызывает сервис, который может вернуть доменную ошибку (ErrDiagramNotFound),
// внутри ветки по этой ошибке есть return, а сама ошибка не проверена – она станет ответом 500.
//
// Ошибки, для которых 500 допустим, исключаются директивой "//errcover:allow" или флагом -allow.
func New() *analysis.Analyzer {
	var (
		pkgsFlag  string
		allowFlag string
	)

	analyzer := &analysis.Analyzer{
		Name:       "errcover",
		Doc:        "require handlers to check domain errors returned by services",
		ResultType: reflect.TypeOf(struct{}{}),
		FactTypes:  []analysis.Fact{(*pkgFact)(nil)},
		Run: func(pass *analysis.Pass) (any, error) {
			pkgs, err := regexp.Compile(pkgsFlag)
			if err != nil {
				return nil, fmt.Errorf("compile -pkgs: %w", err)
			}

			run(pass, config{
				pkgs:  pkgs,
				allow: toSet(allowFlag),
			})

			return struct{}{}, nil
		},
	}

	analyzer.Flags.StringVar(&pkgsFlag, "pkgs", `(^|/)domain(/|$)|(^|/)service(/|$)`,
		"regexp of import paths whose Err* variables are domain errors")
	analyzer.Flags.StringVar(&allowFlag, "allow", "",
		"comma-separated handler methods allowed to return domain errors as is")

	return analyzer
}

func run(pass *analysis.Pass, cfg config) {
	handlers := handlerMethods(pass)
	registry := newRegistry(pass, cfg)

	// Каждый пакет публикует ошибки своих функций для импортирующих пакетов.
	registry.export()

	for _, file := range pass.Files {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || fn.Name.Name == "" {
				continue
			}

			if _, isHandler := handlers[fn.Name.Name]; !isHandler {
				continue
			}

			if _, allowed := cfg.allow[fn.Name.Name]; allowed || hasDirective(fn.Doc) {
				continue
			}

			report(pass, registry, fn)
		}
	}
}

// report – сообщает о доменных ошибках, которые handler-метод не проверяет.
func report(pass *analysis.Pass, registry *registry, fn *ast.FuncDecl) {
	if fn.Body == nil {
		return
	}

	for _, call := range uncovered(registry, fn) {
		for _, id := range call.errs {
			pass.Reportf(call.pos.Pos(),
				"%s calls %s which can return %s, but the handler never checks it and answers 500 "+
					"or mark the method with //%s",
				fn.Name.Name, errorName(call.name), errorName(id), Directive)
		}
	}
}

// handlerMethods – имена методов всех интерфейсов *Handler в текущем и импортируемых пакетах.
func handlerMethods(pass *analysis.Pass) map[string]struct{} {
	handlers := make(map[string]struct{})

	packages := append([]*types.Package{pass.Pkg}, pass.Pkg.Imports()...)
	for _, pkg := range packages {
		for _, name := range pkg.Scope().Names() {
			iface, ok := handlerInterface(pkg.Scope(), name)
			if !ok {
				continue
			}

			for method := range iface.Methods() {
				handlers[method.Name()] = struct{}{}
			}
		}
	}

	return handlers
}

// handlerInterface – интерфейс *Handler с именем name в scope.
func handlerInterface(scope *types.Scope, name string) (*types.Interface, bool) {
	named, ok := scope.Lookup(name).Type().(*types.Named)
	if !ok || !strings.HasSuffix(name, handlerSuffix) {
		return nil, false
	}

	iface, ok := named.Underlying().(*types.Interface)

	return iface, ok
}

// hasDirective – есть ли Directive в doc-комментарии метода.
func hasDirective(doc *ast.CommentGroup) bool {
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

func toSet(src string) map[string]struct{} {
	set := make(map[string]struct{})

	for item := range strings.SplitSeq(src, ",") {
		if item = strings.TrimSpace(item); item != "" {
			set[item] = struct{}{}
		}
	}

	return set
}
