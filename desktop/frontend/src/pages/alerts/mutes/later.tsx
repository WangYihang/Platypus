import { lazyDialog, lazyPart, withoutSpinner } from "@/components/lazyPart";
import { withTexts } from "@/i18n";

// What the page of a host has of mutes, with its code loaded when it is
// needed: that page is large already.

export const HostMuted = withoutSpinner(lazyPart(withTexts(() => import("./HostMuted"), "alerts", "findings", "inventory")));
export const MuteDialog = lazyDialog(withTexts(() => import("./MuteDialog"), "alerts", "findings", "inventory"));
export const MoveEndDialog = lazyDialog(withTexts(() => import("./MoveEndDialog"), "alerts", "findings", "inventory"));
