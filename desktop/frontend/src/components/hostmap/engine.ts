import { geoInterpolate } from "d3-geo";

import { type Colors, colors, draw } from "./draw";
import { type Labelled, labelTop, visibleLabels } from "./labels";
import {
    clamp,
    degrees,
    flat,
    type LonLat,
    mix,
    pan,
    project,
    radians,
    type Size,
    unflat,
    type View,
    visible,
    zoom,
} from "./projection";

/** Radians per second the globe turns by itself. */
const TURN = radians(4);
const MOVE_MS = 700;
/** How often the names are chosen anew while the map moves. */
const LABEL_MS = 250;

/** Where on the canvas something is already, from its middle. */
export interface Taken {
    left: number;
    right: number;
    top: number;
    bottom: number;
}

/** A marker the engine keeps at its place. */
export interface Marker {
    at: LonLat;
    element: HTMLElement;
    /** Its name, which is shown where it has room. */
    label: HTMLElement;
    size: number;
    hosts: number;
}

/**
 * MapEngine draws the map and moves the markers with it, outside React:
 * nothing renders while the picture moves, and nothing runs while it is
 * still. onScale is told when the scale changed, since the markers depend
 * on it.
 */
export class MapEngine {
    view: View = { lon: 0, lat: 0, scale: 1, globe: 0 };
    size: Size = { width: 0, height: 0 };
    /** The globe turns by itself until something else moves it. */
    private turning = false;
    private move: { from: View; to: View; ms: number; start?: number } | null = null;
    private frame = 0;
    private last = 0;
    private labelling = 0;
    /** The width of the names, measured once. */
    private readonly widths = new WeakMap<HTMLElement, { text: string; width: number }>();
    private readonly markers = new Set<Marker>();
    private readonly colors: Colors = colors();
    private readonly ctx: CanvasRenderingContext2D | null;

    constructor(
        private readonly canvas: HTMLCanvasElement,
        private readonly still: boolean,
        private readonly onScale: (scale: number) => void,
        /** Draws names on the land, where no marker or its name is. */
        private readonly drawNames?: (ctx: CanvasRenderingContext2D, view: View, size: Size, colors: Colors, taken: Taken[]) => void,
        /** By how much the page around the map is magnified. */
        private readonly magnified = 1,
    ) {
        this.ctx = canvas.getContext("2d");
        document.addEventListener("visibilitychange", this.wake);
    }

    destroy() {
        cancelAnimationFrame(this.frame);
        window.clearTimeout(this.labelling);
        document.removeEventListener("visibilitychange", this.wake);
    }

    resize(size: Size) {
        this.size = size;
        const dpr = Math.min(window.devicePixelRatio || 1, 2) * this.magnified;
        this.canvas.width = Math.round(size.width * dpr);
        this.canvas.height = Math.round(size.height * dpr);
        this.ctx?.setTransform(dpr, 0, 0, dpr, 0, 0);
        this.render();
    }

    /** add keeps a marker at its place until the returned function runs. */
    add(marker: Marker): () => void {
        this.markers.add(marker);
        // The names of the cities make room for it.
        this.render();
        this.labelSoon(0);
        return () => {
            this.markers.delete(marker);
            this.labelSoon(0);
        };
    }

    /** show jumps to a view, flyTo moves there. */
    show(view: View) {
        this.move = null;
        this.set(view);
    }

    flyTo(to: View, ms = MOVE_MS) {
        this.turning = false;
        if (this.still) return this.show(to);
        this.move = { from: this.view, to, ms };
        this.wake();
    }

    turn() {
        this.turning = !this.still;
        this.wake();
    }

    /** hold stops what moves by itself: someone is at the map. */
    hold() {
        this.turning = false;
        this.move = null;
    }

    pan(dx: number, dy: number) {
        this.hold();
        this.set(pan(this.view, dx, dy, this.size));
    }

    /** zoom keeps (x, y), from the middle, where it is. */
    zoom(factor: number, x = 0, y = 0) {
        this.hold();
        this.set(zoom(this.view, factor, x, y, this.size));
    }

    get moving(): boolean {
        return this.turning || this.move !== null;
    }

    private set(view: View) {
        const scaled = view.scale !== this.view.scale;
        this.view = view;
        if (scaled) this.onScale(view.scale);
        this.render();
    }

    private render() {
        if (this.size.width === 0) return;
        for (const m of this.markers) this.place(m);
        if (this.ctx) {
            draw(this.ctx, this.view, this.size, this.colors);
            this.drawNames?.(this.ctx, this.view, this.size, this.colors, this.taken());
        }
        this.labelSoon(LABEL_MS);
    }

    /** Where markers and their names are or may be, which the names of cities leave free. */
    private taken() {
        return [...this.markers].filter((m) => !m.element.hidden).map(({ at, label, size }) => {
            const { x, y } = project(this.view, at);
            const half = Math.max(size, this.measure(label)) / 2;
            return { left: x - half, right: x + half, top: y + labelTop(size, "above"), bottom: y - labelTop(size, "above") };
        });
    }

    /** The width of a name, which changes with its text only. */
    private measure(label: HTMLElement): number {
        const text = label.textContent;
        const known = this.widths.get(label);
        if (known?.text === text) return known.width;
        const width = label.offsetWidth;
        this.widths.set(label, { text, width });
        return width;
    }

    private labelSoon(ms: number) {
        this.labelling ||= window.setTimeout(() => {
            this.labelling = 0;
            this.label();
        }, ms);
    }

    private label() {
        const inSight: (Labelled & { label: HTMLElement })[] = [];
        for (const { at, element, label, size, hosts } of this.markers) {
            if (element.hidden) continue;
            const { x, y } = project(this.view, at);
            inSight.push({ x, y, size, hosts, width: this.measure(label), label, shown: label.style.opacity === "1" });
        }
        const visible = visibleLabels(inSight);
        for (const m of inSight) {
            const side = visible.get(m);
            if (side) m.label.style.top = `${labelTop(m.size, side)}px`;
            if (m.shown !== !!side) m.label.style.opacity = m.shown ? "" : "1";
        }
    }

    /** place puts a marker where its place is. One that is out of sight is
     *  hidden, which takes it out of the tab order too. */
    private place({ at, element }: Marker) {
        const { x, y, front } = project(this.view, at);
        const seen =
            visible(this.view, front) && Math.abs(x) < this.size.width / 2 && Math.abs(y) < this.size.height / 2;
        if (element.hidden === seen) element.hidden = !seen;
        if (seen) {
            element.style.transform = `translate(${(this.size.width / 2 + x).toFixed(1)}px, ${(this.size.height / 2 + y).toFixed(1)}px)`;
        }
    }

    /** wake runs frames while something moves and the page is seen. */
    private readonly wake = () => {
        cancelAnimationFrame(this.frame);
        this.last = 0;
        if (this.moving && !document.hidden) this.frame = requestAnimationFrame(this.tick);
    };

    private readonly tick = (now: number) => {
        const elapsed = this.last === 0 ? 0 : now - this.last;
        this.last = now;
        if (this.move) {
            const { from, to, ms } = this.move;
            const start = (this.move.start ??= now);
            const t = clamp((now - start) / ms, 0, 1);
            if (t === 1) this.move = null;
            this.set(t === 1 ? to : between(from, to, ease(t)));
        } else if (this.turning) {
            this.set({ ...this.view, lon: this.view.lon - (TURN * elapsed) / 1000 });
        }
        if (this.moving) this.frame = requestAnimationFrame(this.tick);
    };
}

const ease = (t: number) => (t < 0.5 ? 4 * t ** 3 : 1 - (2 - 2 * t) ** 3 / 2);

/** between is a view on the way from one to another: along the flat map,
 *  or the shortest way round the globe. */
function between(from: View, to: View, t: number): View {
    const scale = from.scale * (to.scale / from.scale) ** t;
    const globe = mix(from.globe, to.globe, t);
    if (from.globe === 0 && to.globe === 0) {
        const [a, b] = [flat(from.lon, from.lat), flat(to.lon, to.lat)];
        const [lon, lat] = unflat(mix(a[0], b[0], t), mix(a[1], b[1], t));
        return { lon, lat, scale, globe };
    }
    const [lon, lat] = geoInterpolate(
        [degrees(from.lon), degrees(from.lat)],
        [degrees(to.lon), degrees(to.lat)],
    )(t);
    return { lon: radians(lon), lat: radians(lat), scale, globe };
}
