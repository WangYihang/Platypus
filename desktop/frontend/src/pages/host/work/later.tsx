import { lazyPart, withoutSpinner } from "@/components/lazyPart";
import { withTexts } from "@/i18n";

// Who works on a host, with its code loaded when it is needed: few hosts have
// somebody, and a question opens without it.

export const HostWork = withoutSpinner(lazyPart(withTexts(() => import("./HostWork"), "tasks", "work")));
export const OthersAtWork = withoutSpinner(lazyPart(withTexts(() => import("./OthersAtWork"), "tasks", "work")));
