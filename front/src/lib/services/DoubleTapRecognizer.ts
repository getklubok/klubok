// Интервал и допуск сдвига — как у системного dblclick: при тапе палец немного «плывёт»,
// поэтому тап отличаем от перетаскивания по дистанции, а не по любому движению.
const DOUBLE_TAP_MS = 300;
const TAP_MOVE_TOLERANCE = 10;

type Point = { x: number; y: number };

type Press = { target: unknown; x: number; y: number };
type Tap = Press & { time: number };

function isWithinTolerance(a: Point, b: Point): boolean {
    return Math.hypot(a.x - b.x, a.y - b.y) <= TAP_MOVE_TOLERANCE;
}

/**
 * Распознаёт двойной тап на тач-устройствах. Браузер не синтезирует dblclick по канвасу
 * (fabric отменяет touchstart), поэтому жест считаем сами: два нажатия по одной цели,
 * каждое без заметного сдвига пальца и не дольше DOUBLE_TAP_MS между отпусканиями.
 * Нажатие, которое тапом не было (палец сдвинули или нажатие не отслеживалось), прерывает жест.
 */
export class DoubleTapRecognizer {
    private press: Press | null = null;
    private lastTap: Tap | null = null;

    /** Палец коснулся цели. */
    public down(target: unknown, point: Point): void {
        this.press = { target, x: point.x, y: point.y };
    }

    /** Палец сдвинулся за пределы допуска — нажатие больше не тап. */
    public move(point: Point): void {
        if (this.press && !isWithinTolerance(this.press, point)) {
            this.press = null;
        }
    }

    /** Палец отпущен. Возвращает цель, если это второй тап жеста, иначе null. */
    public up(point: Point, now: number = Date.now()): unknown {
        const press = this.press;
        this.press = null;

        if (!press || !isWithinTolerance(press, point)) {
            this.lastTap = null;
            return null;
        }

        const lastTap = this.lastTap;
        this.lastTap = { target: press.target, x: point.x, y: point.y, time: now };

        if (
            !lastTap ||
            lastTap.target !== press.target ||
            now - lastTap.time > DOUBLE_TAP_MS ||
            !isWithinTolerance(lastTap, point)
        ) {
            return null;
        }

        // Третий тап не должен складываться в новый жест со вторым
        this.lastTap = null;
        return press.target;
    }

    /** Прерывает распознавание: смена режима, размонтирование канваса. */
    public reset(): void {
        this.press = null;
        this.lastTap = null;
    }
}
