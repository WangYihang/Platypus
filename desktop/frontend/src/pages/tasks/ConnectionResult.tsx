import DataList, { type DataListItem } from "@/components/DataList";
import { Alert } from "@/components/ui/alert";
import { type T, useT } from "@/i18n";
import type { ConnectionCheck } from "@/lib/api";
import { listWords } from "@/lib/listWords";

import { brokenAddresses, milliseconds, problemWords, validity } from "./connection";

/** The facts behind the sentence about a connection. */
export default function ConnectionResult({ check }: { check: ConnectionCheck }) {
    const t = useT();
    const broken = brokenAddresses(check);
    return (
        <>
            {broken && <Alert tone="warning">{t("tasks:connection.mixed", { addresses: broken })}</Alert>}
            <DataList items={facts(t, check)} />
        </>
    );
}

const mono = (text: string) => <span className="font-mono text-xs break-all">{text}</span>;

function facts(t: T, { lookup_ms, lookup_detail, addresses, more_addresses, tls }: ConnectionCheck): DataListItem[] {
    const out: DataListItem[] = [
        { label: t("tasks:connection.lookup"), value: lookup_detail ? mono(lookup_detail) : t("tasks:connection.lookupTook", { time: milliseconds(lookup_ms) }) },
    ];
    if (addresses.length > 0) {
        out.push({
            label: t("tasks:connection.addresses"),
            value: (
                <ul className="grid gap-1">
                    {addresses.map((a) => (
                        <li key={a.address} className="flex flex-wrap items-baseline gap-x-3">
                            {mono(a.address)}
                            <span>{t(`tasks:connection.result.${a.result}`)}</span>
                            <span className="text-text-secondary tabular-nums">{a.detail || milliseconds(a.ms)}</span>
                        </li>
                    ))}
                    {!!more_addresses && <li className="text-text-secondary">{t("tasks:connection.more", { count: more_addresses })}</li>}
                </ul>
            ),
        });
    }
    if (tls) out.push(...tlsFacts(t, tls));
    return out;
}

function tlsFacts(t: T, { version, ms, detail, certificate: c }: NonNullable<ConnectionCheck["tls"]>): DataListItem[] {
    const out: DataListItem[] = [];
    if (version) out.push({ label: t("tasks:connection.tls"), value: `${version}, ${milliseconds(ms)}` });
    if (detail) out.push({ label: t("tasks:connection.tls"), value: mono(detail) });
    if (!c) return out;
    const names = listWords(c.names ?? []);
    const { start, end } = validity(c);
    out.push(
        { label: t("tasks:connection.certificate"), value: mono(c.subject) },
        { label: t("tasks:connection.issuer"), value: mono(c.issuer) },
        { label: t("tasks:connection.names"), value: names && mono(c.more_names ? t("tasks:connection.moreNames", { names, n: c.more_names }) : names) },
        { label: t("tasks:connection.validity"), value: t("tasks:connection.validFromTo", { from: start, to: end }) },
    );
    if (c.problems?.length) out.push({ label: t("tasks:connection.problems"), value: problemWords(t, c) });
    return out;
}
