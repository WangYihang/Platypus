/** A number from 0 to 1 that is always the same for the same input. */
export function hash(...input: number[]): number {
    let h = 0x9e3779b9;
    for (const n of input) {
        h = Math.imul(h ^ (n | 0), 0x85ebca6b);
        h = Math.imul(h ^ (h >>> 13), 0xc2b2ae35);
        h ^= h >>> 16;
    }
    return (h >>> 0) / 2 ** 32;
}

const seedOf = (text: string) => Array.from(text).reduce((sum, c) => Math.imul(sum, 31) + c.charCodeAt(0), 7);

/** The same for a text. */
export const hashOf = (text: string, ...more: number[]): number => hash(seedOf(text), ...more);

/** Hex digits made from a text, for ids and keys. */
export function hex(text: string, length: number): string {
    const seed = seedOf(text);
    return Array.from({ length }, (_, i) => Math.floor(hash(seed, i) * 16).toString(16)).join("");
}
