# skein

Проверяет SQL-миграции goose на операции, небезопасные для production, и на имена не по конвенции проекта.

Запускается в `make lint`: `go run ./tools/analysis/skein/cmd/skein ./migrations`

## Параметры

Единственный аргумент — каталоги с миграциями, через пробел; без аргументов — `./migrations`. Каталоги читаются без рекурсии, только `*.sql`. Флагов нет.

## Правила

### `naming`

Имена не по конвенции проекта:

- имя файла не вида `NNNNN_snake_case.sql`, либо номер версии уже занят другой миграцией (`00003_...sql` дважды);
- таблица, колонка или индекс не в `snake_case`;
- имя простого индекса (по колонкам, без `WHERE`, выражений и `USING`) не равно `<table>__<col1>__col2>__idx`, для уникального — `...__uidx`.

```sql
-- [naming] индекс "idx_diagram_embeds_diagram_id": ожидается "diagram_embeds__diagram_id__idx"
CREATE INDEX idx_diagram_embeds_diagram_id ON "diagram_embeds" ("diagram_id");
```

### `index-concurrent`

```sql
-- [index-concurrent] CREATE INDEX без CONCURRENTLY блокирует запись в таблицу "diagram_comments"
CREATE INDEX "diagram_comments__diagram_id__idx" ON "diagram_comments" ("diagram_id");

-- [index-concurrent] CREATE INDEX CONCURRENTLY не работает внутри транзакции: добавьте «-- +goose NO TRANSACTION»
CREATE INDEX CONCURRENTLY "i" ON "t" ("a");
```

Не срабатывает для `CREATE INDEX` без `CONCURRENTLY`, если таблица создана раньше в той же секции.

### `drop-column`

Только в секции `-- +goose up`; в `down` это штатный откат.

```sql
-- [drop-column] DROP COLUMN legacy_id безвозвратно удаляет данные
ALTER TABLE "users" DROP COLUMN "legacy_id";
```

`DROP CONSTRAINT`, `DROP DEFAULT`, `DROP NOT NULL` и прочие `DROP`, не удаляющие колонку, не считаются.

### `column-default`

`ADD COLUMN` в секции up без `DEFAULT` — на большой таблице это блокирует запись:

```sql
-- [column-default] ADD COLUMN "last_login_at" без DEFAULT
ALTER TABLE "users" ADD COLUMN "last_login_at" TIMESTAMPTZ;
```

## Как игнорировать

Комментарий отдельной строкой перед оператором; относится к первому оператору после него. Правила перечисляются через запятую:

```sql
-- skein:ignore drop-column
ALTER TABLE "users" DROP COLUMN "legacy_id";

-- skein:ignore naming
CREATE INDEX IF NOT EXISTS "idx_x" ON "x" ("y") WHERE "is_active" = true;

-- skein:ignore drop-column, column-default
ALTER TABLE "users" DROP COLUMN "old", ADD COLUMN "replaced_by" TEXT;
```

Директива должна стоять отдельной строкой. В конец строки оператора — ошибка:

```sql
ALTER TABLE "users" DROP COLUMN "a"; -- skein:ignore drop-column -- ошибка: должна стоять отдельной строкой
```

Также ошибками являются неизвестное правило, пустой список правил и директива, после которой в файле нет ни одного оператора.

Директивой отключаются только `index-concurrent`, `drop-column`, `column-default` и `naming` для операторов. Имя файла и повтор номера версии отключить нельзя — исправьте имя файла.
