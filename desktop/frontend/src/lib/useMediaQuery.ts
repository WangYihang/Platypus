import { useCallback, useSyncExternalStore } from "react";

export function useMediaQuery(query: string): boolean {
    const subscribe = useCallback(
        (onChange: () => void) => {
            const list = window.matchMedia(query);
            list.addEventListener("change", onChange);
            return () => list.removeEventListener("change", onChange);
        },
        [query],
    );
    return useSyncExternalStore(subscribe, () => window.matchMedia(query).matches);
}

const PHONE = "(max-width: 767px)";

/** Narrower than the md: breakpoint. */
export const useIsPhone = () => useMediaQuery(PHONE);
export const isPhone = () => window.matchMedia(PHONE).matches;
