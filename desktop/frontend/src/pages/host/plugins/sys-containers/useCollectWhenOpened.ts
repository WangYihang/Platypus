import { useEffect, useRef } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { type HostContainers, refreshOpenedHostContainers } from "@/lib/api";
import { qk } from "@/lib/queryKeys";

import { useHostContext } from "../../HostContext";

const FRESH_SECONDS = 60;

// useCollectWhenOpened collects the containers when their page is opened, once:
// they are collected daily, and would else be said to run hours after they
// stopped. If it fails, the head of the page says why.
export function useCollectWhenOpened(projectID: string, hostID: string, active: boolean, audit: HostContainers | undefined) {
    const { live, access } = useHostContext();
    const queryClient = useQueryClient();
    const { mutate } = useMutation({
        mutationFn: () => refreshOpenedHostContainers(projectID, hostID),
        onSettled: () => {
            void queryClient.invalidateQueries({ queryKey: qk.hostContainers(projectID, hostID) });
            void queryClient.invalidateQueries({ queryKey: qk.inventoryStatus(projectID, hostID) });
        },
    });
    const may = !!audit && audit.policy_mode !== "disabled" && live && access.can("inventory:refresh");
    const collectedAt = audit?.collected_at_unix ?? 0;
    const asked = useRef(false);
    useEffect(() => {
        if (!active) asked.current = false;
        else if (may && !asked.current) {
            asked.current = true;
            if (Date.now() / 1000 - collectedAt > FRESH_SECONDS) mutate();
        }
    }, [active, may, collectedAt, mutate]);
}
