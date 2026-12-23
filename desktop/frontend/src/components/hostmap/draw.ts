import { palette } from "@/layout/theme";
import { cssValue } from "@/lib/cssValue";

import { landRows, stepFor } from "./land";
import { clamp, mix, type Projected, projector, radians, type Size, type View } from "./projection";
import { nth } from "../../lib/list";

export interface Colors {
    dot: string;
    sphere: string;
    space: string;
    light: string;
}

/** colors are the tokens' values: a canvas takes no CSS variables. */
export function colors(): Colors {
    return {
        dot: cssValue(palette.textSecondary),
        sphere: cssValue(palette.surface),
        space: cssValue(palette.rail),
        light: cssValue(palette.textPrimary),
    };
}

/** Dots of about one brightness are drawn at once. */
const SHADES = 8;
const FLAT_SHADE = 0.5;
/** Below this radius nobody tells a dot from a square, which is drawn in a
 *  third of the time. */
const ROUND = 1.2;
/** The flat map leaves Antarctica out. */
const SOUTH = radians(-60);

/** draw paints a view, whose middle is the middle of the canvas. */
export function draw(ctx: CanvasRenderingContext2D, view: View, size: Size, c: Colors) {
    ctx.clearRect(0, 0, size.width, size.height);
    ctx.save();
    ctx.translate(size.width / 2, size.height / 2);
    if (view.globe > 0) drawSphere(ctx, view, c);
    drawLand(ctx, view, size, c);
    ctx.restore();
}

function drawSphere(ctx: CanvasRenderingContext2D, { scale: r, globe }: View, c: Colors) {
    const disc = (radius: number) => {
        ctx.beginPath();
        ctx.arc(0, 0, radius, 0, 2 * Math.PI);
    };
    // A soft light around the edge, brighter towards the upper left.
    const halo = ctx.createRadialGradient(-r * 0.06, -r * 0.06, r * 0.94, 0, 0, r * 1.18);
    halo.addColorStop(0, c.light);
    halo.addColorStop(1, "transparent");
    ctx.globalAlpha = 0.16 * globe;
    ctx.fillStyle = halo;
    disc(r * 1.18);
    ctx.fill();
    // The sphere, lit from there and darker towards the far edge.
    const body = ctx.createRadialGradient(-r * 0.4, -r * 0.45, 0, 0, 0, r);
    body.addColorStop(0, c.sphere);
    body.addColorStop(1, c.space);
    ctx.globalAlpha = globe;
    ctx.fillStyle = body;
    disc(r);
    ctx.fill();
    ctx.globalAlpha = 0.3 * globe;
    ctx.strokeStyle = c.light;
    ctx.lineWidth = 1;
    ctx.stroke();
}

function drawLand(ctx: CanvasRenderingContext2D, view: View, size: Size, c: Colors) {
    const step = stepFor(view.scale);
    const place = projector(view);
    const radius = clamp(radians(step) * view.scale * 0.17, 0.8, 2.4);
    const [halfW, halfH] = [size.width / 2 + radius, size.height / 2 + radius];
    // What is further from the middle is outside the picture.
    const reach = (1.7 * Math.hypot(halfW, halfH)) / view.scale;
    const shades: number[][] = Array.from({ length: SHADES }, () => []);
    const at: Projected = { x: 0, y: 0, front: 0 };
    for (const row of landRows(step)) {
        if (Math.abs(row.lat - view.lat) > reach) continue;
        const inFlat = row.lat < SOUTH ? 0 : FLAT_SHADE;
        for (let i = 0; i < row.lon.length; i++) {
            place(nth(row.lon, i), row.sin, row.cos, nth(row.x, i), row.y, at);
            if (Math.abs(at.x) > halfW || Math.abs(at.y) > halfH) continue;
            const inGlobe = at.front <= 0 ? 0 : 0.12 + 0.68 * at.front;
            const shade = Math.round(mix(inFlat, inGlobe, view.globe) * SHADES);
            if (shade > 0) nth(shades, Math.min(shade, SHADES) - 1).push(at.x, at.y);
        }
    }
    ctx.fillStyle = c.dot;
    const side = radius * Math.sqrt(Math.PI);
    shades.forEach((dots, i) => {
        if (dots.length === 0) return;
        ctx.globalAlpha = (i + 1) / SHADES;
        ctx.beginPath();
        for (let d = 0; d < dots.length; d += 2) {
            const [x, y] = [nth(dots, d), nth(dots, d + 1)];
            if (radius < ROUND) {
                ctx.rect(x - side / 2, y - side / 2, side, side);
            } else {
                ctx.moveTo(x + radius, y);
                ctx.arc(x, y, radius, 0, 2 * Math.PI);
            }
        }
        ctx.fill();
    });
}
