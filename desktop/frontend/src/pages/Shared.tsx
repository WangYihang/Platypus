import { Eye, Keyboard } from "lucide-react";
import { useEffect, useState } from "react";
import { Link, useParams, useSearchParams } from "react-router-dom";

import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import { type T, useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import { useCurrentProject } from "@/layout/ProjectShell";
import { hostHref } from "@/layout/nav";
import { ApiError } from "@/lib/apiError";
import { usePageTitle } from "@/lib/pageTitle";
import { useAccess } from "@/lib/useAccess";
import GuestTerminal from "@/share/GuestTerminal";
import { type Ended, NO_ACCESS } from "@/share/socket";
import { type About, type GuestState, useGuest } from "@/share/useGuest";

/** Shared is a terminal that somebody else has open. */
export default function Shared() {
    const { id = "" } = useParams();
    const [query] = useSearchParams();
    const uninvited = query.get("uninvited") === "true";
    // Another terminal is another page.
    return <SharedTerminal key={`${id} ${uninvited}`} id={id} uninvited={uninvited} />;
}

function SharedTerminal({ id, uninvited }: { id: string; uninvited: boolean }) {
    const t = useT();
    const project = useCurrentProject();
    const { screen, about, size, state, ended, ask, stop, redraw, type } = useGuest(project.id, id, uninvited);
    if (ended) return <Over why={ended} owner={about?.owner} uninvited={uninvited} hosts={`/projects/${project.slug}/hosts`} />;
    const types = state?.you === "types";
    return (
        <div className="flex h-full min-h-0 flex-col">
            <div className="flex shrink-0 flex-wrap items-center gap-x-3 gap-y-2 border-b px-4 py-2.5 text-sm md:px-8">
                {types ? <Keyboard className="size-4 shrink-0 text-info" /> : <Eye className="size-4 shrink-0 text-text-secondary" />}
                <Title about={about} state={state} />
                <div className="ml-auto flex gap-2">
                    {state && about && !state.barred && <Typing state={state} onAsk={ask} onStop={stop} />}
                    <Button size="sm" variant="outline" asChild>
                        <Link to={about ? hostHref(project.slug, about.host_id) : `/projects/${project.slug}/hosts`}>{t("share:guest.leave")}</Link>
                    </Button>
                </div>
            </div>
            <div className="min-h-0 flex-1 px-4 py-3 md:px-8">
                <GuestTerminal screenRef={screen} mayType={types} onType={type} onMissing={redraw} />
            </div>
            {about && size && (
                <p className="shrink-0 border-t px-4 py-2.5 text-xs text-text-secondary md:px-8">
                    {t("share:guest.size", { owner: about.owner, columns: size.columns, rows: size.rows })}
                    {t("common:space")}
                    {t(about.recorded === "on" ? "share:guest.recorded" : "share:guest.notRecorded")}
                </p>
            )}
        </div>
    );
}

/** Whose terminal it is, and what one does there. */
function Title({ about, state }: { about?: About; state?: GuestState }) {
    const t = useT();
    const { slug } = useCurrentProject();
    const heading = usePageTitle();
    return (
        <div className="min-w-0 flex-1 basis-60 break-words">
            <h1 ref={heading} className="inline font-medium">
                {about ? (
                    <Trans
                        k={about.container ? "share:guest.containerTitle" : "share:guest.title"}
                        values={{ owner: about.owner, container: about.container ?? "" }}
                        parts={{ host: <Link className="hover:underline" to={hostHref(slug, about.host_id)}>{about.host}</Link> }}
                    />
                ) : (
                    t("share:guest.untitled")
                )}
            </h1>
            <span role="status" className="text-text-secondary">
                {" · "}
                {state && about ? doing(t, state, about.owner) : t("share:guest.connecting")}
            </span>
        </div>
    );
}

/** The button to ask to type, or to give that back. */
function Typing({ state, onAsk, onStop }: { state: GuestState; onAsk: () => void; onStop: () => void }) {
    const t = useT();
    const access = useAccess(useCurrentProject().id);
    if (state.you !== "looks") {
        return <Button size="sm" variant="outline" onClick={onStop}>{t(state.you === "asks" ? "share:guest.withdraw" : "share:guest.stop")}</Button>;
    }
    const wait = state.ask_again_ms ?? 0;
    return <Ask key={wait} wait={wait} need={access.can("hosts:exec") ? undefined : access.need("hosts:exec")} onAsk={onAsk} />;
}

function doing(t: T, { you, typing, last, barred }: GuestState, owner: string): string {
    if (you === "types") return t("share:guest.types");
    if (you === "asks") return t("share:guest.asks", { owner });
    if (barred) return t("share:guest.barred");
    if (typing) return t("share:guest.otherTypes", { name: typing });
    if (last && last !== "stopped") return t(`share:guest.last.${last}`, { owner });
    return t("share:guest.looks");
}

/** wait is how long after a refusal the next request is dropped. */
function Ask({ wait, need, onAsk }: { wait: number; need?: string; onAsk: () => void }) {
    const t = useT();
    const [waiting, setWaiting] = useState(wait > 0);
    useEffect(() => {
        const timer = setTimeout(() => setWaiting(false), wait);
        return () => clearTimeout(timer);
    }, [wait]);
    return (
        <Button size="sm" variant="outline" disabled={waiting || !!need} title={need ?? (waiting ? t("share:guest.askLater") : undefined)} onClick={onAsk}>
            <Keyboard />
            {t("share:guest.ask")}
        </Button>
    );
}

const REASONS = ["ended", "unshared", "unseen", NO_ACCESS] as const;

function Over({ why, owner, uninvited, hosts }: { why: Ended; owner?: string; uninvited: boolean; hosts: string }) {
    const t = useT();
    const action = <Button size="sm" variant="outline" asChild><Link to={hosts}>{t("share:over.hosts")}</Link></Button>;
    if ("reason" in why) {
        const reason = REASONS.find((r) => r === why.reason) ?? "ended";
        return <StateView state="empty" title={t(`share:over.${reason}`, { owner: owner ?? "" })} description={reason === NO_ACCESS ? t("share:over.accessWhy") : undefined} action={action} />;
    }
    const status = why.error instanceof ApiError ? why.error.status : 0;
    if (status === 404) return <StateView state="empty" title={t("share:over.none")} description={t("share:over.noneWhy")} action={action} />;
    if (status === 409) return <StateView state="empty" title={t("share:over.refused")} description={t(uninvited ? "share:over.fullOrUnseen" : "share:over.full")} action={action} />;
    return <StateView state="error" what={t("share:guest.untitled")} error={why.error} />;
}
