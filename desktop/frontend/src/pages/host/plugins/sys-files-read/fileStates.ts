import type { DataListItem } from "@/components/DataList";
import type { FileReview, FileState, FileVersion } from "@/lib/api";
import type { Tone } from "@/layout/theme";
import { formatBytes } from "@/lib/format";

import { formatModeDetail } from "../../files/paths";
import { locale, t, type TextKey, word } from "@/i18n";

export const REVIEW_TONE: Record<FileReview, Tone> = {
    open: "warning",
    accepted: "success",
    package: "neutral",
    undone: "neutral",
    superseded: "neutral",
    unwatched: "neutral",
    baseline: "neutral",
};

const time = (unix?: number) => (unix ? new Date(unix * 1000).toLocaleString(locale()) : undefined);
const exists = (s?: FileState): s is FileState => !!s && s.type !== "missing";
const ownerText = ({ uid, gid }: FileState) => {
    if (uid === undefined) return t("collected:facts.notReported");
    return gid === undefined ? t("collected:integrity.ownerNoGroup", { uid }) : t("collected:integrity.ownerIDs", { uid, gid });
};
const modeText = ({ mode, type }: FileState) =>
    mode === undefined && type === "link" ? undefined : formatModeDetail({ mode: mode ?? 0, isDir: type === "dir", isSymlink: type === "link" });

type Short = "type" | "target" | "owner" | "mode" | "content";

// short is what a change of it is called, for those that count as one.
const FIELDS: { label: TextKey; short?: Short; of: (s: FileState) => string | undefined }[] = [
    { label: "collected:facts.type", short: "type", of: (s) => word("collected:integrity.types", s.type) },
    { label: "collected:integrity.target", short: "target", of: (s) => s.target },
    { label: "collected:facts.owner", short: "owner", of: ownerText },
    { label: "collected:facts.mode", short: "mode", of: modeText },
    { label: "collected:facts.size", of: (s) => (s.type === "file" && !s.owner_only ? formatBytes(s.size ?? 0) : undefined) },
    { label: "collected:integrity.sha256", short: "content", of: (s) => s.sha256 },
    { label: "collected:integrity.mtime", of: (s) => time(s.mtime_unix) },
];

/** What is different from the accepted state, in a few words. */
export function whatChanged({ change, state, accepted }: Pick<FileVersion, "change" | "state" | "accepted">): string {
    if (!change) return t("collected:integrity.asFirstFound");
    if (!exists(state)) return t("collected:integrity.removed");
    if (!exists(accepted)) return t("collected:integrity.added");
    const fields = FIELDS.flatMap((f) => (f.short && f.of(state) !== f.of(accepted) ? [f.short] : []));
    // Who may not read files gets no hash, and nobody that of a private file.
    if (!fields.includes("content") && !state.sha256 && (state.size !== accepted.size || fields.length === 0)) fields.unshift("content");
    return t("collected:integrity.changed", { fields: fields.map((f) => t(`collected:integrity.fields.${f}`)).join(t("collected:separator")) });
}

/** The facts of the state, each with what was accepted where that differs. */
export function stateItems({ state, accepted }: Pick<FileVersion, "state" | "accepted">): DataListItem[] {
    if (!exists(state)) return [{ label: t("collected:facts.file"), value: t("collected:integrity.missing") }];
    return FIELDS.flatMap(({ label, of }) => {
        const now = of(state);
        const before = exists(accepted) ? of(accepted) : now;
        if (!now && !before) return [];
        const none = t("collected:facts.none");
        return [{ label: t(label), value: now === before ? now : `${before ?? none} → ${now ?? none}` }];
    });
}

