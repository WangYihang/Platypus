import { useEffect, useState } from "react";

/** The time, once a second while ticking. */
export function useNow(ticking: boolean): Date {
    const [now, setNow] = useState(() => new Date());
    useEffect(() => {
        if (!ticking) return;
        const id = window.setInterval(() => setNow(new Date()), 1000);
        return () => window.clearInterval(id);
    }, [ticking]);
    return now;
}
