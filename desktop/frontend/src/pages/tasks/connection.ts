import { type T, locale, t } from "@/i18n";
import type { ConnectionCheck } from "@/lib/api";
import { listWords } from "@/lib/listWords";
import { formatSeconds } from "@/lib/time";

// What a connection check found, in a sentence (#606).

type Certificate = NonNullable<NonNullable<ConnectionCheck["tls"]>["certificate"]>;

export const milliseconds = (ms: number) => (ms < 1 ? t("tasks:connection.instant") : t("tasks:connection.ms", { n: ms }));

/** Longer than this without an answer, the agent gives up. */
const ANSWER_S = 5;

const addressesWith = (check: ConnectionCheck, result: string) =>
    listWords(check.addresses.filter((a) => a.result === result).map((a) => a.address));

/** What it means; code is the one the server gave the host. */
export function connectionSentence(check: ConnectionCheck, code = ""): string {
    switch (code) {
        case "name_not_found":
        case "name_lookup_failed":
            return t(`tasks:connection.${code}`);
        case "connection_refused":
            return t("tasks:connection.connection_refused", { address: addressesWith(check, code) });
        case "timeout":
            return t("tasks:connection.timeout", { address: addressesWith(check, code), time: formatSeconds(ANSWER_S) });
        case "unreachable":
            return noWay(check.addresses[0]);
    }
    if (check.tls) return tlsSentence(check.tls);
    const open = check.addresses.find((a) => a.result === "open");
    return t("tasks:connection.open", { address: open?.address ?? "", time: milliseconds(open?.ms ?? 0) });
}

const noWay = (to?: ConnectionCheck["addresses"][number]) =>
    to?.detail
        ? t("tasks:connection.unreachable", { address: to.address, detail: to.detail })
        : t("tasks:connection.unreachableQuiet", { address: to?.address ?? "" });

function tlsSentence({ error, detail, address, certificate }: NonNullable<ConnectionCheck["tls"]>): string {
    if (error || !certificate) return t(`tasks:connection.tls_${error || "failed"}`, { detail: detail ?? "" });
    const problem = certificate.problems?.[0];
    if (problem) return t(`tasks:connection.cert_${problem}`, validity(certificate));
    return t("tasks:connection.openTLS", { address, ...validity(certificate) });
}

const day = (unix: number) => new Date(unix * 1000).toLocaleDateString(locale("en-GB"), { dateStyle: "long" });

export const validity = (c: Certificate) => ({ start: day(c.not_before_unix), end: day(c.not_after_unix) });

/** Addresses of the name that fail although another works. One without a way
 *  there is left out: a host without IPv6 never uses the IPv6 ones. */
export function brokenAddresses(check: ConnectionCheck): string {
    const open = check.addresses.some((a) => a.result === "open");
    return open ? listWords(check.addresses.filter((a) => a.result !== "open" && a.result !== "unreachable").map((a) => a.address)) : "";
}

export const problemWords = (translate: T, c: Certificate) => listWords((c.problems ?? []).map((p) => translate(`tasks:connection.problem.${p}`)));
