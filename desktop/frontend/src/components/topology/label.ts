import { type Point, SMALL_WIDTH } from "./arrange";

const HEIGHT = 14;

/** About what each letter takes at 12 px, or a little less; the digits are all as wide. */
const widthOf = (text: string) => Array.from(text).reduce((sum, c) => sum + (c === " " ? 3 : c === "m" ? 10 : 7), 6);

/** Between the narrow cards of a phone there is no room for the unit, which is on each card. */
export const labelText = (text: string, card: { width: number }) => (card.width === SMALL_WIDTH ? text.replace(/ ms$/, "") : text);

/** Where the number of a line is: on its last corner, or beside the end of one that
 *  comes from above. thick: the width of the line. */
export function labelAt(way: readonly Point[], text: string, thick: number) {
    const [a, b] = [way.at(-2)!, way.at(-1)!];
    const width = widthOf(text);
    const middle = a.x === b.x ? { x: b.x + thick / 2 + 3 + width / 2, y: b.y - 11 } : a;
    return { ...middle, left: middle.x - width / 2, top: middle.y - HEIGHT / 2, width, height: HEIGHT };
}
