# UI-стенд (браузерные E2E-сценарии)

Документация стенда — требования, запуск, структура, написание сценариев и ограничения — живёт в общем индексе документации: [docs/5-development/4-ui-stand.md](../../docs/5-development/4-ui-stand.md).

Здесь только код: `lib/` (браузер и тестовые данные), `scenarios/` (сценарии, запускаются `make e2e-ui` из корня проекта).

## Покрытие компонентов и сторов

Есть unit-тесты компонентов и сервисов (`src/lib/**/*.test.ts`), но связку с реальным сервером, fabric-канвасом и WS они не проверяют — интеграционные флоу в браузере держат сценарии `e2e/scenarios/`:

| Сценарий          | Что покрывает                                                                                     |
| ----------------- | ------------------------------------------------------------------------------------------------- |
| `auth-consent`    | `App` (гейты загрузки/согласия/активации), `CookieConsent`, `ActivationError`                     |
| `auth-ui`         | `AuthModal`, `Login`, `Register`, `Privacy`, `ActivationScreen`, ссылка активации и cookie-сессии |
| `diagram-list`    | `DiagramListModal`, `Tools`, `StatusBar`, `PromptDialog`/`ConfirmDialog` (ввод и подтверждение)   |
| `comments`        | `Comments`, `GroupPanel` (кнопка открытия), бейджи комментариев на `Canvas`                       |
| `edit-lifecycle`  | `Canvas`, `Toolbar`, `ContextMenu`, `ConfirmDialog`, редактор текста, `StatusBar`                 |
| `embed`           | `EmbedModal`, `EmbedPage`, `ConfirmDialog` (отзыв кода)                                           |
| `embed-error`     | `HelpModal` в embed (panAlways), `EmbedPage` при сетевой ошибке загрузки                          |
| `group-actions`   | `GroupPanel` (выравнивание/слои/клон/удаление), `ImageViewer`, `HelpModal`, `DebugPanel`          |
| `image-upload`    | `Toolbar` (загрузка и drag&drop), `Canvas`, `StatusBar`                                           |
| `import-export`   | `DiagramListModal` (импорт), `Tools` (экспорт), `Alert`                                           |
| `multi-selection` | `Canvas` (мультивыделение Shift+ЛКМ: toggle, исключение связей, drag, запрет зрителю)             |
| `presence-cursor` | `StatusBar`, курсоры участников на `Canvas`                                                       |
| `share-access`    | `DiagramAccessModal`, `Toolbar` в режиме VIEW (выданного через UI), `Alert`                       |
| `theme`           | `Tools` (меню темы), тема на `Canvas`                                                             |
| `undo-redo`       | `HistoryManager` через `Toolbar` и горячие клавиши                                                |
| `viewer-readonly` | `Toolbar`, `ContextMenu`, `Canvas` в режиме VIEW                                                  |
| `realtime-echo`   | синхронизация `Canvas`/`AutoSaveService`/`WebSocketManager` между двумя сессиями                  |

Сторы покрыты unit-тестами: `src/lib/stores.test.ts` (`clearState`, `loadFeaturesOnce`) и `src/lib/stores/theme.test.ts` (`themeStore`, `resolvedThemeStore`).

Unit-тесты компонентов есть у `AuthModal`, `Login`, `Register`, `Privacy`, `ActivationScreen`, `Alert`, `Canvas`, `DebugPanel`, `EmbedPage`, `GroupPanel`, `HelpModal`, `ImageViewer`, `Tools`, `UserAvatar`; они проверяют отдельные ветки (валидацию форм, закрытие, ошибки загрузки, размонтирование). В браузере сценарии держат интеграцию этих экранов с сервером, канвасом и WS, а также ветки, недостижимые в jsdom (`auth-ui`, `group-actions`, `embed-error`, `auth-consent`).
