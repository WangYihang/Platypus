import { Suspense, useEffect, useState } from "react";
import { Navigate, Outlet, useLocation } from "react-router-dom";

import { getSession, onActiveChange, onSessionChange, refresh } from "../lib/auth";
import { getActiveServer, listServers } from "../lib/servers";
import StateView from "@/components/StateView";
import { lazyPart } from "@/components/lazyPart";
import { withTexts } from "@/i18n";

import SignInNotice from "./SignInNotice";

const SecondFactorRequired = lazyPart(withTexts(() => import("@/pages/account/signIn/SecondFactorRequired"), "account"));

// RequireAuth shows the pages only to a signed-in user. It first restores the stored
// session, with a spinner. Without one it goes to /login, or to /onboarding if no server is
// saved. Somebody who must set up a second factor first sees that in place of the page.
export default function RequireAuth() {
    const [ready, setReady] = useState(false);
    const [hasSession, setHasSession] = useState(false);
    const [mustSetUp, setMustSetUp] = useState(() => !!getSession()?.mustSetUp);
    const location = useLocation();

    useEffect(() => {
        void (async () => {
            if (getSession()) {
                setHasSession(true);
            } else {
                setHasSession(await refresh());
            }
            setReady(true);
        })();
    }, []);

    useEffect(
        () =>
            onSessionChange(() => {
                setHasSession(!!getSession());
            }),
        [],
    );

    useEffect(() => {
        const follow = () => setMustSetUp(!!getSession()?.mustSetUp);
        const stops = [onSessionChange(follow), onActiveChange(follow)];
        return () => stops.forEach((stop) => stop());
    }, []);

    if (!ready) {
        return (
            <StateView state="loading" />
        );
    }
    if (!hasSession) {
        if (listServers().length === 0) {
            return <Navigate to="/onboarding" replace state={{ from: location }} />;
        }
        const active = getActiveServer();
        return (
            <Navigate
                to="/login"
                replace
                state={{
                    from: location,
                    serverId: active?.id,
                    serverURL: active?.url,
                }}
            />
        );
    }
    if (mustSetUp) {
        return (
            <Suspense fallback={<StateView state="loading" />}>
                <SecondFactorRequired />
            </Suspense>
        );
    }
    return (
        <>
            <SignInNotice />
            <Outlet />
        </>
    );
}
