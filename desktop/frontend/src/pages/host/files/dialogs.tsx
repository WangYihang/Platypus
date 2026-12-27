import { useState } from "react";

import { only } from "@/lib/list";
import { useResetOnOpen } from "@/lib/useOnValueChange";

import FormDialog from "../../../components/FormDialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

import { formatModeOctal } from "./paths";
import type { FileEntryDTO } from "../../../platform/App.web";
import ConfirmDialog from "@/components/ConfirmDialog";
import { type T, useT } from "@/i18n";

interface BaseProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
}

interface NewFolderProps extends BaseProps {
    parentPath: string;
    onConfirm: (folderName: string) => Promise<void>;
}

interface NewFileProps extends BaseProps {
    parentPath: string;
    onConfirm: (fileName: string) => Promise<void>;
}

export function NewFileDialog({ open, onOpenChange, parentPath, onConfirm }: NewFileProps) {
    const t = useT();
    const [name, setName] = useState("");

    useResetOnOpen(open, () => setName(""));

    return (
        <FormDialog
            open={open}
            onOpenChange={onOpenChange}
            title={t("files:actions.newFile")}
            description={t("files:dialog.newFile", { parent: parentPath })}
            submitLabel={t("common:actions.create")}
            submitDisabled={!name.trim()}
            onSubmit={async (here) => {
                await onConfirm(name.trim());
                if (here()) onOpenChange(false);
            }}
        >
            <Label htmlFor="new-file-name">{t("files:dialog.fileName")}</Label>
            <Input
                id="new-file-name"
                autoFocus
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="notes.txt"
            />
        </FormDialog>
    );
}

export function NewFolderDialog({ open, onOpenChange, parentPath, onConfirm }: NewFolderProps) {
    const t = useT();
    const [name, setName] = useState("");

    useResetOnOpen(open, () => setName(""));

    return (
        <FormDialog
            open={open}
            onOpenChange={onOpenChange}
            title={t("files:actions.newFolder")}
            description={t("files:dialog.newFolder", { parent: parentPath })}
            submitLabel={t("common:actions.create")}
            submitDisabled={!name.trim()}
            onSubmit={async (here) => {
                await onConfirm(name.trim());
                if (here()) onOpenChange(false);
            }}
        >
            <Label htmlFor="new-folder-name">{t("files:dialog.folderName")}</Label>
            <Input
                id="new-folder-name"
                autoFocus
                value={name}
                onChange={(e) => setName(e.target.value)}
                // i18n-ignore: a file name
                placeholder="scripts"
            />
        </FormDialog>
    );
}

interface RenameProps extends BaseProps {
    entry: FileEntryDTO | null;
    onConfirm: (newName: string) => Promise<void>;
}

export function RenameDialog({ open, onOpenChange, entry, onConfirm }: RenameProps) {
    const t = useT();
    const [name, setName] = useState("");

    useResetOnOpen(open, () => setName(entry?.name ?? ""));

    return (
        <FormDialog
            open={open}
            onOpenChange={onOpenChange}
            title={t("common:actions.rename")}
            about={entry?.name}
            description={t("files:dialog.rename", { name: entry?.name ?? "—" })}
            submitLabel={t("common:actions.rename")}
            submitDisabled={!name.trim() || name === entry?.name}
            onSubmit={async (here) => {
                await onConfirm(name.trim());
                if (here()) onOpenChange(false);
            }}
        >
            <Label htmlFor="rename-input">{t("files:dialog.newName")}</Label>
            <Input
                id="rename-input"
                autoFocus
                value={name}
                onChange={(e) => setName(e.target.value)}
            />
        </FormDialog>
    );
}

interface ChmodProps extends BaseProps {
    entry: FileEntryDTO | null;
    onConfirm: (octalMode: number) => Promise<void>;
}

// chmodNotes is what the dialog has to say about the permissions now
// (null: not known) and the value entered.
function chmodNotes(t: T, current: number | null, isLink: boolean, asksSpecial: boolean): string[] {
    const notes: string[] = [];
    if (current !== null && current > 0o777) {
        notes.push(
            t("files:dialog.chmod.removesSpecial", { mode: formatModeOctal(current) }),
        );
    } else if (asksSpecial) {
        notes.push(t("files:dialog.chmod.noSpecial"));
    }
    if (isLink) notes.push(t("files:dialog.chmod.link"));
    else if (current === null) notes.push(t("files:dialog.chmod.unknown"));
    return notes;
}

export function ChmodDialog({ open, onOpenChange, entry, onConfirm }: ChmodProps) {
    const t = useT();
    const [mode, setMode] = useState("");
    const [error, setError] = useState<string | null>(null);
    // chmod follows a link, and the link's own mode is not its target's.
    const isLink = entry?.isSymlink ?? false;
    const current = isLink ? null : (entry?.mode ?? null);
    // The agent sets the nine rwx bits only.
    const asksSpecial = /^[1-7][0-7]{3}$/.test(mode);
    const unchanged = current !== null && parseInt(mode, 8) === current;

    useResetOnOpen(open, () => {
        setMode(current === null ? "" : formatModeOctal(current));
        setError(null);
    });

    return (
        <FormDialog
            open={open}
            onOpenChange={onOpenChange}
            title={t("files:dialog.chmod.title")}
            about={entry?.name}
            description={t("files:dialog.chmod.text", { name: entry?.name ?? "—" })}
            submitLabel={t("files:actions.apply")}
            submitDisabled={!mode || asksSpecial || unchanged}
            onSubmit={async (here) => {
                const parsed = parseInt(mode, 8);
                if (!/^[0-7]{3,4}$/.test(mode) || Number.isNaN(parsed)) {
                    setError(t("files:dialog.chmod.invalid"));
                    // Throw so FormDialog's `submitting` flag clears via the
                    // try/finally without proceeding past onConfirm.
                    throw new Error("invalid mode");
                }
                setError(null);
                await onConfirm(parsed);
                if (here()) onOpenChange(false);
            }}
        >
            <Label htmlFor="chmod-input">{t("files:dialog.chmod.mode")}</Label>
            <Input
                id="chmod-input"
                autoFocus
                value={mode}
                onChange={(e) => setMode(e.target.value)}
                placeholder="644"
            />
            {chmodNotes(t, current, isLink, asksSpecial).map((note) => (
                <p key={note} className="text-sm text-muted-foreground">
                    {note}
                </p>
            ))}
            {error && <p className="text-sm text-danger">{error}</p>}
        </FormDialog>
    );
}

interface DeleteConfirmProps extends BaseProps {
    entries: FileEntryDTO[];
    onConfirm: () => Promise<void>;
}

export function DeleteConfirmDialog({ open, onOpenChange, entries, onConfirm }: DeleteConfirmProps) {
    const t = useT();
    const hasDir = entries.some((e) => e.isDir);
    const one = only(entries);

    return (
        <ConfirmDialog
            open={open}
            onOpenChange={onOpenChange}
            title={
                one
                    ? t("files:dialog.delete.one", { name: one.name })
                    : t("files:dialog.delete.many", { count: entries.length })
            }
            description={
                hasDir
                    ? t("files:dialog.delete.recursive")
                    : t("files:dialog.delete.final")
            }
            confirmLabel={t("common:actions.delete")}
            destructive
            onConfirm={onConfirm}
        />
    );
}
