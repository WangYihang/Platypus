import { Alert } from "@/components/ui/alert";
import type { AccessChange } from "@/lib/hostLimit";
import { roleName, useProjectRoles } from "@/lib/useRoles";
import { useT } from "@/i18n";

// AccessChanges says who gets and who loses hosts when the tag key changes on
// them. one: it is about a single host.
export default function AccessChanges({ projectID, tag, changes, one = false }: { projectID: string; tag: string; changes: readonly AccessChange[]; one?: boolean }) {
    const t = useT();
    const { data: roles } = useProjectRoles(changes.length > 0 ? projectID : "");
    if (changes.length === 0) return null;
    return (
        <Alert tone="warning" title={t("common:tagAccess.decides", { key: tag })}>
            <ul className="mt-1 grid max-h-60 gap-1 overflow-y-auto">
                {changes.flatMap(({ member, gains, loses }) => {
                    const who = { user: member.username, role: roleName(roles, member.role) };
                    return [
                        gains > 0 && <li key={`${member.user_id}+`}>{one ? t("common:tagAccess.gains", who) : t("common:tagAccess.gainsMany", { ...who, count: gains })}</li>,
                        loses > 0 && <li key={`${member.user_id}-`}>{one ? t("common:tagAccess.loses", who) : t("common:tagAccess.losesMany", { ...who, count: loses })}</li>,
                    ];
                })}
            </ul>
        </Alert>
    );
}
