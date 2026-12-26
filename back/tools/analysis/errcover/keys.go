package errcover

import (
	"go/types"
	"slices"
	"strings"
)

// funcKey – имя и сигнатура функции без получателя; "" – у функции есть type-параметры.
func funcKey(obj *types.Func) string {
	sig, ok := obj.Type().(*types.Signature)
	if !ok || sig.TypeParams().Len() > 0 || sig.RecvTypeParams().Len() > 0 {
		return ""
	}

	qualifier := func(pkg *types.Package) string {
		if pkg == nil {
			return ""
		}

		return pkg.Path()
	}

	return obj.Name() +
		"(" + types.TypeString(sig.Params(), qualifier) +
		")(" + types.TypeString(sig.Results(), qualifier) + ")"
}

// errorID – идентификатор доменной ошибки: путь пакета и имя.
func errorID(obj *types.Var) string {
	if pkg := obj.Pkg(); pkg != nil {
		return pkg.Path() + "." + obj.Name()
	}

	return obj.Name()
}

// errorName – имя для сообщения: domain.ErrNotFound, service/diagram.Service.Delete.
func errorName(id string) string {
	return id[strings.LastIndex(id, "/")+1:]
}

func dedupe(src []string) []string {
	dst := make([]string, 0, len(src))

	for _, item := range src {
		if !slices.Contains(dst, item) {
			dst = append(dst, item)
		}
	}

	return dst
}

// overlaps – есть ли в наборах общий элемент.
func overlaps(a, b []string) bool {
	return slices.ContainsFunc(a, func(item string) bool {
		return slices.Contains(b, item)
	})
}

// filter – элементы набора, для которых keep вернул true.
func filter(src []string, keep func(string) bool) []string {
	var dst []string

	for _, item := range src {
		if keep(item) {
			dst = append(dst, item)
		}
	}

	return dst
}

// exclude – элементы набора, которых нет в cut.
func exclude(src, cut []string) []string {
	return filter(src, func(item string) bool {
		return !slices.Contains(cut, item)
	})
}

// intersect – общие элементы двух наборов.
func intersect(a, b []string) []string {
	return filter(a, func(item string) bool {
		return slices.Contains(b, item)
	})
}
