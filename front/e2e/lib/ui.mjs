// Хелперы модальных окон UI-стенда: список диаграмм и открытые из него окна
// (доступ, встраивание). См. front/e2e/README.md.
export const LIST_TITLE = 'Список диаграмм';

// modal сужает поиск до окна с данным заголовком: список диаграмм и открытое из
// него окно лежат в DOM одновременно, у обоих есть .btn-close и «Создать».
export function modal(page, titleText) {
    return page.locator('.modal', { hasText: titleText });
}

// openDiagramList открывает «Мои диаграммы» и ждёт строку диаграммы. Уже
// открытый список (после переименования, удаления) не открывается заново.
// Название сравнивается целиком: после импорта в списке есть ещё
// «<название> (imported …)»; contains: true ищет по подстроке.
export async function openDiagramList(page, title, { contains = false } = {}) {
    if ((await modal(page, LIST_TITLE).count()) === 0) {
        await page.locator('.tools button', { hasText: 'Мои диаграммы' }).click();
    }

    const escaped = title.replace(/[.*+?^${}()|[\]\\]/gu, '\\$&');
    const pattern = contains ? escaped : `^${escaped}$`;
    const row = page
        .locator('.diagram-row')
        .filter({ has: page.locator('.diagram-title', { hasText: new RegExp(pattern, 'u') }) });
    await row.waitFor({ message: `в списке диаграмм есть «${title}»` });

    return row;
}

// closeModal закрывает окно по крестику и ждёт, пока оно исчезло.
export async function closeModal(page, titleText) {
    await modal(page, titleText).locator('.modal-header .btn-close').click();
    await modal(page, titleText).waitFor({ state: 'detached', message: `окно «${titleText}» закрылось` });
}
