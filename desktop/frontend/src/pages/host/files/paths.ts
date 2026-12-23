import type { FileEntryDTO } from "../../../platform/App.web";

// Paths of a host: with slashes, or on Windows from a drive ("C:\\Users").
// We deliberately don't pull in `path-browserify`.

const DRIVE = /^[A-Za-z]:/;

// DRIVES is what is above all drives of a Windows host. It is no path of the
// host: the browser lists the drives there.
export const DRIVES = "";

// isDrive: p is a drive itself, "C:" or "C:\\".
export function isDrive(p: string): boolean {
    return DRIVE.test(p) && split(p).names.length === 0;
}

// hasModes says whether the file at p has permissions such as rwxr-xr-x. On
// Windows the agent can only make them up.
export function hasModes(p: string): boolean {
    return !DRIVE.test(p);
}

export function isAbsolute(p: string): boolean {
    return p.startsWith("/") || DRIVE.test(p);
}

// isRoot: there is nothing above p.
export function isRoot(p: string): boolean {
    return p === DRIVES || p === "/";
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
    if (names.length === 0) return root === "/" ? root : DRIVES;
    return root + names.slice(0, -1).join(sep);
}

export function basePath(p: string): string {
    return split(p).names.at(-1) ?? "";
}

export interface PathCrumb {
    label: string;
    path: string;
    // What stands before it.
    sep: string;
}

// splitCrumbs turns "/etc/nginx" into "/", "etc" and "nginx", each with its
// path, and "C:\\Users" into the list of drives, "C:" and "Users".
export function splitCrumbs(p: string, drivesLabel: string): PathCrumb[] {
    const { root, sep, names } = split(p);
    const below = names.map((label, i) => ({ label, path: root + names.slice(0, i + 1).join(sep), sep }));
    if (root === "/" && p !== DRIVES) {
        // The root is a separator itself.
        return [{ label: root, path: root, sep: "" }, ...below.map((c, i) => (i === 0 ? { ...c, sep: "" } : c))];
    }
    const drives = { label: drivesLabel, path: DRIVES, sep: "" };
    return p === DRIVES ? [drives] : [drives, { label: root.slice(0, 2), path: root, sep: "›" }, ...below];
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
