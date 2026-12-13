# UI-стенд (браузерные E2E-сценарии)

Документация стенда — требования, запуск, структура, написание сценариев и ограничения — живёт в общем индексе документации: [docs/5-development/4-ui-stand.md](../../docs/5-development/4-ui-stand.md).

Здесь только код: `lib/` (браузер и тестовые данные), `scenarios/` (сценарии, запускаются `make e2e-ui` из корня проекта).

## Покрытие компонентов и сторов

Отдельных unit-тестов на Svelte-компоненты почти нет — их поведение проверяется в браузере сценариями `e2e/scenarios/`:

| Сценарий          | Что покрывает                                                                                            |
| ----------------- | -------------------------------------------------------------------------------------------------------- |
| `auth-consent`    | `App` (гейты загрузки/согласия/активации), `CookieConsent`, `ActivationError`                            |
| `diagram-list`    | `DiagramListModal`, `Tools`, `StatusBar`, `PromptDialog`/`ConfirmDialog` (ввод и подтверждение), `Alert` |
| `comments`        | `Comments`, `GroupPanel` (кнопка открытия), бейджи комментариев на `Canvas`                              |
| `edit-lifecycle`  | `Canvas`, `Toolbar`, `ContextMenu`, `ConfirmDialog`, редактор текста, `StatusBar`                        |
| `embed`           | `EmbedModal`, `EmbedPage`, `ConfirmDialog` (отзыв кода)                                                  |
| `image-upload`    | `Toolbar` (загрузка и drag&drop), `Canvas`, `StatusBar`                                                  |
| `import-export`   | `DiagramListModal` (импорт), `Tools` (экспорт), `Alert`                                                  |
| `presence-cursor` | `StatusBar`, курсоры участников на `Canvas`                                                              |
| `share-access`    | `DiagramAccessModal`, `Toolbar`/`Tools` в режиме VIEW, `Alert`                                           |
| `theme`           | `Tools` (меню темы), тема на `Canvas`                                                                    |
| `undo-redo`       | `HistoryManager` через `Toolbar` и горячие клавиши                                                       |
| `viewer-readonly` | `Toolbar`, `ContextMenu`, `Canvas` в режиме VIEW                                                         |
| `realtime-echo`   | синхронизация `Canvas`/`AutoSaveService`/`WebSocketManager` между двумя сессиями                         |

Сторы покрыты unit-тестами: `src/lib/stores.test.ts` (`clearState`, `loadFeaturesOnce`) и `src/lib/stores/theme.test.ts` (`themeStore`, `resolvedThemeStore`).

Вне E2E остаются в основном вспомогательные/редкие экраны без отдельного unit-теста: `AuthModal`/`Login`/`Register`, `ActivationScreen`, `Privacy`, `HelpModal`, `ImageViewer`, `GroupPanel` (кроме кнопки комментариев), `DebugPanel`, `EmbedPage` в части ошибок загрузки.
