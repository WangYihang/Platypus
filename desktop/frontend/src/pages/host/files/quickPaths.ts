// quickPaths.ts is the platform-aware brain behind the FileBrowser's
// quick-jump chip row. The chip row gives operators a one-click
// teleport to common roots (/, ~, /etc, …) instead of breadcrumb-
// hopping or typing every time. This module returns the chips; the
// QuickPaths component consumes the result.
//
// Pure data, no React, no I/O — so the platform mapping is
// straight-forward to test in isolation. Future Windows/BSD/macOS
// expansions land as contained patches here without touching the
// component.

import type { Host } from "../../../lib/api";
import { t } from "@/i18n";

export interface QuickPath {
    // Display label rendered in the chip ("/", "~", "/etc", "C:\\").
    label: string;
    // Absolute path the chip navigates to when clicked.
    path: string;
    // Optional tooltip with extra context.
    title?: string;
}

export function quickPathsForHost(host: Host | null): QuickPath[] | null {
    if (!host) return null;
    if (isWindows(host)) return windowsPaths(host);
    return unixPaths(host);
}

// rootPathOf is where the browser starts, and the way out of a directory
// that does not open.
export function rootPathOf(host: Host | null): string {
    return quickPathsForHost(host)?.[0].path ?? "/";
}

function isWindows(host: Host): boolean {
    const o = (host.os || "").toLowerCase();
    const p = (host.platform || "").toLowerCase();
    return o.includes("windows") || p === "windows" || p.startsWith("win");
}

function unixPaths(host: Host): QuickPath[] {
    const out: QuickPath[] = [{ label: "/", path: "/", title: t("files:quick.root") }];
    const home = unixHome(host.current_user);
    if (home) {
        out.push({
            label: "~",
            path: home,
            title: t("files:quick.home", { home }),
        });
    }
    out.push(
        { label: "/etc", path: "/etc", title: t("files:quick.etc") },
        { label: "/var", path: "/var", title: t("files:quick.var") },
        { label: "/tmp", path: "/tmp", title: t("files:quick.tmp") },
    );
    return out;
}

function unixHome(user: string | undefined): string | null {
    if (!user) return null;
    if (user === "root") return "/root";
    return `/home/${user}`;
}

function windowsPaths(host: Host): QuickPath[] {
    const out: QuickPath[] = [
        { label: "C:\\", path: "C:\\", title: t("files:quick.drive") },
    ];
    // The agent reports DOMAIN\user, and as SYSTEM the machine's account,
    // DOMAIN\HOST$, which has no folder there.
    const user = host.current_user?.split("\\").pop();
    if (user && !user.endsWith("$")) {
        const home = `C:\\Users\\${user}`;
        out.push({ label: "~", path: home, title: t("files:quick.home", { home }) });
    }
    out.push(
        {
            label: "C:\\Windows",
            path: "C:\\Windows",
            title: t("files:quick.windows"),
        },
        {
            // i18n-ignore: a path
            label: "C:\\ProgramData",
            // i18n-ignore: a path
            path: "C:\\ProgramData",
            title: t("files:quick.programData"),
        },
    );
    return out;
}
