import type { System } from "../host";
import list from "./debian.txt?raw";
import { type PackageKey, type Repository, linux } from "./distribution";

const KEYS = {
    main: { name: "Debian Archive Automatic Signing Key (12/bookworm) <ftpmaster@debian.org>", fingerprint: "B8B80B5B623EAB6AD8775C45B7C5D7D6350947F8", path: "/usr/share/keyrings/debian-archive-bookworm-automatic.gpg" },
    security: { name: "Debian Security Archive Automatic Signing Key (12/bookworm) <ftpmaster@debian.org>", fingerprint: "05AB90340C0C5E797F44A8C8254CF3B5AEC0A8F0", path: "/usr/share/keyrings/debian-archive-bookworm-security-automatic.gpg" },
    postgres: { name: "PostgreSQL Debian Repository", fingerprint: "B97B0AFCAA1A47F044F244A07FCC7D46ACCC4CF8", path: "/usr/share/postgresql-common/pgdg/apt.postgresql.org.gpg" },
    raspberry: { name: "Raspberry Pi Archive Signing Key", fingerprint: "CF8A1AF502A2AA2D763BAE7E82B129927FA3303E", path: "/usr/share/keyrings/raspberrypi-archive-keyring.gpg" },
} satisfies Record<string, PackageKey>;

const LIST = "/etc/apt/sources.list";
const MAIN: Repository[] = [
    { name: "bookworm main", url: "https://deb.debian.org/debian", path: LIST, key: KEYS.main },
    { name: "bookworm-updates main", url: "https://deb.debian.org/debian", path: LIST, key: KEYS.main },
    { name: "bookworm-security main", url: "https://security.debian.org/debian-security", path: LIST, key: KEYS.security },
];
const MORE: Record<string, Repository> = {
    db: { name: "bookworm-pgdg main", url: "https://apt.postgresql.org/pub/repos/apt", path: `${LIST}.d/pgdg.list`, key: KEYS.postgres },
    pickup: { name: "bookworm main", url: "http://archive.raspberrypi.com/debian", path: `${LIST}.d/raspi.list`, key: KEYS.raspberry },
};

export const DEBIAN = linux({ platform: "debian", family: "debian", version: "12.15", name: "Debian GNU/Linux 12 (bookworm)", kernel: "6.1.0-58-amd64", arch: "amd64" }, {
    rpm: false, list, kernels: ["6.1.0-58", "6.1.176-1", "6.1.0-59", "6.1.195-1"],
    release: 'PRETTY_NAME="Debian GNU/Linux 12 (bookworm)"\nNAME="Debian GNU/Linux"\nVERSION_ID="12"\nVERSION="12 (bookworm)"\nVERSION_CODENAME=bookworm\nID=debian\n',
    repositories: (role) => (MORE[role] ? [...MAIN, MORE[role]] : MAIN),
    from: (name, version) => (version.includes("pgdg") ? "bookworm-pgdg" : name === "tzdata" ? "bookworm-updates" : "bookworm-security"),
});
export const DEBIAN_ARM: System = { ...DEBIAN, kernel: "6.1.0-58-arm64", arch: "arm64" };
export const RASPBERRY: System = { ...DEBIAN_ARM, kernel: "6.12.25+rpt-rpi-v8" };
