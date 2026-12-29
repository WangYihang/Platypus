import { withTexts } from "@/i18n";

import { loadCode } from "./staleCode";

/** The code that talks to the browser about passkeys, with its texts. */
export const ceremony = () => loadCode(withTexts(() => import("./passkeyCeremony"), "account"));
