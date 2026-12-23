import type { TextKey } from "@/i18n";

import { joinPath } from "./paths";

// The trash is a folder on the host, /tmp/.platypus-trash, to which entries are renamed:
// the agent has no trash. Every user can write there, and we do not know the home. It is
// lost at a reboot, which the UI says, and a rename from another file system fails with
// EXDEV.

//
// Windows has no /tmp, and a rename does not leave a drive: there the
// trash is a folder on the drive itself, and nothing clears it.

export function trashRootFor(dir: string): string {
    const drive = /^[A-Za-z]:/.exec(dir)?.[0];
    return drive ? `${drive}\\.platypus-trash` : "/tmp/.platypus-trash";
}

// trashHintKey is the text that explains a trash: a reboot clears only /tmp.
export function trashHintKey(trash: string): TextKey {
    return trash.startsWith("/tmp/") ? "files:view.trashHint" : "files:view.trashHintDrive";
}

// trashTargetPath builds a destination in the trash for an entry
// of dir. We prefix with a millisecond timestamp so recovering an old
// version of a file the user trashed twice is still possible — and
// so the rename never collides with a previous trash entry.
export function trashTargetPath(dir: string, entryName: string, now: number = Date.now()): string {
    // Strip path separators just in case (callers should pass a
    // basename) so a malicious filename can't escape the trash dir.
    const safeName = entryName.replace(/[\\/]/g, "_");
    return joinPath(trashRootFor(dir), `${now}-${safeName}`);
}
