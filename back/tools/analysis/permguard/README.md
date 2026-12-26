# permguard

Не даёт handler-методу обратиться к сервису с чужим `DiagramId`/`UserId` раньше проверки прав. Защищает от IDOR: без него endpoint по id объекта отдаёт или меняет данные чужой диаграммы.

Запускается в `make lint`:

```bash
go run ./tools/analysis/permguard/cmd/permguard -allow=UserActivate,UserAvatarGet,EmbedData,EmbedImageGet,HealthLive,HealthReady ./...
```

## Что ловит

```go
// DiagramGet возвращает диаграмму.
func (h *Handler) DiagramGet(ctx context.Context, params oas.DiagramGetParams) (oas.DiagramGetRes, error) {
	d, err := h.diagramService.Get(ctx, params.DiagramID)
	if err != nil { // permguard: DiagramGet takes DiagramId and calls a service before a permission check: check permissions first or mark the method with //permguard:allow
		return nil, err
	}

	return h.toRes(d), nil
}
```

Как исправить — сначала проверка прав:

```go
func (h *Handler) DiagramGet(ctx context.Context, params oas.DiagramGetParams) (oas.DiagramGetRes, error) {
	if err := h.permissionService.Check(ctx, params.DiagramID); err != nil { // поле или метод matчит -check
		return nil, err
	}

	d, err := h.diagramService.Get(ctx, params.DiagramID) // ок: проверка уже была

	return h.toRes(d), nil
}
```

## Когда срабатывает

Метод проверяется, если выполнены все условия:

- это метод с именем из интерфейса с суффиксом `Handler` (своего или импортируемого пакета, например `oas.DiagramHandler`);
- в теле есть обращение к полю из `-ids` через переменную с маленькой буквы (`params.DiagramId`); селектор пакета (`oas.DiagramId`) не считается;
- есть вызов `h.<поле с суффиксом Service>.<метод>(...)`;
- до первого такого вызова (по позиции в исходнике) нет вызова, у которого имя поля или метода матчит regexp `-check`.

Проверка и вызов сравниваются по позиции в тексте, а не по порядку выполнения.

## Параметры

| Флаг              | По умолчанию       | Значение                                                                                               |
| ----------------- | ------------------ | ------------------------------------------------------------------------------------------------------ |
| `-ids`            | `DiagramId,UserId` | Имена полей через запятую, которые помечают метод как работающий с чужим объектом.                     |
| `-check`          | `(?i)permission`   | Regexp имени проверки прав: поля-сервиса (`h.permissionService.X`) или метода (`h.a.CheckPermission`). |
| `-service-suffix` | `Service`          | Суффикс полей получателя, вызовы которых требуют проверки прав.                                        |
| `-allow`          | —                  | Имена handler-методов через запятую, которым проверка не нужна.                                        |

## Как игнорировать

Публичные endpoint'ы (доступ по токену, без авторизации по id пользователя) исключаются одним из двух способов:

- директива в doc-комментарии метода, строкой с начала:

    ```go
    // EmbedData отдаёт данные встраивания.
    //permguard:allow embed доступен публично по токену.
    func (h *Handler) EmbedData(ctx context.Context, params oas.EmbedDataParams) (oas.EmbedDataRes, error) {
    ```

    Строка должна начинаться с `//permguard:allow`; упоминание внутри текста комментария
    (`// see permguard:allow`) не считается.

- флаг `-allow=Method1,Method2` в `make lint` — для методов всех handler'ов сразу.
