import { useEffect, useRef, useState } from "react";
import { createPath, type Location, matchPath, useBlocker } from "react-router-dom";

import ConfirmDialog from "@/components/ConfirmDialog";
import { type Unsaved, unsavedNow, useQuestion } from "@/components/unsaved";
import { actionRuns } from "@/components/useAction";
import { useHostTabs } from "@/hosttabs/tabs";
import { t, useT } from "@/i18n";

/** For the navigation of the page itself after it has saved. */
export const SAVED = { state: { saved: true } };

const hostIn = (at: Location) => matchPath("/projects/:slug/hosts/:id/:view", at.pathname)?.params.id;
const fileIn = (at: Location) => new URLSearchParams(at.search).get("file");
/** The pages without ProjectShell, which has the pages of the hosts. */
const OUTSIDE = /^\/(login|link|display|onboarding)\b|\/screen$/;

/** Whether the page of a host stays: it has a tab, or is still the open one and does not go to another file. */
function stays(host: string, from: Location, to: Location) {
    if (OUTSIDE.test(to.pathname)) return false;
    if (hostIn(to) === host) return !fileIn(to) || (hostIn(from) === host && fileIn(to) === fileIn(from));
    return useHostTabs.getState().tabs.some((tab) => tab.id === host);
}

/** What is lost on the way. */
function lost(from: Location, to: Location, back: boolean): Unsaved[] {
    // As when something opens over the page: it stays.
    if (createPath(from) === createPath(to)) return [];
    // Back goes to an old entry, whose state says nothing about now.
    const saved = !back && !!(to.state as { saved?: boolean } | null)?.saved;
    return unsavedNow().filter((u) => {
        // A dialog lets nobody click elsewhere: without Back it is its own code that goes on.
        if (u.close) return back || (!saved && !actionRuns() && to.pathname !== from.pathname);
        return !saved && !(u.host && stays(u.host, from, to));
    });
}

// LeaveGuard asks before typed text is lost: with the page, or on a step that called
// discardFirst. There is one for the whole UI, as the router asks only one blocker.
export default function LeaveGuard() {
    useT();
    const asked = useQuestion((s) => s.asked);
    // The dialog closes itself after Discard. Back comes a moment later and
    // would ask again if that were a Cancel.
    const leaving = useRef(false);
    const blocker = useBlocker(({ currentLocation, nextLocation, historyAction }) =>
        lost(currentLocation, nextLocation, historyAction === "POP").length > 0);
    const blocked = blocker.state === "blocked";
    const open = blocked || !!asked;
    useEffect(() => {
        if (open) leaving.current = false;
    }, [open]);
    const now = blocked ? wordsFor(unsavedNow()) : asked ? wordsFor(asked.about) : undefined;
    // Kept while the dialog fades away.
    const [words, setWords] = useState(now);
    if (now && now.text !== words?.text) setWords(now);
    return (
        <ConfirmDialog
            open={open}
            onOpenChange={(next) => {
                if (next || leaving.current) return;
                useQuestion.setState({ asked: null });
                blocker.reset?.();
            }}
            title={words?.title ?? ""}
            description={words?.text}
            confirmLabel={words?.go ?? ""}
            leaveLabel={words?.stay}
            destructive
            onConfirm={() => {
                leaving.current = true;
                useQuestion.setState({ asked: null });
                if (!blocked) return asked?.go();
                // The page of a host may stay, but not its dialog.
                const dialogs = unsavedNow().filter((u) => u.host && u.close);
                blocker.proceed?.();
                dialogs.forEach((u) => u.close?.());
            }}
        />
    );
}

function wordsFor(about: readonly Unsaved[]) {
    if (about.some((u) => u.secret)) {
        return { title: t("common:unsaved.secret.title"), text: t("common:unsaved.secret.text"), go: t("common:unsaved.secret.leave"), stay: t("common:actions.cancel") };
    }
    const file = about.length === 1 ? about[0]!.file : undefined;
    return {
        title: t("common:unsaved.title"),
        text: file ? t("common:unsaved.file", { file }) : t("common:unsaved.text"),
        go: t("common:unsaved.discard"),
        stay: t("common:unsaved.keep"),
    };
}
