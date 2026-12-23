import type { DataListItem } from "@/components/DataList";
import type { FileReview, FileState, FileVersion } from "@/lib/api";
import type { Tone } from "@/layout/theme";
import { formatBytes } from "@/lib/format";

import { formatModeDetail } from "../../files/paths";

const TYPE: Record<string, string> = { file: "File", dir: "Directory", link: "Link", other: "Special file" };

export const REVIEW: Record<FileReview, { label: string; tone: Tone }> = {
    open: { label: "To review", tone: "warning" },
    accepted: { label: "Accepted", tone: "success" },
    package: { label: "From a package", tone: "neutral" },
    undone: { label: "Undone", tone: "neutral" },
    superseded: { label: "Changed again", tone: "neutral" },
    unwatched: { label: "No longer watched", tone: "neutral" },
    baseline: { label: "First scan", tone: "neutral" },
};

const time = (unix?: number) => (unix ? new Date(unix * 1000).toLocaleString() : undefined);
const exists = (s?: FileState): s is FileState => !!s && s.type !== "missing";
const ownerText = ({ uid, gid }: FileState) => (uid === undefined ? "Not reported" : `uid ${uid}, gid ${gid ?? "not reported"}`);
const modeText = ({ mode, type }: FileState) =>
    mode === undefined && type === "link" ? undefined : formatModeDetail({ mode: mode ?? 0, isDir: type === "dir", isSymlink: type === "link" });

const FIELDS: { label: string; short: string; of: (s: FileState) => string | undefined }[] = [
    { label: "Type", short: "type", of: (s) => TYPE[s.type] ?? s.type },
    { label: "Points to", short: "target", of: (s) => s.target },
    { label: "Owner", short: "owner", of: ownerText },
    { label: "Mode", short: "mode", of: modeText },
    { label: "Size", short: "size", of: (s) => (s.type === "file" && !s.owner_only ? formatBytes(s.size ?? 0) : undefined) },
    { label: "SHA-256", short: "content", of: (s) => s.sha256 },
    { label: "Changed, says the host", short: "", of: (s) => time(s.mtime_unix) },
];

/** What is different from the accepted state, in a few words. */
export function whatChanged({ change, state, accepted }: Pick<FileVersion, "change" | "state" | "accepted">): string {
    if (!change) return "As the first scan found it";
    if (!exists(state)) return "Removed";
    if (!exists(accepted)) return "Added";
    const fields = FIELDS.filter((f) => f.short && f.short !== "size" && f.of(state) !== f.of(accepted)).map((f) => f.short);
    // Who may not read files gets no hash, and nobody that of a private file.
    if (!fields.includes("content") && !state.sha256 && (state.size !== accepted.size || fields.length === 0)) fields.unshift("content");
    return `Changed: ${fields.join(", ")}`;
}

/** The facts of the state, each with what was accepted where that differs. */
export function stateItems({ state, accepted }: Pick<FileVersion, "state" | "accepted">): DataListItem[] {
    if (!exists(state)) return [{ label: "File", value: "Does not exist" }];
    return FIELDS.flatMap(({ label, of }) => {
        const now = of(state);
        const before = exists(accepted) ? of(accepted) : now;
        if (!now && !before) return [];
        return [{ label, value: now === before ? now : `${before ?? "None"} → ${now ?? "None"}` }];
    });
}

// Why there are no lines to show.
export const NO_LINES: Record<string, string> = {
    private: "This is a password file or a private key. Its content stays on the host.",
    owner_only: "Only the owner and the mode of this file are watched.",
    too_large: "The file is larger than 256 KB, so its content is not kept.",
    not_kept: "The content of this version is not kept: the file changes very often, or could not be read.",
    binary: "The file is not text.",
    same_content: "The content is the same.",
    none: "There is no content to compare.",
};
