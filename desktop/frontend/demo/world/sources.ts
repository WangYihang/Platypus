// Where the packages of a host come from: the files of apt and dnf, and the keys they trust.

import type { Host } from "./host";
import { updatesItself } from "./packages";
import { plant } from "./spec";

export interface Source {
    name: string;
    url: string;
    path: string;
    line: number;
    key: PackageKey;
}

export interface PackageKey {
    name: string;
    fingerprint: string;
    path: string;
}

const KEYS = {
    debian: { name: "Debian Archive Automatic Signing Key (12/bookworm) <ftpmaster@debian.org>", fingerprint: "B8B80B5B623EAB6AD8775C45B7C5D7D6350947F8", path: "/usr/share/keyrings/debian-archive-bookworm-automatic.gpg" },
    debianSecurity: { name: "Debian Security Archive Automatic Signing Key (12/bookworm) <ftpmaster@debian.org>", fingerprint: "05AB90340C0C5E797F44A8C8254CF3B5AEC0A8F0", path: "/usr/share/keyrings/debian-archive-bookworm-security-automatic.gpg" },
    ubuntu: { name: "Ubuntu Archive Automatic Signing Key (2018) <ftpmaster@ubuntu.com>", fingerprint: "F6ECB3762474EDA9D21B7022871920D1991BC93C", path: "/usr/share/keyrings/ubuntu-archive-keyring.gpg" },
    postgres: { name: "PostgreSQL Debian Repository", fingerprint: "B97B0AFCAA1A47F044F244A07FCC7D46ACCC4CF8", path: "/usr/share/postgresql-common/pgdg/apt.postgresql.org.gpg" },
    raspberry: { name: "Raspberry Pi Archive Signing Key", fingerprint: "CF8A1AF502A2AA2D763BAE7E82B129927FA3303E", path: "/usr/share/keyrings/raspberrypi-archive-keyring.gpg" },
    rocky: { name: "Rocky Enterprise Software Foundation - Release key 2022 <releng@rockylinux.org>", fingerprint: "21CB256AE16FC54C6E652949702D426D350D275D", path: "/etc/pki/rpm-gpg/RPM-GPG-KEY-Rocky-9" },
} satisfies Record<string, PackageKey>;

type Row = [name: string, url: string, path: string, key: PackageKey];

const LIST = "/etc/apt/sources.list";
const UBUNTU = `${LIST}.d/ubuntu.sources`;
const ROCKY = "/etc/yum.repos.d/rocky.repo";
const mirror = "https://mirror.example.com/ubuntu/";

function rowsOf({ facts: { system, role } }: Host): Row[] {
    if (system.platform === "ubuntu") return ["noble", "noble-updates", "noble-security"].map((suite) => [`${suite} main universe`, mirror, UBUNTU, KEYS.ubuntu]);
    if (system.platform === "rocky") return ["baseos", "appstream", "extras"].map((name) => [name, `https://mirrors.rockylinux.org/mirrorlist?arch=$basearch&repo=${name}-$releasever`, ROCKY, KEYS.rocky]);
    const rows: Row[] = [
        ["bookworm main", "https://deb.debian.org/debian", LIST, KEYS.debian], ["bookworm-updates main", "https://deb.debian.org/debian", LIST, KEYS.debian],
        ["bookworm-security main", "https://security.debian.org/debian-security", LIST, KEYS.debianSecurity],
    ];
    if (role === "cache") rows.push(["bookworm-backports main", "https://deb.debian.org/debian", LIST, KEYS.debian]);
    if (role === "db") rows.push(["bookworm-pgdg main", "https://apt.postgresql.org/pub/repos/apt", `${LIST}.d/pgdg.list`, KEYS.postgres]);
    if (role === "pickup") rows.push(["bookworm main", "http://archive.raspberrypi.com/debian", `${LIST}.d/raspi.list`, KEYS.raspberry]);
    return rows;
}

/** Each source as the lines of its file. */
function written([name, url, path, key]: Row): string {
    const [suite, ...components] = name.split(" ");
    if (path === ROCKY) return `[${name}]\nname=Rocky Linux $releasever - ${name}\nmirrorlist=${url}\ngpgcheck=1\nenabled=1\ngpgkey=file://${key.path}\n\n`;
    if (path === UBUNTU) return `Types: deb\nURIs: ${url}\nSuites: ${suite}\nComponents: ${components.join(" ")}\nSigned-By: ${key.path}\n\n`;
    return `deb [signed-by=${key.path}] ${url} ${name}\n`;
}

const filesOf = (h: Host) => Map.groupBy(rowsOf(h), ([, , path]) => path);
const linesIn = (text: string) => text.split("\n").length - 1;

export const sourcesOf = (h: Host): Source[] =>
    [...filesOf(h).values()].flatMap((rows) => rows.map(([name, url, path, key], i) => ({ name, url, path, key, line: 1 + rows.slice(0, i).reduce((sum, r) => sum + linesIn(written(r)), 0) })));

export const AUTOMATIC = "/etc/apt/apt.conf.d/20auto-upgrades";

export function plantSources(h: Host) {
    for (const [path, rows] of filesOf(h)) plant(h.files, path, rows.map(written).join(""));
    for (const { key } of sourcesOf(h)) plant(h.files, key.path, 2400 + key.name.length * 17);
    if (h.facts.system.family === "debian") plant(h.files, AUTOMATIC, `APT::Periodic::Update-Package-Lists "1";\nAPT::Periodic::Unattended-Upgrade "${updatesItself(h) ? 1 : 0}";\n`);
}
