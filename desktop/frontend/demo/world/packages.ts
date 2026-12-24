// Which packages a host has and which are newer. The lists are what the distributions
// published: a line is the name, the version, perhaps a newer one, and "all" if it fits every
// processor. A role adds its own to those of [base].

import type { Host } from "./host";
import debian from "./packages/debian.txt?raw";
import rocky from "./packages/rocky.txt?raw";
import ubuntu from "./packages/ubuntu.txt?raw";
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

const LISTS: Record<string, string> = { debian, rocky, ubuntu };
/** The kernel that runs, and the one after it. */
const KERNELS: Record<string, [running: string, version: string, next: string, nextVersion: string]> = {
    debian: ["6.1.0-58", "6.1.176-1", "6.1.0-59", "6.1.195-1"],
    ubuntu: ["6.8.0-155", "6.8.0-155.155", "6.8.0-163", "6.8.0-163.163"],
};
const ARCH: Record<string, Record<string, string>> = { rhel: { amd64: "x86_64", arm64: "aarch64", all: "noarch" } };

export const updatesItself = (h: Host) => !h.facts.updatesByHand;

const sectionOf = (list: string, name: string) => list.split(/^\[/m).find((s) => s.startsWith(`${name}]`))?.split("\n").slice(1).filter(Boolean) ?? [];

function kernelsOf(h: Host): Package[] {
    const { platform, arch, kernel } = h.facts.system;
    const [running, version, next, nextVersion] = KERNELS[platform] ?? [];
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
export const managerOf = (h: Host) => (h.os === "windows" ? "Get-Package" : h.os === "darwin" ? "brew" : h.facts.system.family === "rhel" ? "dnf" : "apt");

function read(h: Host): Package[] {
    if (!h.linux) return elsewhere(h);
    const { role, hardware, system: { platform, family, arch } } = h.facts;
    const list = LISTS[platform]!;
    const lines = ["base", role, ...(hardware && role === "db" ? ["metal"] : [])].flatMap((s) => sectionOf(list, s));
    const packages = lines.map((line): Package => {
        const words = line.split(" ");
        const all = words.at(-1) === "all" && !!words.pop();
        const [name = "", version = "", next] = words;
        const own = all ? "all" : arch;
        const found: Package = { name, version, arch: ARCH[family]?.[own] ?? own, security: false };
        if (!next) return found;
        const from = platform === "rocky" ? "baseos" : next.includes("pgdg") ? "bookworm-pgdg" : name === "tzdata" ? "bookworm-updates" : platform === "ubuntu" ? "noble-updates" : "bookworm-security";
        const security = from === "bookworm-security" || (platform === "rocky" && SECURITY_OF_ROCKY.test(name));
        return security && updatesItself(h) ? { ...found, version: next } : { ...found, next, security, from };
    });
    return [...packages, ...kernelsOf(h)].sort((a, b) => (a.name < b.name ? -1 : 1));
}

const SECURITY_OF_ROCKY = /^(curl|expat|glibc|glibc-common|gnupg2|kernel.*|libcurl|libxml2|openssh.*|openssl.*|python3.*|rsync|sqlite-libs|vim-minimal)$/;

const known = new WeakMap<Host, Package[]>();

export function packagesOf(h: Host): Package[] {
    const packages = known.get(h) ?? read(h);
    known.set(h, packages);
    return packages;
}

export const packageOf = (h: Host, name: string) => packagesOf(h).find((p) => p.name === name);
export const pending = (h: Host) => packagesOf(h).filter((p) => p.next);

/** The kernels on the disk as uname -r says them, the newest last. */
export function installedKernels(h: Host): string[] {
    const { kernel, family } = h.facts.system;
    if (family === "rhel" || kernel.includes("rpt")) return [kernel];
    return packagesOf(h).flatMap(({ name }) => /^linux-image-(\d.*)$/.exec(name)?.[1] ?? []);
}
/** A newer kernel is there, and the host runs the old one. */
export const waitsForRestart = (h: Host) => installedKernels(h).at(-1) !== h.facts.system.kernel;
