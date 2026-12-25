// Which packages a host has and which are newer, from the lists of its distribution.

import type { Host } from "./host";
import { BREW } from "./systems/darwin";
import { PACKAGES } from "./systems/windows";

export interface Package {
    name: string;
    version: string;
    arch: string;
    /** What the package manager would install. */
    next?: string;
    /** Whether that closes a hole. */
    security: boolean;
    /** Where the newer one comes from. */
    from?: string;
}

const RPM_ARCH: Record<string, string> = { amd64: "x86_64", arm64: "aarch64", all: "noarch" };

export const updatesItself = (h: Host) => !h.facts.updatesByHand;

const sectionOf = (list: string, name: string) => list.split(/^\[/m).find((s) => s.startsWith(`${name}]`))?.split("\n").slice(1).filter(Boolean) ?? [];

function kernelsOf(h: Host): Package[] {
    const { platform, arch, kernel, distribution } = h.facts.system;
    const [running, version, next, nextVersion] = distribution?.kernels ?? [];
    if (!running) return [];
    if (kernel.includes("rpt")) return [{ name: `linux-image-${kernel}`, version: "1:6.12.25-1+rpt1", arch, security: false }];
    const flavour = platform === "ubuntu" ? "generic" : arch;
    const image = (name: string, v: string): Package => ({ name: `linux-image-${name}-${flavour}`, version: v, arch, security: false });
    // Debian's come with the security updates, those of Ubuntu wait as ordinary ones.
    const installed = platform === "debian" && updatesItself(h);
    const latest: Package = { name: `linux-image-${flavour}`, version: installed ? nextVersion! : version!, arch, security: !installed && platform === "debian", ...(!installed && { next: nextVersion, from: platform === "debian" ? "bookworm-security" : "noble-updates" }) };
    return [image(running, version!), ...(installed ? [image(next!, nextVersion!)] : []), latest];
}

/** Those of Windows and macOS are in one list, without sources. */
const elsewhere = (h: Host): Package[] => (h.os === "darwin" ? BREW.map(([name, version, next]) => ({ name, version, next })) : [...PACKAGES, ...(h.role.programs ?? [])].map(([name, version, , next]) => ({ name, version, next }))).map((p) => ({ ...p, arch: "", security: false }));

/** What the packages are asked with. */
export const managerOf = (h: Host) => (h.os === "windows" ? "Get-Package" : h.os === "darwin" ? "brew" : h.rpm ? "dnf" : "apt");

function read(h: Host): Package[] {
    const { role, hardware, system: { arch, distribution } } = h.facts;
    if (!distribution) return elsewhere(h);
    const lines = ["base", role, ...(hardware?.rack ? ["metal"] : [])].flatMap((s) => sectionOf(distribution.list, s));
    const packages = lines.map((line): Package => {
        const words = line.split(" ");
        const own = words.at(-1) === "all" ? words.pop()! : arch;
        const [name = "", version = "", newer] = words;
        const found: Package = { name, version, arch: distribution.rpm ? RPM_ARCH[own]! : own, security: false };
        if (!newer) return found;
        const next = newer.replace("!", "");
        const from = distribution.from(name, next);
        const security = next !== newer || from.endsWith("-security");
        return security && updatesItself(h) ? { ...found, version: next } : { ...found, next, security, from };
    });
    return [...packages, ...kernelsOf(h)].sort((a, b) => (a.name < b.name ? -1 : 1));
}

const known = new WeakMap<Host, Package[]>();

export function packagesOf(h: Host): Package[] {
    const packages = known.get(h) ?? read(h);
    known.set(h, packages);
    return packages;
}

export const packageOf = (h: Host, name: string) => packagesOf(h).find((p) => p.name === name);
export const pending = (h: Host) => packagesOf(h).filter((p) => p.next);

/** A kernel waits: it would need the restart that the demo has not. */
export const isKernel = (p: Package) => /^(linux-image|kernel($|-(core|modules)))/.test(p.name);
export const install = (p: Package) => void Object.assign(p, { version: p.next, next: undefined, from: undefined, security: false });

/** The kernels on the disk as uname -r says them, the newest last. */
export function installedKernels(h: Host): string[] {
    const { kernel } = h.facts.system;
    if (h.rpm || kernel.includes("rpt")) return [kernel];
    return packagesOf(h).flatMap(({ name }) => /^linux-image-(\d.*)$/.exec(name)?.[1] ?? []);
}
/** A newer kernel is there, and the host runs the old one. */
export const waitsForRestart = (h: Host) => installedKernels(h).at(-1) !== h.facts.system.kernel;
