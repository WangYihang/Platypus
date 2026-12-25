import type { T } from "@/i18n";

/** The end of the name of a deleted person (internal/storage/deleted_users.go). */
const DELETED = / \(deleted [0-9a-f]{8}\)$/i;

/** The name of somebody in the history, with "(deleted)" in the user's language;
    without a name, `nobody`. */
export function personName(t: T, name: string | undefined, nobody = t("common:deletedUser")): string {
    if (!name) return nobody;
    return DELETED.test(name) ? t("common:deletedPerson", { name: name.replace(DELETED, "") }) : name;
}
