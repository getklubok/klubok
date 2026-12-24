# Klubok Backend

## Мутационное тестирование

Мутанты генерируются автоматически по AST Go-файлов в `./internal/...` (кроме сгенерированного кода, моков и тестовых хелперов):

```sh
make mutation                 # проверить все пакеты ./internal/...
make mutation ARGS=./internal/domain
make mutation-regenerate      # принудительно перегенерировать мутантов
```

При обычном запуске тулза сама перегенерирует мутантов для изменённых файлов и удаляет мутантов удалённых файлов. Кэш и результаты лежат в `.mutation/state.json`, отчёт — в `.mutation/report.json`. При изменении `*_test.go` или тестовых данных результаты сбрасываются и тесты перезапускаются.

Mutation score = `(killed + timeout) / (killed + timeout + survived) * 100`; мутанты, которые не скомпилировались (`invalid`), в расчёт не входят. Полезные флаги: `-force` (перезапустить все тесты), `-workers N`, `-timeout 30s`, `-verbose` (печатать каждый результат).

## RealIP

В `deploy/nginx.conf` настроено так:

```
proxy_set_header X-Real-IP $remote_addr;
proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
```

И пока нет никаких прокси или балансировщиков перед nginx, поэтому в `back/internal/application/middleware_manager.go` используется такой middleware:

```
h = chimiddleware.ClientIPFromHeader("X-Real-IP")(h)
```

Все доступные варианты можно найти [здесь](https://github.com/go-chi/chi/releases#release-v5.3.0)

## Changelog сторонних библиотек

- [chi](https://github.com/go-chi/chi/releases)
- [goose](https://github.com/pressly/goose/blob/main/CHANGELOG.md)
