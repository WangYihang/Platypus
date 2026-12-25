import { locale } from "@/i18n";
import { font } from "@/layout/theme";
import { cssValue } from "@/lib/cssValue";

import cities from "./cities.json";
import type { Colors } from "./draw";
import type { Taken } from "./engine";
import { type LonLat, project, radians, type Size, type View } from "./projection";

// Large cities, the most telling first: the land is dots without borders, so
// a close view of it shows nothing that one knows.
const CITIES = cities.map((c) => ({ at: [radians(c.lon), radians(c.lat)] as LonLat, names: c }));

/** From this scale on the shape of the coasts alone does not tell where it is. */
const FROM_SCALE = 700;
const HALF_HEIGHT = 7;
const ROOM = 10;

const apart = (a: Taken, b: Taken) => a.right + ROOM < b.left || b.right + ROOM < a.left || a.bottom + ROOM / 2 < b.top || b.bottom + ROOM / 2 < a.top;

/** drawCities writes the names of cities on the flat map where nothing else is. */
export function drawCities(ctx: CanvasRenderingContext2D, view: View, size: Size, colors: Colors, taken: Taken[]) {
    if (view.globe > 0 || view.scale < FROM_SCALE) return;
    const language = locale("en-US") === "zh-CN" ? "zh-CN" : "en-US";
    const used = [...taken];
    ctx.save();
    ctx.translate(size.width / 2, size.height / 2);
    ctx.font = `${cssValue(font.size.xs)} ${cssValue(font.sans)}`;
    ctx.textAlign = "center";
    ctx.textBaseline = "middle";
    ctx.fillStyle = colors.light;
    ctx.strokeStyle = colors.space;
    ctx.lineWidth = 8;
    ctx.lineJoin = "round";
    for (const { at, names } of CITIES) {
        const { x, y } = project(view, at);
        const name = names[language];
        const half = ctx.measureText(name).width / 2;
        if (Math.abs(x) + half > size.width / 2 - ROOM || Math.abs(y) > size.height / 2 - ROOM) continue;
        const box = { left: x - half, right: x + half, top: y - HALF_HEIGHT, bottom: y + HALF_HEIGHT };
        if (!used.every((other) => apart(box, other))) continue;
        used.push(box);
        // The dots of the land would run through the letters.
        ctx.globalAlpha = 1;
        ctx.strokeText(name, x, y);
        ctx.globalAlpha = 0.5;
        ctx.fillText(name, x, y);
    }
    ctx.restore();
}
