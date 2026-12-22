import type { FileEntryDTO } from "../../../platform/App.web";

// POSIX-ish path helpers. We deliberately don't pull in `path-browserify`
// — the agent is almost always *nix, and Windows agents are addressed
// with forward-slash paths through this UI anyway.

export function joinPath(dir: string, name: string): string {
    if (!dir || dir === "/") return "/" + name;
    if (dir.endsWith("/")) return dir + name;
    return dir + "/" + name;
}

export function parentPath(p: string): string {
    if (!p || p === "/") return "/";
    const trimmed = p.replace(/\/+$/, "");
    const i = trimmed.lastIndexOf("/");
    if (i <= 0) return "/";
    return trimmed.slice(0, i);
}

export function basePath(p: string): string {
    if (!p) return "";
    const trimmed = p.replace(/\/+$/, "");
    const i = trimmed.lastIndexOf("/");
    return i >= 0 ? trimmed.slice(i + 1) : trimmed;
}

// splitCrumbs turns "/etc/nginx/conf.d" into:
//   [{ label: "/", path: "/" },
//    { label: "etc", path: "/etc" },
//    { label: "nginx", path: "/etc/nginx" },
//    { label: "conf.d", path: "/etc/nginx/conf.d" }]
// The root segment is always emitted so the breadcrumb can anchor home.
export function splitCrumbs(p: string): { label: string; path: string }[] {
    const crumbs: { label: string; path: string }[] = [{ label: "/", path: "/" }];
    if (!p || p === "/") return crumbs;
    const parts = p.split("/").filter(Boolean);
    let acc = "";
    for (const part of parts) {
        acc += "/" + part;
        crumbs.push({ label: part, path: acc });
    }
    return crumbs;
}

type ModeOf = Pick<FileEntryDTO, "mode" | "isDir" | "isSymlink">;

// formatMode renders an entry's type and permissions like `ls -l`, e.g.
// "drwxr-xr-x", and a dash when the permissions are not known.
export function formatMode(entry: ModeOf): string {
    const { mode, isDir, isSymlink } = entry;
    if (mode === null) return "—";
    // One rwx group; special (setuid, setgid, sticky) replaces its x.
    const group = (shift: number, special: number, ch: string) => {
        const bits = mode >> shift;
        const x = bits & 1;
        const last = mode & special ? (x ? ch : ch.toUpperCase()) : x ? "x" : "-";
        return (bits & 4 ? "r" : "-") + (bits & 2 ? "w" : "-") + last;
    };
    const head = isDir ? "d" : isSymlink ? "l" : "-";
    return head + group(6, 0o4000, "s") + group(3, 0o2000, "s") + group(0, 0o1000, "t");
}

// formatModeOctal returns the octal permissions ("644", "4755") — what
// the Chmod dialog and REST API expect.
export function formatModeOctal(mode: number): string {
    return mode.toString(8).padStart(3, "0");
}

// formatModeDetail is formatMode with the octal form after it.
export function formatModeDetail(entry: ModeOf): string {
    const text = formatMode(entry);
    return entry.mode === null ? text : `${text} (${formatModeOctal(entry.mode)})`;
}

// inferLanguage maps a filename to a CodeMirror language key. Keep the
// mapping lazy-loadable in FileEditor — this only returns the key.
export function inferLanguage(name: string): "json" | "javascript" | "python" | "shell" | "plain" {
    const lower = name.toLowerCase();
    if (lower.endsWith(".json")) return "json";
    if (/\.(js|jsx|ts|tsx|mjs|cjs)$/.test(lower)) return "javascript";
    if (/\.(py|pyi)$/.test(lower)) return "python";
    if (/\.(sh|bash|zsh|fish)$/.test(lower) || lower === ".bashrc" || lower === ".zshrc") {
        return "shell";
    }
    return "plain";
}
