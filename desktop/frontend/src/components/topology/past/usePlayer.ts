import { useEffect, useState } from "react";

import { type Step, timeIn } from "./film";

/** Plays a film: onTime gets the time of each frame. */
export function usePlayer(still: boolean, onTime: (t: number) => void) {
    const [film, setFilm] = useState<readonly Step[]>();
    const [skips, setSkips] = useState<number>();
    useEffect(() => {
        if (!film) return;
        let start: number | undefined;
        let frame = requestAnimationFrame(function next(now) {
            start ??= now;
            const { t, step } = timeIn(film, now - start, still);
            onTime(t);
            setSkips(step?.skips);
            if (step) frame = requestAnimationFrame(next);
            else setFilm(undefined);
        });
        return () => cancelAnimationFrame(frame);
    }, [film, still, onTime]);
    return { playing: film !== undefined, skips: film && skips, play: setFilm, stop: () => setFilm(undefined) };
}
