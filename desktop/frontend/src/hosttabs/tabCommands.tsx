import { AppWindow, Columns2, RotateCcw, X } from "lucide-react";

import type { Command } from "@/layout/commandRank";
import type { Host } from "@/lib/api";
import { hostName } from "@/lib/hostName";
import { keyLabel } from "@/lib/shortcuts";
import type { T } from "@/i18n";

import { useHostTabs } from "./tabs";
import type { useTabActions } from "./useOpenHosts";

const icon = "size-4 text-text-secondary";

/** What the palette offers for the tabs: to go to them first, and what can be done with them. */
export function tabCommands(t: T, actions: ReturnType<typeof useTabActions>, hosts: readonly Host[], wide: boolean): { tabs: Command[]; opens: Command[]; does: Command[] } {
    const { tabs, closed, pair } = useHostTabs.getState();
    const { open } = actions;
    const does = t("layout:palette.actions");
    const last = closed[0];
    const both = wide && open && pair?.includes(open.id) ? pair : undefined;
    return {
        tabs: tabs.map((tab) => ({
            id: `tab-${tab.id}`,
            group: t("layout:palette.tabs"),
            label: tab.name,
            keywords: "tab",
            icon: <AppWindow className={icon} />,
            current: tab.id === open?.id,
            run: () => actions.go(tab),
        })),
        // With tabs, every host opens in one.
        opens:
            tabs.length > 0
                ? []
                : hosts
                      .filter((h) => h.id !== open?.id)
                      .map((h) => ({ id: `tab-open-${h.id}`, group: hostName(h), label: t("layout:hostTabs.openIn", { host: hostName(h) }), keywords: "tab", icon: <AppWindow className={icon} />, run: () => actions.openInTabs([h]) })),
        does: [
            ...(tabs.length === 0 && open
                ? [{ id: "tab-keep", group: does, label: t("layout:hostTabs.keep", { host: open.name }), keywords: "keep open tab", icon: <AppWindow className={icon} />, run: () => actions.keep() }]
                : []),
            ...(wide && open
                ? tabs
                      .filter((tab) => tab.id !== open.id && !both?.includes(tab.id))
                      .map((tab) => ({ id: `tab-beside-${tab.id}`, group: does, label: t("layout:hostTabs.besideOf", { host: tab.name }), keywords: "split compare", icon: <Columns2 className={icon} />, run: () => actions.beside(tab) }))
                : []),
            ...(both ? [{ id: "tab-alone", group: does, label: t("layout:hostTabs.alone"), keywords: "split compare", icon: <Columns2 className={icon} />, run: actions.alone }] : []),
            ...(open && tabs.some((tab) => tab.id === open.id)
                ? [{ id: "tab-close", group: does, label: t("layout:hostTabs.closeOf", { host: open.name }), hint: keyLabel("tabs.close"), keywords: "close tab", icon: <X className={icon} />, run: () => actions.close([open.id]) }]
                : []),
            ...(last ? [{ id: "tab-reopen", group: does, label: t("layout:hostTabs.reopen", { host: last.name }), keywords: "reopen closed tab", icon: <RotateCcw className={icon} />, run: actions.reopen }] : []),
        ],
    };
}
