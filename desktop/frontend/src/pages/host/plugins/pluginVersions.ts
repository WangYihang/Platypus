// Version helpers for plugin (#475) and agent upgrades.

/** Compares two versions as semver (1.10.0 > 1.9.0; a pre-release sorts
 *  before its release, rc.9 before rc.10): <0, 0 or >0. A leading "v"
 *  and build metadata (+sha) are ignored. Matches version.Compare closely enough for
 *  display; the server decides. */
export function compareVersions(a: string, b: string): number {
    const parse = (v: string) => {
        const [, core = "", pre = ""] = /^v?([^-+]*)(?:-([^+]*))?/.exec(v) ?? [];
        return { nums: core.split(".").map((n) => Number.parseInt(n, 10) || 0), pre };
    };
    const x = parse(a);
    const y = parse(b);
    for (let i = 0; i < Math.max(x.nums.length, y.nums.length); i++) {
        const d = (x.nums[i] ?? 0) - (y.nums[i] ?? 0);
        if (d !== 0) return d;
    }
    if (x.pre === y.pre) return 0;
    if (!x.pre) return 1;
    if (!y.pre) return -1;
    const p = x.pre.split(".");
    const q = y.pre.split(".");
    for (let i = 0; i < Math.min(p.length, q.length); i++) {
        if (p[i] === q[i]) continue;
        const [m, n] = [Number(p[i]), Number(q[i])];
        if (!Number.isNaN(m) && !Number.isNaN(n)) return m - n;
        // A number sorts before a word.
        if (Number.isNaN(m) !== Number.isNaN(n)) return Number.isNaN(m) ? 1 : -1;
        return p[i]! < q[i]! ? -1 : 1;
    }
    return p.length - q.length;
}

/** The key a plugin update is listed under: plugin id and publisher
 *  key id (the server stores key ids in lower case). */
export function updateKey(pluginID: string, keyID: string): string {
    return `${pluginID}|${keyID.toLowerCase()}`;
}
