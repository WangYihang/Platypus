import { useState } from "react";

import { useResetOnOpen } from "@/lib/useOnValueChange";

import FormDialog from "../../../components/FormDialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

import { formatModeOctal } from "./paths";
import type { FileEntryDTO } from "../../../platform/App.web";
import ConfirmDialog from "@/components/ConfirmDialog";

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
    const [name, setName] = useState("");

    useResetOnOpen(open, () => setName(""));

    return (
        <FormDialog
            open={open}
            onOpenChange={onOpenChange}
            title="New file"
            description={`Create an empty file inside ${parentPath}. You can edit it after it's created.`}
            submitLabel="Create"
            submitDisabled={!name.trim()}
            onSubmit={async () => {
                await onConfirm(name.trim());
                onOpenChange(false);
            }}
        >
            <Label htmlFor="new-file-name">File name</Label>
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
    const [name, setName] = useState("");

    useResetOnOpen(open, () => setName(""));

    return (
        <FormDialog
            open={open}
            onOpenChange={onOpenChange}
            title="New folder"
            description={`Create a directory inside ${parentPath}.`}
            submitLabel="Create"
            submitDisabled={!name.trim()}
            onSubmit={async () => {
                await onConfirm(name.trim());
                onOpenChange(false);
            }}
        >
            <Label htmlFor="new-folder-name">Folder name</Label>
            <Input
                id="new-folder-name"
                autoFocus
                value={name}
                onChange={(e) => setName(e.target.value)}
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
    const [name, setName] = useState("");

    useResetOnOpen(open, () => setName(entry?.name ?? ""));

    return (
        <FormDialog
            open={open}
            onOpenChange={onOpenChange}
            title="Rename"
            description={`Rename ${entry?.name ?? "—"} (cross-filesystem moves may fail with EXDEV).`}
            submitLabel="Rename"
            submitDisabled={!name.trim() || name === entry?.name}
            onSubmit={async () => {
                await onConfirm(name.trim());
                onOpenChange(false);
            }}
        >
            <Label htmlFor="rename-input">New name</Label>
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
function chmodNotes(current: number | null, isLink: boolean, asksSpecial: boolean): string[] {
    const notes: string[] = [];
    if (current !== null && current > 0o777) {
        notes.push(
            `Setuid, setgid and sticky cannot be set here. Saving removes them (now ${formatModeOctal(current)}).`,
        );
    } else if (asksSpecial) {
        notes.push("Setuid, setgid and sticky cannot be set here.");
    }
    if (isLink) notes.push("This changes the file the link points to. Its current permissions are not known.");
    else if (current === null) notes.push("The current permissions are not known.");
    return notes;
}

export function ChmodDialog({ open, onOpenChange, entry, onConfirm }: ChmodProps) {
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
            title="Change mode"
            description={`Set octal permissions for ${
                entry?.name ?? "—"
            } (e.g. 644 for rw-r--r--). On Windows only the owner-write bit is meaningful.`}
            submitLabel="Apply"
            submitDisabled={!mode || asksSpecial || unchanged}
            onSubmit={async () => {
                const parsed = parseInt(mode, 8);
                if (!/^[0-7]{3,4}$/.test(mode) || Number.isNaN(parsed)) {
                    setError("Mode must be 3 or 4 octal digits (e.g. 644 or 0755)");
                    // Throw so FormDialog's `submitting` flag clears via the
                    // try/finally without proceeding past onConfirm.
                    throw new Error("invalid mode");
                }
                setError(null);
                await onConfirm(parsed);
                onOpenChange(false);
            }}
        >
            <Label htmlFor="chmod-input">Octal mode</Label>
            <Input
                id="chmod-input"
                autoFocus
                value={mode}
                onChange={(e) => setMode(e.target.value)}
                placeholder="644"
            />
            {chmodNotes(current, isLink, asksSpecial).map((note) => (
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
    const hasDir = entries.some((e) => e.isDir);

    return (
        <ConfirmDialog
            open={open}
            onOpenChange={onOpenChange}
            title={`Delete ${
                entries.length === 1 ? entries[0].name : `${entries.length} items`
            }?`}
            description={
                hasDir
                    ? "Directories will be removed recursively. This cannot be undone."
                    : "This cannot be undone."
            }
            confirmLabel="Delete"
            destructive
            onConfirm={onConfirm}
        />
    );
}
