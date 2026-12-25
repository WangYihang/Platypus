import { useEffect } from "react";
import { Outlet } from "react-router-dom";

import { reload } from "./useReload";

const EVERY_MS = 60_000;

/** Around the page of a display, and not part of its code: if that breaks, or
 *  could not be loaded, nobody is there to load it again. Whatever the page
 *  shows by itself has data-wall. */
export default function Unattended() {
    useEffect(() => {
        const timer = window.setInterval(() => {
            if (!document.querySelector("[data-wall]")) void reload();
        }, EVERY_MS);
        return () => window.clearInterval(timer);
    }, []);
    return <Outlet />;
}
