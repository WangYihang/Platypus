// Version helpers for plugin upgrades (#475).

/** Compares two plugin versions as semver (1.10.0 > 1.9.0; a
 *  pre-release sorts before its release): <0, 0 or >0. A leading "v"
 *  is ignored. Matches operations.CompareVersions closely enough for
 *  display; the server decides. */
export function compareVersions(a: string, b: string): number {
    const parse = (v: string) => {
        const [core = "", pre = ""] = v.replace(/^v/, "").split("-", 2);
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
    return x.pre < y.pre ? -1 : 1;
}

/** The key a plugin update is listed under: plugin id and publisher
 *  key id (the server stores key ids in lower case). */
export function updateKey(pluginID: string, keyID: string): string {
    return `${pluginID}|${keyID.toLowerCase()}`;
}
