import { createContext, useContext, useEffect } from "react";

import { useHostTabs } from "./tabs";

/** The host of the page around it. */
export const PageOfHost = createContext("");

/** While on, the page of the host goes on working behind other tabs. */
export function useKeepWorking(on: boolean) {
    const id = useContext(PageOfHost);
    const setWorking = useHostTabs((s) => s.setWorking);
    useEffect(() => {
        if (!on || !id) return;
        setWorking(id, true);
        return () => setWorking(id, false);
    }, [on, id, setWorking]);
}
