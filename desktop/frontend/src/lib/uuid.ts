/** A random UUID. crypto.randomUUID is only there over HTTPS and on localhost. */
export function uuid(): string {
    if ("randomUUID" in crypto) return crypto.randomUUID();
    const bytes = (crypto as Crypto).getRandomValues(new Uint8Array(16));
    const hex = Array.from(bytes, (b, i) => (i === 6 ? (b & 0x0f) | 0x40 : i === 8 ? (b & 0x3f) | 0x80 : b).toString(16).padStart(2, "0")).join("");
    return hex.replace(/^(.{8})(.{4})(.{4})(.{4})(.{12})$/, "$1-$2-$3-$4-$5");
}
