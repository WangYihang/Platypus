import { useEffect, useState } from "react";
import { Navigate, Outlet, useLocation } from "react-router-dom";

import { getSession, onSessionChange, refresh } from "../lib/auth";
import { getActiveServer, listServers } from "../lib/servers";
import StateView from "@/components/StateView";

// RequireAuth shows the pages only to a signed-in user. It first restores the stored
// session, with a spinner. Without one it goes to /login, or to /onboarding if no server is
// saved.
export default function RequireAuth() {
    const [ready, setReady] = useState(false);
    const [hasSession, setHasSession] = useState(false);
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
    return <Outlet />;
}
