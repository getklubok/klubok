package permguard

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestInspectFunc(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		body    string
		wantID  string
		service bool
		checked bool
	}{
		{
			name:    "check before service",
			body:    `id := params.DiagramId; ok := h.permissionService.Has(ctx, id); h.diagramService.Delete(ctx, id)`,
			wantID:  "DiagramId",
			service: true,
			checked: true,
		},
		{
			name:    "service before check",
			body:    `id := params.DiagramId; h.diagramService.Info(ctx, id); ok := h.permissionService.Has(ctx, id)`,
			wantID:  "DiagramId",
			service: true,
			checked: false,
		},
		{
			name:    "no check",
			body:    `id := params.DiagramId; h.diagramService.Info(ctx, id)`,
			wantID:  "DiagramId",
			service: true,
			checked: false,
		},
		{
			name:    "id without service call",
			body:    `id := params.DiagramId; log.Info(id.String())`,
			wantID:  "DiagramId",
			service: false,
			checked: false,
		},
		{
			name:    "service without id",
			body:    `h.diagramService.List(ctx, claims.UserID)`,
			wantID:  "",
			service: true,
			checked: false,
		},
		{
			name:    "user id",
			body:    `id := params.UserId; h.avatarService.Get(ctx, id)`,
			wantID:  "UserId",
			service: true,
			checked: false,
		},
		{
			name:    "non-service call is ignored",
			body:    `id := params.DiagramId; zapctx.Grasp(ctx, h.log); h.sanitizer.Sanitize(id.String())`,
			wantID:  "DiagramId",
			service: false,
			checked: false,
		},
		{
			name: "check and service in nested closure",
			body: `id := params.DiagramId; func() {
				h.diagramService.Delete(ctx, id)
				_ = h.permissionService.Has
			}`,
			wantID:  "DiagramId",
			service: true,
			checked: false,
		},
		{
			name:    "check by method name on any field",
			body:    `id := params.DiagramId; h.guard.CheckPermission(ctx, id); h.diagramService.Delete(ctx, id)`,
			wantID:  "DiagramId",
			service: true,
			checked: true,
		},
		{
			name:    "package selector is ignored",
			body:    `_ = oas.DiagramId; oas.Service.Delete(ctx, id)`,
			wantID:  "",
			service: false,
			checked: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := inspectFunc(parseFunc(t, tt.body), testConfig(tt.name == "package selector is ignored"))
			require.Equal(t, tt.wantID, got.ID)
			require.Equal(t, tt.service, got.Service != nil)
			require.Equal(t, tt.checked, got.Checked)
		})
	}
}

func TestHasAllowDirective(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		doc  string
		want bool
	}{
		{name: "nil doc", doc: "", want: false},
		{name: "directive", doc: "//permguard:allow public by token.", want: true},
		{name: "directive after description", doc: "// F gets data.\n//permguard:allow public.", want: true},
		{name: "other text", doc: "//permguard:deny", want: false},
		{name: "mention in prose", doc: "// see permguard:allow", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var doc *ast.CommentGroup

			if tt.doc != "" {
				file, err := parseFile("package a\n"+tt.doc+"\nfunc f() {}", parser.ParseComments)
				require.NoError(t, err)
				fn, ok := file.Decls[0].(*ast.FuncDecl)
				require.True(t, ok)
				doc = fn.Doc
			}

			require.Equal(t, tt.want, hasAllowDirective(doc))
		})
	}
}

func FuzzInspectFunc(f *testing.F) {
	f.Add("id := params.DiagramId", "h.diagramService.Delete(ctx, id)")
	f.Add("id := params.UserId", "")
	f.Add("id := oas.DiagramId", "func() { h.permissionService.Has(); h.diagramService.Get() }")

	f.Fuzz(func(t *testing.T, head, body string) {
		file, err := parseFuncSrc(head, body)
		if err != nil {
			t.Skip()
		}

		fn, ok := file.Decls[0].(*ast.FuncDecl)
		require.True(t, ok)

		got := inspectFunc(fn, testConfig(false))
		if got.Service == nil {
			require.False(t, got.Checked)
		}
	})
}

// testConfig – конфиг по умолчанию; с withPackages идентификатор oas считается пакетом.
func testConfig(withPackages bool) config {
	cfg := config{
		ids:           map[string]struct{}{"DiagramId": {}, "UserId": {}},
		check:         regexp.MustCompile(`(?i)permission`),
		serviceSuffix: "Service",
		allow:         map[string]struct{}{},
		isPackage:     func(ast.Expr) bool { return false },
	}

	if withPackages {
		cfg.isPackage = func(expr ast.Expr) bool {
			ident, ok := expr.(*ast.Ident)

			return ok && ident.Name == "oas"
		}
	}

	return cfg
}

// parseFunc – метод с телом body.
func parseFunc(t *testing.T, body string) *ast.FuncDecl {
	t.Helper()

	file, err := parseFuncSrc("", body)
	require.NoError(t, err)

	fn, ok := file.Decls[0].(*ast.FuncDecl)
	require.True(t, ok)

	return fn
}

// parseFuncSrc – файл с методом, тело которого состоит из head и body.
func parseFuncSrc(head, body string) (*ast.File, error) {
	src := "package a\nfunc (h *H) F() {\n" + head + "\n" + body + "\n}"

	return parseFile(src, 0)
}

func parseFile(src string, mode parser.Mode) (*ast.File, error) {
	file, err := parser.ParseFile(token.NewFileSet(), "a.go", src, mode)
	if err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}

	return file, nil
}
