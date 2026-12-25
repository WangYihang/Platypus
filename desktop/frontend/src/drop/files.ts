import { t } from "@/i18n";

/** The server's limit for rz is the same. */
export const MAX_FILES = 1000;

/** A file that was dropped, or chosen. */
export interface DroppedFile {
    file: File;
    /** With the folders that were dropped, as in "photos/cat.jpg". */
    name: string;
}

/** What was dropped or chosen. */
export interface Dropped {
    files: DroppedFile[];
    /** How many folders had nothing in them. The browser does not say that a folder has symbolic links. */
    empty: number;
}

export const isFileDrag = (e: { dataTransfer: DataTransfer | null }) => Array.from(e.dataTransfer?.types ?? []).includes("Files");

export const chosenFiles = (files: Iterable<File>): Dropped => limited(Array.from(files, (file) => ({ file, name: file.name })), 0);

function limited(files: DroppedFile[], empty: number): Dropped {
    if (files.length > MAX_FILES) throw new Error(t("drop:error.tooMany", { n: MAX_FILES }));
    if (!files.length) throw new Error(t("drop:error.empty"));
    return { files, empty };
}

/** The files of a drop, also those in folders. Call it in the event: the browser
 *  forgets the drop afterwards. Folders without a file are left out. */
export function droppedFiles(data: DataTransfer): Promise<Dropped> {
    // What another program hands over, such as an attachment of a mail, has no entry.
    const dropped = Array.from(data.items ?? [], (item) => (item.kind === "file" ? (item.webkitGetAsEntry?.() ?? item.getAsFile()) : null)).filter((d) => d !== null);
    const plain = Array.from(data.files ?? []);
    return walk(dropped.length ? dropped : plain);
}

async function walk(dropped: (FileSystemEntry | File)[]): Promise<Dropped> {
    const found: DroppedFile[] = [];
    let empty = 0;
    const left = dropped.map((entry) => ({ entry, name: entry.name })).reverse();
    for (let next = left.pop(); next; next = left.pop()) {
        const { entry, name } = next;
        try {
            if (entry instanceof File) {
                found.push({ name, file: entry });
            } else if (entry.isDirectory) {
                const inside = await listed(entry as FileSystemDirectoryEntry);
                if (!inside.length) empty++;
                left.push(...inside.map((e) => ({ entry: e, name: `${name}/${e.name}` })).reverse());
            } else {
                found.push({ name, file: await new Promise<File>((yes, no) => (entry as FileSystemFileEntry).file(yes, no)) });
            }
        } catch (e) {
            throw new Error(t("drop:error.unreadable", { error: `${name}: ${e instanceof Error ? e.message : String(e)}` }), { cause: e });
        }
        if (found.length > MAX_FILES) break;
    }
    return limited(found, empty);
}

/** All in a folder: the browser gives at most 100 at a time. */
async function listed(folder: FileSystemDirectoryEntry): Promise<FileSystemEntry[]> {
    const reader = folder.createReader();
    const all: FileSystemEntry[] = [];
    for (;;) {
        const some = await new Promise<FileSystemEntry[]>((yes, no) => reader.readEntries(yes, no));
        if (!some.length) return all.sort((a, b) => a.name.localeCompare(b.name));
        all.push(...some);
        if (all.length > 10 * MAX_FILES) throw new Error(t("drop:error.tooMany", { n: MAX_FILES }));
    }
}
