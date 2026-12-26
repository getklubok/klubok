// Package permguard – линтер, который не даёт handler-методу обратиться к сервису
// с чужим DiagramId/UserId раньше проверки прав.
package permguard

import (
	"fmt"
	"go/ast"
	"go/types"
	"reflect"
	"regexp"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/ast/inspector"
)

// handlerSuffix – суффикс интерфейсов (oas.DiagramHandler), методы которых считаются endpoint'ами.
const handlerSuffix = "Handler"

// New создаёт analyzer.
//
// Handler-методом считается метод с именем из интерфейса *Handler (своего или импортируемого пакета).
// Если в теле есть обращение к полю из -ids (DiagramId, UserId) и вызов поля-сервиса,
// то до первого вызова сервиса должен быть вызов проверки прав.
//
// Публичные endpoint'ы исключаются флагом -allow или директивой "//permguard:allow" в doc-комментарии.
func New() *analysis.Analyzer {
	var (
		idsFlag           string
		checkFlag         string
		serviceSuffixFlag string
		allowFlag         string
	)

	analyzer := &analysis.Analyzer{
		Name:       "permguard",
		Doc:        "require a permission check before service calls in handlers with DiagramId/UserId",
		ResultType: reflect.TypeOf(struct{}{}),
		Run: func(pass *analysis.Pass) (any, error) {
			check, err := regexp.Compile(checkFlag)
			if err != nil {
				return nil, fmt.Errorf("compile -check: %w", err)
			}

			run(pass, config{
				ids:           toSet(idsFlag),
				check:         check,
				serviceSuffix: serviceSuffixFlag,
				allow:         toSet(allowFlag),
				isPackage:     isPackage(pass),
			})

			return struct{}{}, nil
		},
	}

	analyzer.Flags.StringVar(&idsFlag, "ids", "DiagramId,UserId",
		"comma-separated field names that mark a handler as working with a foreign object")
	analyzer.Flags.StringVar(&checkFlag, "check", "(?i)permission",
		"regexp for names of permission checks (service field or method)")
	analyzer.Flags.StringVar(&serviceSuffixFlag, "service-suffix", "Service",
		"suffix of receiver fields whose calls require a permission check")
	analyzer.Flags.StringVar(&allowFlag, "allow", "",
		"comma-separated handler methods allowed to skip the permission check")

	return analyzer
}

func run(pass *analysis.Pass, cfg config) {
	handlers := handlerMethods(pass)

	insp := inspector.New(pass.Files)
	insp.Preorder([]ast.Node{(*ast.FuncDecl)(nil)}, func(node ast.Node) {
		fn, ok := node.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || fn.Name.Name == "" {
			return
		}

		if _, isHandler := handlers[fn.Name.Name]; !isHandler {
			return
		}

		if _, allowed := cfg.allow[fn.Name.Name]; allowed || hasAllowDirective(fn.Doc) {
			return
		}

		f := inspectFunc(fn, cfg)
		if f.ID == "" || f.Service == nil || f.Checked {
			return
		}

		pass.Reportf(f.Service.Pos(),
			"%s takes %s and calls a service before a permission check: "+
				"check permissions first or mark the method with //%s",
			fn.Name.Name, f.ID, Directive)
	})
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

// isPackage – X в selector является именем пакета.
func isPackage(pass *analysis.Pass) func(ast.Expr) bool {
	return func(expr ast.Expr) bool {
		ident, ok := expr.(*ast.Ident)
		if !ok {
			return false
		}

		_, ok = pass.TypesInfo.Uses[ident].(*types.PkgName)

		return ok
	}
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
