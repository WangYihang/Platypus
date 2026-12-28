import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";

import { type HostTag, type ProjectMember, listProjectMembers } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import type { Access } from "@/lib/permissions";
import { useAccess } from "@/lib/useAccess";
import { type T, t } from "@/i18n";

// A member can be limited to the hosts that have all of some tags, each "key"
// or "key=value" (#612).

/** The hosts of a member. Limited without tags: the caller may not know them. */
export type HostLimit = Pick<ProjectMember, "limited" | "host_tags">;

/** "All hosts", or which. */
export function limitText(t: T, { limited, host_tags: tags }: HostLimit): string {
    if (!limited) return t("common:hostLimit.all");
    return tags?.length ? t("common:hostLimit.only", { tags: tags.join(t("common:listComma")) }) : t("common:hostLimit.some");
}

/** Why a member who is limited to some tags sees no host at all. */
export const noneInLimit = ({ hostTags }: Pick<Access, "hostTags">) =>
    hostTags.length > 0 ? { title: t("common:hostLimit.mine"), description: t("common:hostLimit.mineWhy", { tags: hostTags.join(t("common:listComma")) }) } : undefined;

const meets = (tags: readonly HostTag[], limit: readonly string[]) =>
    limit.every((want) => {
        const at = want.indexOf("=");
        const [key, value] = at < 0 ? [want, ""] : [want.slice(0, at), want.slice(at + 1)];
        return tags.some((tag) => tag.key === key && (!value || (tag.value ?? "") === value));
    });

/** The tags of a host before and after a change. */
export interface TagChange {
    before: readonly HostTag[];
    after: readonly HostTag[];
}

/** The change that gives a host the tag key, or with null takes it away. */
export function withTag(tags: readonly HostTag[], key: string, value: string | null): TagChange {
    const others = tags.filter((tag) => tag.key !== key);
    return { before: tags, after: value === null ? others : [...others, { key, value }] };
}

/** How many hosts a member gets and loses with a change of tags. */
export interface AccessChange {
    member: ProjectMember;
    gains: number;
    loses: number;
}

export function accessChanges(members: readonly ProjectMember[], hosts: readonly TagChange[]): AccessChange[] {
    return members
        .map((member) => {
            const limit = member.host_tags ?? [];
            const count = (from: keyof TagChange, to: keyof TagChange) => hosts.filter((h) => !meets(h[from], limit) && meets(h[to], limit)).length;
            return { member, gains: count("before", "after"), loses: count("after", "before") };
        })
        .filter((c) => c.gains + c.loses > 0);
}

export const membersQuery = (projectID: string) => ({ queryKey: qk.members(projectID), queryFn: () => listProjectMembers(projectID) });

/** Who gets and loses which hosts; for whoever may change such tags. */
export function useAccessChanges(projectID: string, hosts: readonly TagChange[]) {
    const { can } = useAccess(projectID);
    const { data, error } = useQuery({ ...membersQuery(projectID), enabled: can("projects:settings") && hosts.length > 0 });
    return { changes: useMemo(() => accessChanges(data ?? [], hosts), [data, hosts]), error };
}
