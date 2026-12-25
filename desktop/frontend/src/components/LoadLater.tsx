import { useIsFetching } from "@tanstack/react-query";
import { useEffect } from "react";

const QUIET_MS = 500;

/** Loads code that is likely to be needed next, once the page asks the server for nothing. */
export default function LoadLater({ load }: { load: () => Promise<unknown> }) {
    const quiet = useIsFetching() === 0;
    useEffect(() => {
        if (!quiet) return;
        // A failure shows when the part does.
        const wait = setTimeout(() => load().catch(() => undefined), QUIET_MS);
        return () => clearTimeout(wait);
    }, [quiet, load]);
    return null;
}
