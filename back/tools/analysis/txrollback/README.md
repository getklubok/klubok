# txrollback

Проверяет, что транзакция после `Begin`/`BeginTx` закрывается (`Commit` или `Rollback`) на каждом пути выхода из функции, включая неявный `return` в конце тела. Защищает от «утёкших» транзакций, которые держат соединение и блокировки.

Запускается в `make lint`: `go run ./tools/analysis/txrollback/cmd/txrollback ./...`

## Что ловит

```go
func leak(ctx context.Context, pool db.Pool) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err // не нарушение: транзакцию ещё не использовали
	}
	if err := tx.Exec(ctx); err != nil {
		return err // txrollback: transaction is not finished with Rollback or Commit before return
	}

	return tx.Commit(ctx)
} // txrollback: transaction is not finished with Rollback or Commit before function end
```

Как исправить:

```go
func ok(ctx context.Context, pool db.Pool) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }() // сработает на любом выходе

	if err := tx.Exec(ctx); err != nil {
		return err
	}

	return tx.Commit(ctx)
}
```

## Что считается транзакцией

Переменная из присваивания, в правой части которого есть вызов `Begin`/`BeginTx`, а тип переменной имеет методы и `Commit`, и `Rollback`. Тип без одного из них (например, только `Rollback`) транзакцией не считается.

## Что не считается нарушением

- `return` сразу после `Begin` с ошибкой: транзакция считается закрытой, пока `tx` не использовали;
- `defer` с `Commit`/`Rollback` — закрывает все последующие выходы;
- `return tx, nil` — транзакция передаётся наружу;
- присваивание нового значения в переменную `tx` — прежняя транзакция больше не отслеживается;
- `break`/`continue` внутри циклов и `switch`;
- после `goto` дальнейший путь неизвестен, и транзакция не проверяется.

Ветки `if`, `case` в `switch`/`select` и тела циклов проверяются каждое из состояния до оператора. Замыкания проверяются как отдельные функции.

## Параметры

Нет.

## Как игнорировать

Директивы нет. Пропускаются только файлы со стандартным маркером генерации в комментариях (содержат `Code generated`).
