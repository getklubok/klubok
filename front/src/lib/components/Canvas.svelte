<script lang="ts">
    import { onMount } from 'svelte';
    import { get } from 'svelte/store';
    import { Canvas as FabricCanvas, FabricObject, ActiveSelection as FabricActiveSelection } from 'fabric/es';

    import Title from './Title.svelte';
    import Toolbar from './Toolbar.svelte';
    import StatusBar from './StatusBar.svelte';
    import Tools from './Tools.svelte';
    import Comments from './Comments.svelte';
    import DebugPanel from './DebugPanel.svelte';
    import GroupPanel from './GroupPanel.svelte';
    import ContextMenu from './ContextMenu.svelte';
    import ImageViewer from './ImageViewer.svelte';

    import { textEditorManager } from '../services/TextEditorManager';
    import { commentBadgeManager } from '../services/CommentBadgeManager';
    import { coordinatesManager } from '../services/CoordinatesManager';
    import { viewportManager } from '../services/ViewportManager';
    import { canvasManager } from '../services/CanvasManager';
    import { groupActionManager } from '../services/GroupActionManager';
    import { exporterManager } from '../services/ExporterManager';
    import { autoSaveService } from '../services/AutoSaveService';
    import { historyManager } from '../services/HistoryManager';
    import { tutorialService } from '../services/TutorialService';

    import hasPermission from '../services/hasPermission';
    import logger from '../services/logger';

    import type { DiagramInfo } from '../ApiSpec';

    import {
        drawingMode,
        selectedObject,
        shapes,
        connections,
        commentsShow,
        commentsSelectedGroup,
        cursors,
        contextMenu,
        imageUploading,
    } from '../stores';

    import { resolvedThemeStore, type ResolvedTheme } from '../stores/theme';

    interface Props {
        currentDiagramId: string;
        diagramInfo: DiagramInfo | null;
    }

    const { currentDiagramId, diagramInfo }: Props = $props();

    let canvasElement: HTMLCanvasElement;
    let canvas: FabricCanvas;

    function isEditableTarget(target: EventTarget | null): boolean {
        const el = target as HTMLElement | null;
        if (!el) return false;

        return el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' || el.tagName === 'SELECT' || el.isContentEditable;
    }

    // Изображение из drag&drop: берём только первый файл и ставим его в точку курсора.
    function handleDragOver(event: DragEvent) {
        event.preventDefault();
    }

    function handleDrop(event: DragEvent) {
        event.preventDefault();
        if (!hasPermission(diagramInfo?.permission)) return;

        const file = event.dataTransfer?.files?.[0];
        if (!file) return;

        canvasManager.uploadImage(file, canvas.getScenePoint(event));
    }

    // Фон канваса берём из CSS-переменной темы (--diagram-bg), а не дублируем палитру в JS.
    function getDiagramBackground(): string {
        const bg = getComputedStyle(document.documentElement).getPropertyValue('--diagram-bg').trim();
        return bg || '#ffffff';
    }

    // Undo/Redo: Ctrl/Cmd+Z, Ctrl/Cmd+Shift+Z, Ctrl+Y.
    function handleHistoryKey(event: KeyboardEvent): boolean {
        if (!(event.ctrlKey || event.metaKey) || event.altKey) return false;
        if (event.code !== 'KeyZ' && event.code !== 'KeyY') return false;
        if (isEditableTarget(event.target) || textEditorManager.isEditing) return false;
        if (!hasPermission(diagramInfo?.permission)) return false;

        event.preventDefault();
        if (event.code === 'KeyY' || event.shiftKey) {
            historyManager.redo();
        } else {
            historyManager.undo();
        }

        return true;
    }

    function handleDeleteKey(event: KeyboardEvent): boolean {
        if (event.key !== 'Delete' || event.repeat) return false;
        if (isEditableTarget(event.target) || textEditorManager.isEditing) return false;
        if (!hasPermission(diagramInfo?.permission)) return false;

        const selected = get(selectedObject);
        if (!selected?.object) return false;

        event.preventDefault();
        void groupActionManager.deleteObject(selected.object);

        return true;
    }

    function handleKeyDown(event: KeyboardEvent) {
        if (handleHistoryKey(event) || handleDeleteKey(event)) return;

        if (event.code !== 'Space' || event.repeat) return;
        if (!canvas.upperCanvasEl.matches(':hover') || isEditableTarget(event.target)) return;

        event.preventDefault();
        canvasManager.setTemporaryPan(true);
    }

    onMount(() => {
        logger.info('Canvas mounted');

        FabricObject.prototype.lockRotation = true;
        FabricObject.prototype.originX = 'center';
        FabricObject.prototype.originY = 'center';

        FabricActiveSelection.ownDefaults.hasControls = false;
        FabricActiveSelection.ownDefaults.hasBorders = true;

        // Инициализируем Canvas
        canvas = new FabricCanvas(canvasElement, {
            width: window.innerWidth,
            height: window.innerHeight,
            selection: true,
            stateful: true,
        });

        canvas.on('mouse:down', canvasManager.onMouseDown);
        canvas.on('mouse:down:before', canvasManager.onMouseDownBefore);
        canvas.on('mouse:move', canvasManager.onMouseMove);
        canvas.on('mouse:up', canvasManager.onMouseUp);
        canvas.on('mouse:wheel', canvasManager.onMouseWheel);
        canvas.on('mouse:dblclick', canvasManager.onDoubleClick);

        canvas.on('selection:created', canvasManager.onSelectionCreated);
        canvas.on('selection:updated', canvasManager.onSelectionUpdated);
        canvas.on('selection:cleared', canvasManager.onSelectionCleared);

        canvas.on('object:added', canvasManager.bringCursorsToFront);

        if (hasPermission(diagramInfo?.permission)) {
            canvas.on('text:editing:exited', (_opt) => textEditorManager.finishEditing());

            canvas.on('object:moving', canvasManager.onObjectMoving);
            canvas.on('object:scaling', canvasManager.onObjectScaling);
            canvas.on('object:modified', canvasManager.onObjectModified);
        }
        // Контекстное меню есть и у зрителя: состав пунктов ограничивает ContextMenu.svelte
        // (для VIEW — только комментарии и просмотр изображения).
        canvas.on('contextmenu', canvasManager.onContextMenu);

        canvasManager.init(canvas);

        // E2E-хук: сценариям нужен viewportTransform, чтобы считать экранные
        // точки от сцены; в production-сборку не попадает.
        if (import.meta.env.DEV) {
            (window as Window & { __klubokE2ECanvas?: FabricCanvas }).__klubokE2ECanvas = canvas;
        }

        coordinatesManager.setCanvas(canvas);
        viewportManager.setCanvas(canvas);
        textEditorManager.setCanvas(canvas);
        commentBadgeManager.setCanvas(canvas);
        exporterManager.setCanvas(canvas);

        // Применяем фоновый цвет сразу после создания канваса
        applyCanvasBackground();

        // Инициализируем координаты
        coordinatesManager.update();

        // Space — временное панорамирование, пока клавиша зажата.
        const handleKeyUp = (event: KeyboardEvent) => {
            if (event.code === 'Space') canvasManager.setTemporaryPan(false);
        };

        const handleWindowBlur = () => canvasManager.setTemporaryPan(false);

        window.addEventListener('keydown', handleKeyDown);
        window.addEventListener('keyup', handleKeyUp);
        window.addEventListener('blur', handleWindowBlur);

        const unsubscribeTheme = resolvedThemeStore.subscribe(applyCanvasBackground);

        // Подписки на изменения режима рисования и автосохранение
        const unsubscribeDrawingMode = drawingMode.subscribe((mode) => {
            canvasManager.setCurrentDrawingMode(mode);
        });

        // Подписки на изменения для автосохранения
        const unsubscribeShapes = shapes.subscribe(() => {
            autoSaveService.triggerAutoSave();
        });
        const unsubscribeConnections = connections.subscribe(() => {
            autoSaveService.triggerAutoSave();
        });

        // Подписываемся на изменения курсоров
        const unsubscribeCursors = cursors.subscribe((items) => {
            canvasManager.upsertCursors(items);
        });

        return () => {
            // Отменяем подписку до очистки canvas, чтобы не обращаться к устаревшему экземпляру
            unsubscribeTheme();
            unsubscribeDrawingMode();
            unsubscribeShapes();
            unsubscribeConnections();
            unsubscribeCursors();

            tutorialService.stop();

            window.removeEventListener('keydown', handleKeyDown);
            window.removeEventListener('keyup', handleKeyUp);
            window.removeEventListener('blur', handleWindowBlur);

            canvasManager.setTemporaryPan(false);

            if (import.meta.env.DEV) {
                delete (window as Window & { __klubokE2ECanvas?: FabricCanvas }).__klubokE2ECanvas;
            }

            // Очищаем canvas при размонтировании компонента
            canvas.dispose();
            canvasManager.reset();
        };
    });

    $effect(() => {
        if (diagramInfo && canvas) {
            canvasManager.setDiagramInfo(diagramInfo as DiagramInfo);
            if (hasPermission(diagramInfo.permission)) tutorialService.maybeStart();
        }
    });

    // Фон канваса и цвета объектов подстраиваются под тему. Подписка на
    // resolvedThemeStore срабатывает и при начальной инициализации (в onMount),
    // и при каждой смене темы (включая системную через prefers-color-scheme).
    // CanvasManager — класс без Svelte-реактивности, поэтому подписка здесь, в Canvas.svelte.
    function applyCanvasBackground(resolved: ResolvedTheme = get(resolvedThemeStore)) {
        if (canvas) {
            canvas.backgroundColor = getDiagramBackground();
            canvasManager.recolorAll(resolved === 'dark');
            canvas.requestRenderAll();
        }
    }

    $effect(() => {
        autoSaveService.setDiagramId(currentDiagramId);
    });
</script>

<div
    id="canvas-container"
    role="presentation"
    data-shapes={$shapes.length}
    ondragover={handleDragOver}
    ondrop={handleDrop}
>
    <canvas bind:this={canvasElement}></canvas>

    <nav class="navbar">
        <div class="container-fluid">
            <div class="me-4">
                <Title />
            </div>

            <Tools />
        </div>
    </nav>

    <div class="statusbar">
        <StatusBar />
    </div>

    <div class="toolbar">
        <Toolbar permission={diagramInfo?.permission} />
    </div>

    {#if $selectedObject !== null && $selectedObject?.name !== ''}
        <div class="group-panel">
            <GroupPanel permission={diagramInfo?.permission} diagramId={currentDiagramId} />
        </div>
    {/if}

    <DebugPanel />

    <ImageViewer />

    {#if $imageUploading > 0}
        <div class="upload-overlay" role="status" aria-live="polite">
            <div class="upload-indicator">
                <div class="spinner-border text-primary" aria-hidden="true"></div>
                <span>Загрузка изображения…</span>
            </div>
        </div>
    {/if}

    {#if $commentsShow && $commentsSelectedGroup}
        <Comments diagramId={currentDiagramId} />
    {/if}

    {#if $contextMenu.visible && $contextMenu.target}
        <ContextMenu
            x={$contextMenu.x}
            y={$contextMenu.y}
            target={$contextMenu.target}
            permission={diagramInfo?.permission}
            diagramId={currentDiagramId}
            onClose={() => contextMenu.set({ visible: false, x: 0, y: 0, target: null })}
        />
    {/if}
</div>

<style>
    #canvas-container {
        background-color: var(--diagram-bg);
        position: relative;
        width: 100vw;
        height: 100vh;
        overflow: hidden;
    }

    canvas {
        display: block;
        width: 100%;
        height: 100%;
    }

    .navbar {
        position: absolute;
        top: 0;
        left: 0;
        width: 100%;
        background: var(--surface-bg);
        box-shadow: var(--shadow);
        z-index: 1000;
    }

    .statusbar {
        position: absolute;
        padding: 0.5rem 1rem;
        top: 58px;
        left: 10px;
        background: var(--surface-bg);
        border: 1px solid var(--border-color);
        border-radius: 8px;
        box-shadow: var(--shadow);
        z-index: 999;
    }

    .toolbar {
        position: absolute;
        padding: 0.5rem;
        top: 114px;
        left: 10px;
        background: var(--surface-bg);
        border: 1px solid var(--border-color);
        border-radius: 8px;
        box-shadow: var(--shadow);
        z-index: 998;
    }

    .group-panel {
        position: absolute;
        padding: 0.5rem;
        top: 114px;
        left: 82px;
        background: var(--surface-bg);
        border: 1px solid var(--border-color);
        border-radius: 8px;
        box-shadow: var(--shadow);
        z-index: 998;
    }

    .upload-overlay {
        position: fixed;
        inset: 0;
        display: flex;
        align-items: center;
        justify-content: center;
        pointer-events: none;
        z-index: 2000;
    }

    .upload-indicator {
        display: flex;
        align-items: center;
        gap: 0.5rem;
        padding: 0.75rem 1rem;
        background: var(--surface-bg);
        border: 1px solid var(--border-color);
        border-radius: 8px;
        box-shadow: var(--shadow);
    }
</style>
