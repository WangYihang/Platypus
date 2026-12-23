// The archive formats, in the order of the dialog, with extension, MIME type and label. The
// ids are those of the server's `format`.

import { t } from "@/i18n";
import { only } from "@/lib/list";

export type ArchiveFormat = "tar" | "tar.gz";

export const ARCHIVE_FORMATS: readonly ArchiveFormat[] = [
    "tar.gz",
    "tar",
] as const;

export function archiveExtension(format: ArchiveFormat): string {
    switch (format) {
        case "tar":
            return ".tar";
        case "tar.gz":
            return ".tar.gz";
    }
}

export function archiveMimeType(format: ArchiveFormat): string {
    switch (format) {
        case "tar":
            return "application/x-tar";
        case "tar.gz":
            return "application/gzip";
    }
}

export function archiveLabel(format: ArchiveFormat): string {
    switch (format) {
        case "tar":
            return t("files:archive.tar");
        case "tar.gz":
            return t("files:archive.targz");
    }
}

// suggestedArchiveFilename names the saved archive without trying to
// be clever. A single-folder selection becomes "<folder>.tar.gz"; an
// empty / root path becomes "archive.tar.gz"; multiple selections —
// where pretending to be one folder would lie — become
// "selection.tar.gz".
export function suggestedArchiveFilename(
    name: string | string[],
    format: ArchiveFormat,
): string {
    const ext = archiveExtension(format);
    if (Array.isArray(name)) {
        const one = only(name);
        return one === undefined ? `selection${ext}` : suggestedArchiveFilename(one, format);
    }
    const trimmed = name.replace(/[\\/]+$/, "");
    if (!trimmed) return `archive${ext}`;
    return `${trimmed}${ext}`;
}
