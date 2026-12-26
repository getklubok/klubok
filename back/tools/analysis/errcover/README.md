# errcover

Не даёт доменной ошибке (`domain.ErrDiagramNotFound`) дойти от сервиса до ответа непроверенной. Без проверки handler отвечает на неё 500 вместо 404, 403 или 409.

Запускается в `make lint`: `go run ./tools/analysis/errcover/cmd/errcover ./...`

## Что ловит

```go
// Create diagram.
//
// POST /diagrams.
func (h *Diagram) DiagramCreate(ctx context.Context, req *oas.DiagramCreateRequest) (oas.DiagramCreateRes, error) {
	d, err := h.diagramService.Create(ctx, domain.DiagramInfo{Title: req.GetTitle()})
	if err != nil { // errcover: DiagramCreate calls h.diagramService.Create which can return domain.ErrLimitReached, but the handler never checks it and answers 500 or mark the method with //errcover:allow
		return &oas.DiagramCreateInternalServerError{}, nil
	}

	return diagramToRes(d), nil
}
```

Сервис может вернуть `domain.ErrLimitReached`, а handler отвечает на любую ошибку одинаково — лимит превратится в 500.

Как исправить — проверить ошибку:

```go
	d, err := h.diagramService.Create(ctx, domain.DiagramInfo{Title: req.GetTitle()})
	if err != nil {
		if errors.Is(err, domain.ErrLimitReached) {
			return &oas.DiagramCreateConflict{}, nil // ок: ошибка проверена
		}

		return &oas.DiagramCreateInternalServerError{}, nil
	}
```

## Когда срабатывает

Нарушение находится, если выполнены все условия:

- метод — handler-метод: его имя есть в интерфейсе с суффиксом `Handler` (своём или импортируемом, например `oas.DiagramHandler`);
- метод (или функция своего пакета, которую он вызывает) вызывает сервис, который может вернуть доменную ошибку;
- handler отвечает на эту ошибку: возвращает её или делает `return` внутри ветки по ней (`if err != nil`, `switch`);
- сама ошибка нигде не используется: ни в теле метода, ни в функциях своего пакета, куда она передана (`errors.Is`, `errors.As`, текст сообщения ответа).

Отдельно по каждому вызову сервиса и каждой ошибке.

### Какие ошибки считаются доменными

Переменные с именем `Err*` типа `error` из пакетов по regexp `-pkgs`: `internal/domain` и `internal/application/service/*` (`diagram.ErrShapeNotInDiagram`, `image.ErrNotFound`).

### Откуда известно, что вернёт сервис

Сервис анализируется сам: ошибка считается возможной, если функция возвращает её напрямую или через переменную, `fmt.Errorf("...: %w", err)`, `errors.Join`, либо вызов другой функции (своего пакета или импортируемого). Условие ветки учитывается: внутри `if err != nil && !errors.Is(err, domain.ErrUserNotFound) { return ... }` ошибка `ErrUserNotFound` не возвращается.

Метод интерфейса в handler'е сопоставляется с реализацией по имени и сигнатуре, поэтому сервис не обязан знать о handler'е.

## Что не считается нарушением

- ошибка просто глотается: `if err != nil { log.Warn(...) }` без `return`;
- ошибка проверена, даже если ответ не меняется;
- обычный метод с именем не из `*Handler`;
- сервис без доменных ошибок (`errors.New`, обёртки без доменных ошибок).

## Ограничения

- Ошибки-типы (`*domain.FailedPreconditionError`) не отслеживаются, только переменные `Err*`.
- Функции с type-параметрами не анализируются.
- Ошибка, унесённая в структуру или через `chan`, считается потерянной.

## Параметры

| Флаг     | По умолчанию | Значение                                                               |
| -------- | ------------ | ---------------------------------------------------------------------- |
| `-pkgs`  | см. ниже     | Regexp путей импорта пакетов, чьи переменные `Err*` – доменные ошибки. |
| `-allow` | —            | Имена handler-методов через запятую, которым проверка не нужна.        |

`-pkgs` по умолчанию: `(^|/)domain(/|$)|(^|/)service(/|$)`.

## Как игнорировать

Ошибка, для которой 500 допустим, исключается одним из двух способов:

- директива в doc-комментарии метода, строкой с начала:

    ```go
    // HealthLive проверяет живость сервиса.
    //errcover:allow 500 здесь допустим: сервис всё равно недоступен.
    func (h *Handler) HealthLive(ctx context.Context) (oas.HealthLiveRes, error) {
    ```

    Строка должна начинаться с `//errcover:allow`; упоминание внутри текста комментария не считается.

- флаг `-allow=Method1,Method2` в `make lint` — для методов всех handler'ов сразу.
