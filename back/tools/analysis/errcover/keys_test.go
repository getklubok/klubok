package errcover

import (
	"go/token"
	"go/types"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSets(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		got   []string
		want  []string
		other []string
		bool  bool
	}{
		{name: "dedupe keeps order", got: dedupe([]string{"a", "b", "a"}), want: []string{"a", "b"}},
		{name: "dedupe empty", got: dedupe(nil), want: []string{}},
		{name: "exclude removes cut", got: exclude([]string{"a", "b", "c"}, []string{"b"}), want: []string{"a", "c"}},
		{name: "exclude without cut", got: exclude([]string{"a"}, nil), want: []string{"a"}},
		{name: "intersect keeps common", got: intersect([]string{"a", "b"}, []string{"b", "c"}), want: []string{"b"}},
		{name: "intersect without common", got: intersect([]string{"a"}, []string{"b"}), want: nil},
		{name: "overlaps", other: []string{"b"}, bool: overlaps([]string{"a", "b"}, []string{"b", "c"})},
		{name: "not overlaps", bool: overlaps([]string{"a"}, []string{"b", "c"})},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, tt.want, tt.got)
			require.Equal(t, tt.bool, tt.other != nil)
		})
	}
}

func TestErrorName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		id   string
		want string
	}{
		{name: "domain error", id: "klubok/internal/domain.ErrNotFound", want: "domain.ErrNotFound"},
		{name: "service error", id: "service/diagram.ErrShapeNotInDiagram", want: "diagram.ErrShapeNotInDiagram"},
		{name: "method", id: "service/user.Service.Register", want: "user.Service.Register"},
		{name: "without path", id: "ErrLocal", want: "ErrLocal"},
		{name: "empty", id: "", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, tt.want, errorName(tt.id))
		})
	}
}

func TestFuncKey(t *testing.T) {
	t.Parallel()

	pkg := types.NewPackage("example.com/domain", "domain")
	errType := types.Universe.Lookup("error").Type()
	param := types.NewVar(token.NoPos, pkg, "id", types.Typ[types.String])

	tests := []struct {
		name string
		sig  *types.Signature
		want string
	}{
		{
			name: "plain",
			sig: types.NewSignatureType(nil, nil, nil,
				types.NewTuple(param), types.NewTuple(types.NewVar(token.NoPos, pkg, "", errType)), false),
			want: "Get((id string))((error))",
		},
		{
			name: "variadic",
			sig: types.NewSignatureType(nil, nil, nil,
				types.NewTuple(types.NewVar(token.NoPos, pkg, "ids", types.NewSlice(types.Typ[types.String]))),
				types.NewTuple(types.NewVar(token.NoPos, pkg, "", errType)), true),
			want: "Get((ids []string))((error))",
		},
		{
			name: "type parameter",
			sig: types.NewSignatureType(nil, nil, []*types.TypeParam{
				types.NewTypeParam(types.NewTypeName(token.NoPos, pkg, "T", nil), types.NewInterfaceType(nil, nil)),
			}, types.NewTuple(param), nil, false),
			want: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, tt.want, funcKey(types.NewFunc(token.NoPos, pkg, "Get", tt.sig)))
		})
	}
}

func FuzzErrorName(f *testing.F) {
	f.Add("a/b.ErrX")
	f.Add("")
	f.Add("/")

	f.Fuzz(func(t *testing.T, id string) {
		got := errorName(id)

		require.True(t, strings.HasSuffix(id, got))
		require.NotContains(t, got, "/")
		require.Equal(t, id[strings.LastIndex(id, "/")+1:], got)
	})
}
