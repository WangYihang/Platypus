import { type ReactNode, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import ConfirmDialog from "@/components/ConfirmDialog";
import { Alert } from "@/components/ui/alert";
import { listDisplays } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { useT } from "@/i18n";

interface Person {
    id: string;
    username: string;
}

const displaysOf = (projectID: string) => ({ queryKey: qk.displays(projectID), queryFn: () => listDisplays(projectID) });

/** DisplaysEnd says, before a change that takes the project from somebody, which
 *  displays on walls go dark with it: those whose links they made. */
export default function DisplaysEnd({ projectID, person }: { projectID: string; person: Person }) {
    const { data } = useQuery(displaysOf(projectID));
    const names = data?.filter((d) => d.made_by_id === person.id).map((d) => d.name) ?? [];
    return names.length > 0 && <Warning names={names} user={person.username} />;
}

function Warning({ names, user }: { names: string[]; user: string }) {
    const t = useT();
    return (
        <Alert tone="warning" data-testid="displays-end">
            {t("common:displaysEnd.which", { count: names.length, names: names.join(t("common:listComma")), user })}
        </Alert>
    );
}

interface Asked {
    names: string[];
    user: string;
    label: string;
    change: () => Promise<void>;
}

/** useDisplaysEnd is for a change that is made without a dialog: ask makes it at
 *  once, or after a confirmation if displays go dark. dialog has to be shown. */
export function useDisplaysEnd(): { ask: (projectID: string, person: Person, label: string, change: () => Promise<void>) => Promise<void>; dialog: ReactNode } {
    const t = useT();
    const queryClient = useQueryClient();
    const [asked, setAsked] = useState<Asked | null>(null);
    return {
        ask: async (projectID, person, label, change) => {
            // Who may not see the displays is not told about them.
            const displays = await queryClient.fetchQuery(displaysOf(projectID)).catch(() => []);
            const names = displays.filter((d) => d.made_by_id === person.id).map((d) => d.name);
            if (names.length === 0) return change();
            setAsked({ names, user: person.username, label, change });
        },
        dialog: asked && (
            <ConfirmDialog
                open
                onOpenChange={(open) => !open && setAsked(null)}
                title={t("common:displaysEnd.title", { count: asked.names.length })}
                confirmLabel={asked.label}
                destructive
                onConfirm={asked.change}
            >
                <Warning names={asked.names} user={asked.user} />
            </ConfirmDialog>
        ),
    };
}
