import { type ReactNode, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";

import ConfirmDialog from "@/components/ConfirmDialog";
import { Alert } from "@/components/ui/alert";
import { joinKeysMadeBy, listDisplays, listProjects } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";

interface Person {
    id: string;
    username: string;
}

/** What of a person a change of their access concerns. */
interface Theirs {
    /** Displays on walls that go dark: their links end with the access. */
    displays: string[];
    /** Join keys that stay good (#680): images may need them. */
    keys: string[];
}

const displaysOf = (projectID: string) => ({ queryKey: qk.displays(projectID), queryFn: () => listDisplays(projectID) });
const keysOf = (projectID: string, person: Person) => ({ queryKey: qk.joinKeysMadeBy(projectID, person.id), queryFn: () => joinKeysMadeBy(projectID, person.id) });

type Displays = Awaited<ReturnType<typeof listDisplays>>;
type Keys = Awaited<ReturnType<typeof joinKeysMadeBy>>;

// Who may not see the displays or the keys is not told about them.
const theirs = (person: Person, displays: Displays = [], keys: Keys = []): Theirs => ({
    displays: displays.filter((d) => d.made_by_id === person.id).map((d) => d.name),
    keys: keys.map((k) => k.description || k.key_id),
});

/** AccessEnds says, before a change that takes the project from somebody, which
 *  displays go dark with it, and which join keys of theirs stay good. */
export default function AccessEnds({ projectID, person }: { projectID: string; person: Person }) {
    const { data: displays } = useQuery(displaysOf(projectID));
    const { data: keys } = useQuery(keysOf(projectID, person));
    return <Warnings projectID={projectID} what={theirs(person, displays, keys)} user={person.username} />;
}

function Warnings({ projectID, what: { displays, keys }, user }: { projectID: string; what: Theirs; user: string }) {
    const t = useT();
    const comma = t("common:listComma");
    return (
        <>
            {displays.length > 0 && (
                <Alert tone="warning" data-testid="displays-end">
                    {t("common:displaysEnd.which", { count: displays.length, names: displays.join(comma), user })}
                </Alert>
            )}
            {keys.length > 0 && <KeysStay projectID={projectID} names={keys.join(comma)} count={keys.length} user={user} />}
        </>
    );
}

function KeysStay({ projectID, ...values }: { projectID: string; names: string; count: number; user: string }) {
    const { data: projects } = useQuery({ queryKey: qk.projects(), queryFn: listProjects });
    const slug = projects?.find((p) => p.id === projectID)?.slug;
    return (
        <Alert tone="warning" data-testid="keys-stay">
            <Trans k="common:keysStay.which" values={values} parts={{ to: slug ? <Link to={`/projects/${slug}/hosts/enrollment/join-keys`} className="underline underline-offset-2" /> : <span /> }} />
        </Alert>
    );
}

interface Asked {
    projectID: string;
    what: Theirs;
    user: string;
    label: string;
    change: () => Promise<void>;
}

/** What the change takes away. */
interface Lost {
    displays: boolean;
    enrolls: boolean;
}

/** useAccessEnds is for a change that is made without a dialog: ask makes it at
 *  once, or after a confirmation if there is something to say. dialog has to be shown. */
export function useAccessEnds(): { ask: (projectID: string, person: Person, label: string, lost: Lost, change: () => Promise<void>) => Promise<void>; dialog: ReactNode } {
    const t = useT();
    const queryClient = useQueryClient();
    const [asked, setAsked] = useState<Asked | null>(null);
    return {
        ask: async (projectID, person, label, lost, change) => {
            const [displays, keys] = await Promise.all([
                lost.displays ? queryClient.fetchQuery(displaysOf(projectID)).catch(() => []) : [],
                lost.enrolls ? queryClient.fetchQuery(keysOf(projectID, person)).catch(() => []) : [],
            ]);
            const what = theirs(person, displays, keys);
            if (what.displays.length + what.keys.length === 0) return change();
            setAsked({ projectID, what, user: person.username, label, change });
        },
        dialog: asked && (
            <ConfirmDialog
                open
                onOpenChange={(open) => !open && setAsked(null)}
                title={asked.what.displays.length > 0 ? t("common:displaysEnd.title", { count: asked.what.displays.length }) : t("common:keysStay.title", { count: asked.what.keys.length })}
                confirmLabel={asked.label}
                destructive
                onConfirm={asked.change}
            >
                <Warnings projectID={asked.projectID} what={asked.what} user={asked.user} />
            </ConfirmDialog>
        ),
    };
}
