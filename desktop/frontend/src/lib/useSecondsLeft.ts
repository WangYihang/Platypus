import { useEffect, useState } from "react";

// How long the server takes a one-time code. Its own expires_at is by its
// clock, which may differ from the browser's.
const CODE_SECONDS = 60;

// useSecondsLeft counts down from when issued changed to the code it is now.
export function useSecondsLeft(issued: object | null): number {
    const [state, setState] = useState<{ of: object | null; left: number }>({ of: null, left: 0 });
    if (state.of !== issued) setState({ of: issued, left: issued ? CODE_SECONDS : 0 });
    useEffect(() => {
        if (!issued) return;
        const end = Date.now() + CODE_SECONDS * 1000;
        const timer = window.setInterval(() => {
            const left = Math.max(0, Math.ceil((end - Date.now()) / 1000));
            setState({ of: issued, left });
            if (left === 0) window.clearInterval(timer);
        }, 1000);
        return () => window.clearInterval(timer);
    }, [issued]);
    return state.left;
}
