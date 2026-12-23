// Member-removal warnings for ProjectMembers. Pure data so it can be
// unit-tested without touching the React tree. The dialog renders the
// returned string (when non-null) above the standard description.

import { t } from "@/i18n";

interface RemovalContext {
    memberCount: number;
    isProjectAdmin: boolean;
}

// memberRemovalWarning surfaces extra context for the more jarring
// removal cases: zero-member projects, and losing the last project
// admin. Ordinary removals (operator/viewer with siblings) need no
// extra copy — the existing description already explains the impact.
export function memberRemovalWarning({
    memberCount,
    isProjectAdmin,
}: RemovalContext): string | null {
    if (memberCount <= 1) {
        return t("settings:members.remove.last");
    }
    if (isProjectAdmin) {
        return t("settings:members.remove.admin");
    }
    return null;
}
