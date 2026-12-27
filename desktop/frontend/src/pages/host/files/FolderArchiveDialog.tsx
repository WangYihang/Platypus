import { useState } from "react";

import Mono from "@/components/Mono";

import {
    ARCHIVE_FORMATS,
    ArchiveFormat,
    archiveLabel,
    suggestedArchiveFilename,
} from "./archive";
import FormDialog from "@/components/FormDialog";
import { Badge } from "@/components/ui/badge";
import Trans from "@/i18n/Trans";
import { useT } from "@/i18n";

interface Props {
    onClose: () => void;
    // Names of the entries being archived. Single folder → ["nginx"];
    // mixed selection → ["nginx", "config.json", ...]. The dialog
    // shows the names back so the user confirms what's being packed.
    names: string[];
    onConfirm: (format: ArchiveFormat, filename: string) => void | Promise<void>;
}

// Asks for the format when folders are downloaded, as the browser can only save one file.
// The agent builds the archive.
export default function FolderArchiveDialog({
    onClose,
    names,
    onConfirm,
}: Props) {
    const t = useT();
    const [format, setFormat] = useState<ArchiveFormat>("tar.gz");

    const filename = suggestedArchiveFilename(names, format);

    return (
        <FormDialog
            open
            onOpenChange={(open) => !open && onClose()}
            title={t("files:archive.title")}
            description={t("files:archive.text")}
            submitLabel={t("common:actions.download")}
            onSubmit={() => onConfirm(format, filename)}
        >
            <div className="grid gap-1 text-xs text-text-secondary">
                {t("files:archive.packaging")}
                <div className="flex max-h-24 flex-wrap gap-1 overflow-y-auto rounded-md border border-border p-2">
                    {names.map((n) => (
                        <Badge key={n} className="font-mono">
                            {n}
                        </Badge>
                    ))}
                </div>
            </div>
            <fieldset className="grid gap-2">
                <legend className="mb-1 text-xs text-text-secondary">{t("files:archive.format")}</legend>
                {ARCHIVE_FORMATS.map((f) => (
                    <label
                        key={f}
                        className="flex cursor-pointer items-center gap-2 rounded-md border border-border px-3 py-2 text-sm has-checked:border-border-strong has-checked:bg-surface-hover"
                    >
                        <input
                            type="radio"
                            name="archive-format"
                            value={f}
                            checked={format === f}
                            onChange={() => setFormat(f)}
                            // The accessible name is the bare format key.
                            aria-label={f}
                        />
                        {archiveLabel(f)}
                    </label>
                ))}
            </fieldset>
            <p className="text-xs text-text-secondary">
                <Trans k="files:archive.savedAs" parts={{ name: <Mono>{filename}</Mono> }} />
            </p>
        </FormDialog>
    );
}
