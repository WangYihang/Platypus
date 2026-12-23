// Downloads a file from an address somebody else wrote: https only, never an
// address inside a network, with a limit for the size and the time.
import dns from "node:dns";
import https from "node:https";
import net from "node:net";
import { must } from "../src/lib/util.ts";

const add = (to: net.BlockList, range: string, type: "ipv4" | "ipv6") => {
    const [address, prefix] = range.split("/");
    to.addSubnet(must(address, range), Number(prefix), type);
};
const internal = new net.BlockList();
for (const range of [
    "0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24",
    "192.88.99.0/24", "192.168.0.0/16", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
]) add(internal, range, "ipv4");
for (const range of ["2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20"]) add(internal, range, "ipv6");
const global6 = new net.BlockList();
add(global6, "2000::/3", "ipv6");

export const isPublic = (ip: string) => (net.isIPv4(ip) ? !internal.check(ip, "ipv4") : net.isIPv6(ip) && global6.check(ip, "ipv6") && !internal.check(ip, "ipv6"));

// The connection goes to the address that was checked, so a name cannot
// resolve to another one in between.
const lookup = (allowed: (ip: string) => boolean): net.LookupFunction => (host, options, done) =>
    dns.lookup(host, { all: true, family: options.family }, (error, found) => {
        if (error) return done(error, []);
        const bad = found.find((a) => !allowed(a.address));
        if (bad) return done(new Error(`${host} is ${bad.address}, which is not a public address`), []);
        const [first] = found;
        if (options.all || !first) return done(null, found);
        return done(null, first.address, first.family);
    });

// `allowed` and `tls` are for the tests, which have only this machine.
export interface Options { limit: number; seconds?: number; redirects?: number; allowed?: ((ip: string) => boolean) | undefined; tls?: { ca?: Buffer } }
export async function download(url: string, { limit, seconds = 60, redirects = 5, allowed = isPublic, tls = {} }: Options): Promise<Buffer> {
    const signal = AbortSignal.timeout(seconds * 1000);
    for (let next = new URL(url); ; ) {
        if (next.protocol !== "https:") throw new Error(`${next.protocol}//${next.host} is not https`);
        if (next.username || next.password) throw new Error("the address has a user name or a password");
        if (net.isIP(next.hostname.replace(/^\[|\]$/g, ""))) throw new Error(`${next.hostname} is a number, not a name`);
        const answer = await get(next, { signal, lookup: lookup(allowed), ...tls }, limit).catch((e) => {
            throw signal.aborted ? new Error(`took longer than ${seconds} seconds`) : e;
        });
        if ("body" in answer) return answer.body;
        if (redirects-- === 0) throw new Error("too many redirects");
        next = new URL(answer.location, next);
    }
}

type Answer = { body: Buffer } | { location: string };
function get(url: URL, options: https.RequestOptions, limit: number) {
    return new Promise<Answer>((resolve, reject) => {
        https.get(url, { agent: false, headers: { "User-Agent": "platypus-website" }, ...options }, (res) => {
            res.on("error", reject);
            const stop = (result: Error | Answer) => { res.destroy(); return result instanceof Error ? reject(result) : resolve(result); };
            if ([301, 302, 303, 307, 308].includes(res.statusCode ?? 0) && res.headers.location) return stop({ location: res.headers.location });
            if (res.statusCode !== 200) return stop(new Error(`the server answered ${res.statusCode}`));
            const parts: Buffer[] = [];
            let size = 0;
            res.on("data", (part: Buffer) => {
                size += part.length;
                if (size > limit) return stop(new Error(`larger than ${limit} bytes`));
                parts.push(part);
            });
            res.on("end", () => resolve({ body: Buffer.concat(parts) }));
        }).on("error", reject);
    });
}
