// Why the server refused a code of the second factor. Part of the error that
// asks for one: see docs/design/second-factor.md.

import { ApiError } from "./apiError";
import { locale, t } from "@/i18n";
import { formatSeconds } from "./time";

/** True if the server wants a code, or refused the one it got. */
export const codeRefused = (e: unknown): e is ApiError & { body: { reason: string } } => e instanceof ApiError && !!e.body.reason;

/** What to tell the user. */
export function codeRefusedText(e: ApiError): string {
    const { reason, passkey_hosts: hosts, server_time, clock_difference_seconds: ahead = 0 } = e.body;
    if (hosts) return t("common:secondFactor.passkey", { hosts: hosts.join(t("common:comma")) });
    switch (reason) {
        case "used":
            return t("common:secondFactor.used");
        case "locked":
            return e.retryAfter
                ? t("common:secondFactor.locked", { wait: formatSeconds(e.retryAfter) })
                : t("common:secondFactor.lockedNow");
        case "new_code_wrong":
            return ahead
                ? t("common:secondFactor.clocksDiffer", { by: formatSeconds(Math.abs(ahead)) })
                : t("common:secondFactor.newWrong");
        case "missing":
            return t("common:secondFactor.missing");
        default:
            return t("common:secondFactor.wrong", {
                time: new Date(server_time ?? Date.now()).toLocaleTimeString(locale("en-GB")),
            });
    }
}
