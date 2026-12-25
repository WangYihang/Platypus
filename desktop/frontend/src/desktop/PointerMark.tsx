import { countUntil } from "@/playback/search";

import type { PointerEvent } from "./recording";

/** How long the ring of a click stays, in ms of the viewer. */
const RING = 600;
// The wheel is buttons 4 to 7, bits 8 to 64.
const CLICKS = ~0x78;

/** Where the pointer is at a time, and how old its last click is. */
export function pointerAt(events: PointerEvent[], ms: number): { x: number; y: number; down: boolean; clicked?: { x: number; y: number; ago: number } } | null {
    const count = countUntil(events, (e) => e.ms, ms);
    const now = events[count - 1];
    if (!now) return null;
    const down = (now.buttons & CLICKS) !== 0;
    for (let i = count - 1; i >= 0 && ms - events[i]!.ms <= RING * 8; i--) {
        const e = events[i]!;
        const pressed = e.buttons & ~(events[i - 1]?.buttons ?? 0) & CLICKS;
        if (pressed) return { x: now.x, y: now.y, down, clicked: { x: e.x, y: e.y, ago: ms - e.ms } };
    }
    return { x: now.x, y: now.y, down };
}

interface Props {
    events: PointerEvent[];
    ms: number;
    speed: number;
    /** How large a pixel of the desktop is, and where its first one is. */
    scale: number;
    left: number;
    top: number;
    /** Whose it is, if there are several. */
    name?: string;
}

/** PointerMark shows the pointer over the picture, which has none, and a ring at a click. */
export default function PointerMark({ events, ms, speed, scale, left, top, name }: Props) {
    const at = pointerAt(events, ms);
    if (!at) return null;
    const age = at.clicked ? at.clicked.ago / speed / RING : 1;
    return (
        <svg data-testid="pointer-mark" className="pointer-events-none absolute inset-0 size-full overflow-hidden" aria-hidden>
            {at.clicked && age < 1 && (
                <circle
                    data-testid="click-ring"
                    cx={left + at.clicked.x * scale}
                    cy={top + at.clicked.y * scale}
                    r={6 + 18 * age}
                    className="fill-none stroke-warning"
                    strokeWidth={3}
                    opacity={1 - age}
                />
            )}
            <path
                d="M0 0v16l4.2-4 2.6 6.2 2.6-1.1-2.6-6H12.6z"
                transform={`translate(${left + at.x * scale} ${top + at.y * scale})`}
                className={at.down ? "fill-warning stroke-background" : "fill-text-primary stroke-background"}
                strokeWidth={1.2}
            />
            {name && (
                <text x={left + at.x * scale + 14} y={top + at.y * scale + 24} className="fill-text-primary stroke-background text-xs font-medium [paint-order:stroke]" strokeWidth={3}>
                    {name}
                </text>
            )}
        </svg>
    );
}
