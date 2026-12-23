import type { FileEntryDTO } from "../../../platform/App.web";

// Paths of a host: with slashes, or on Windows from a drive ("C:\\Users").
// Windows also takes "/", the root of the drive the agent runs on.
// We deliberately don't pull in `path-browserify`.

const DRIVE = /^[A-Za-z]:/;

export function isAbsolute(p: string): boolean {
    return p.startsWith("/") || DRIVE.test(p);
}

// isRoot: there is nothing above p.
export function isRoot(p: string): boolean {
    return p === "" || p === "/" || /^[A-Za-z]:[\\/]*$/.test(p);
}

// split takes a path apart: its root ("/" or "C:\\") and the names below.
function split(p: string) {
    const drive = DRIVE.exec(p)?.[0];
    if (drive) return { root: drive + "\\", sep: "\\", names: p.slice(2).split(/[\\/]+/).filter(Boolean) };
    return { root: "/", sep: "/", names: p.split("/").filter(Boolean) };
}

// normalizePath is a path as someone typed it, without repeated or trailing
// separators.
export function normalizePath(p: string): string {
    const { root, sep, names } = split(p);
    return DRIVE.test(p) || p.startsWith("/") ? root + names.join(sep) : names.join(sep);
}

export function joinPath(dir: string, name: string): string {
    const { root, sep, names } = split(dir);
    return root + [...names, name].join(sep);
}

export function parentPath(p: string): string {
    const { root, sep, names } = split(p);
    return root + names.slice(0, -1).join(sep);
}

export function basePath(p: string): string {
    return split(p).names.at(-1) ?? "";
}

// splitCrumbs turns "/etc/nginx/conf.d" into:
//   [{ label: "/", path: "/" },
//    { label: "etc", path: "/etc" },
//    { label: "nginx", path: "/etc/nginx" },
//    { label: "conf.d", path: "/etc/nginx/conf.d" }]
// The root segment is always emitted so the breadcrumb can anchor home.
export function splitCrumbs(p: string): { label: string; path: string }[] {
    const { root, sep, names } = split(p);
    return [
        { label: root, path: root },
        ...names.map((label, i) => ({ label, path: root + names.slice(0, i + 1).join(sep) })),
    ];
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
