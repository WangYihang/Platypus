import { useCallback, useEffect, useState } from "react";
import { useLocation, useNavigate } from "react-router-dom";

import { useT } from "@/i18n";
import { type Display as Numbers, readDisplay } from "@/lib/api";
import { ApiError } from "@/lib/apiError";

import Message from "./Message";
import { useDisplay } from "./useDisplay";
import { useReload } from "./useReload";
import Wall from "./Wall";

const KEY = "platypus.display";

/** Of this tab, or of the browser after it was started again. Two tabs may show
 *  two projects. */
const kept = () => sessionStorage.getItem(KEY) ?? localStorage.getItem(KEY) ?? "";
function keep(secret: string) {
    sessionStorage.setItem(KEY, secret);
    localStorage.setItem(KEY, secret);
}
function forget(secret: string) {
    for (const storage of [sessionStorage, localStorage]) if (storage.getItem(KEY) === secret) storage.removeItem(KEY);
}

/** Every other error, such as the page of a proxy or a 404 of a replica that is
 *  not upgraded yet, may pass: an upgrade must not empty every wall. */
const ends = (e: unknown) => e instanceof ApiError && e.code === "display_ended";

// Display is what a display on a wall opens, with a link of its own and without
// anybody who is signed in (docs/design/wall-display.md).
export default function Display() {
    const t = useT();
    const { hash, search } = useLocation();
    const navigate = useNavigate();
    const [secret, setSecret] = useState(hash.slice(1) || kept);
    // Another link in the same tab only changes the hash.
    if (hash && hash.slice(1) !== secret) setSecret(hash.slice(1));
    // The secret goes out of the address bar, where a visitor could photograph it.
    useEffect(() => {
        if (!hash) return;
        keep(hash.slice(1));
        void navigate({ pathname: "/display", search }, { replace: true });
    }, [hash, search, navigate]);
    if (!secret) return <Message>{t("bigScreen:ended")}</Message>;
    return <Linked key={secret} secret={secret} />;
}

function Linked({ secret }: { secret: string }) {
    const t = useT();
    const read = useCallback((): Promise<Numbers> => readDisplay(secret), [secret]);
    const shown = useDisplay(read, ends);
    useReload(shown.display);
    useEffect(() => {
        if (shown.ended) forget(secret);
    }, [shown.ended, secret]);
    if (shown.ended) return <Message>{t("bigScreen:ended")}</Message>;
    return <Wall shown={shown} />;
}
