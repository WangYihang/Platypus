import { expect, it } from "vitest";

import { arrange, cardIn } from "./arrange";
import { SERVER } from "./hostTree";
import { labelAt, labelText } from "./label";

const PLANT = [["mes", SERVER], ["web", SERVER], ["a", "mes"], ["b", "mes"], ["c", "mes"], ["d", "mes"], ["e", "mes"], ["edge", "web"], ["f", "web"], ["cnc", "edge"], ["edge-3", "edge"], ["test", "edge-3"]].map(([id, parent]) => ({ id: id!, parent: parent! }));
const MANY = Array.from({ length: 40 }, (_, i) => ({ id: `h${i}`, parent: SERVER }));

it.each([["wide", 1300, 460], ["phone", 350, 330], ["overview", 700, 400]])("no number touches a card or another one: %s", (_, width, height) => {
    for (const items of [PLANT, PLANT.slice(0, 2), MANY]) {
        const room = { width, height };
        const { cards, lines, card, width: whole } = arrange(items, room, cardIn(room, true));
        for (const thick of [1.5, 6]) {
            const labels = lines.map((l) => labelAt(l.own, labelText("≈ 9999 ms", card), thick));
            const boxes = [...cards.map((c) => ({ left: c.x, top: c.y, width: card.width, height: c.id ? card.height : 56 })), ...labels];
            const hits = labels.flatMap((l) => boxes.filter((b) => b !== l && l.left < b.left + b.width && b.left < l.left + l.width && l.top < b.top + b.height && b.top < l.top + l.height).map((b) => [l, b]));
            expect(hits).toEqual([]);
            // The picture has a margin of 20, and is smaller where that is all.
            expect(Math.min(...labels.map((l) => l.left))).toBeGreaterThanOrEqual(-22);
            expect(Math.max(...labels.map((l) => l.left + l.width))).toBeLessThanOrEqual(whole);
        }
    }
});
