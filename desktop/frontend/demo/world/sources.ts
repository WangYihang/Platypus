// Where the packages of a host come from: the files of apt and dnf, and the keys they trust.

import type { Repository } from "./distributions/distribution";
import type { Host } from "./host";
import { updatesItself } from "./packages";
import { plant } from "./spec";

export interface Source extends Repository {
    line: number;
}

/** Each as the lines of its file: dnf has a section, apt a line or, in a .sources, a paragraph. */
function written({ name, title, url, path, key }: Repository): string {
    if (title) return `[${name}]\nname=${title}\n${url.includes("mirrorlist") ? "mirrorlist" : "baseurl"}=${url}\ngpgcheck=1\nenabled=1\ngpgkey=file://${key.path}\n\n`;
    const [suite, ...components] = name.split(" ");
    if (path.endsWith(".sources")) return `Types: deb\nURIs: ${url}\nSuites: ${suite}\nComponents: ${components.join(" ")}\nSigned-By: ${key.path}\n\n`;
    return `deb [signed-by=${key.path}] ${url} ${name}\n`;
}

const filesOf = ({ facts: { role, system } }: Host) => Map.groupBy(system.distribution?.repositories(role) ?? [], (r) => r.path);
const linesIn = (text: string) => text.split("\n").length - 1;

export const sourcesOf = (h: Host): Source[] =>
    [...filesOf(h).values()].flatMap((all) => all.map((one, i) => ({ ...one, line: 1 + all.slice(0, i).reduce((sum, r) => sum + linesIn(written(r)), 0) })));

export const AUTOMATIC = "/etc/apt/apt.conf.d/20auto-upgrades";

export function plantSources(h: Host) {
    for (const [path, all] of filesOf(h)) plant(h.files, path, all.map(written).join(""));
    for (const { key } of sourcesOf(h)) plant(h.files, key.path, 2400 + key.name.length * 17);
    if (!h.rpm) plant(h.files, AUTOMATIC, `APT::Periodic::Update-Package-Lists "1";\nAPT::Periodic::Unattended-Upgrade "${updatesItself(h) ? 1 : 0}";\n`);
}
