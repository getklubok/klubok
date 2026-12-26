# ifaceassert

Требует, чтобы для каждого интерфейса, объявленного в пакете, была compile-time проверка реализации:

```go
var _ InterfaceName = (*SomeType)(nil)
```

Ломает сборку, если реализация перестала соответствовать интерфейсу, и не даёт завести интерфейс «на будущее», у которого нет ни одной реализации.

Запускается в `make lint`: `go run ./tools/analysis/ifaceassert/cmd/ifaceassert ./...`

## Что ловит

```go
// internal/port/port.go
package port

type DiagramRepository interface { // ifaceassert: interface DiagramRepository must have an assertion: var _ DiagramRepository = (*T)(nil)
	Get(ctx context.Context, id string) (*Diagram, error)
}
```

Исправление — добавить assertion в любом файле того же пакета:

```go
var _ port.DiagramRepository = (*postgres.DiagramRepository)(nil) // не считается: другой пакет

var _ DiagramRepository = (*postgres.DiagramRepository)(nil) // в пакете port: считается
```

## Как считается assertion

Распознаётся объявление `var`, у которого:

- единственное имя — `_`;
- тип — простой идентификатор (`DiagramRepository`), без дженериков и селектора `pkg.Iface`;
- справа — вызов с аргументом `nil`: `(*T)(nil)`, `T(nil)`.

Проверка синтаксическая: линтер не сверяет, что тип действительно реализует интерфейс, — это делает компилятор.

## Параметры

Нет.

## Как игнорировать

Директивы нет. Пропускаются только файлы со стандартным маркером генерации в комментариях (содержат `Code generated`): в них не ищут ни интерфейсы, ни assertion.
