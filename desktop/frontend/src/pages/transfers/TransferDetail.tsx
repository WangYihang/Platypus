import DataList from "@/components/DataList";
import Mono from "@/components/Mono";
import TransferPace from "@/components/TransferPace";
import { reasonText } from "@/lib/detailText";
import { TERMINAL_STATUSES, type TransferItem, formatBytesPerSec, transferAverageSpeed } from "@/lib/transfers";
import { useT, word } from "@/i18n";

const iso = (at: string) => new Date(at).toISOString();

// TransferDetail is a transfer in full, beneath its row.
export default function TransferDetail({ it }: { it: TransferItem }) {
    const t = useT();
    const kind = word("transfers:kind", it.kind);
    return (
        <DataList
            items={[
                ...(it.error_message
                    ? [{ label: t("common:column.error"), value: <span className="text-danger">{reasonText(it.error_message)}</span> }]
                    : []),
                { label: t("transfers:detail.hostID"), value: <Mono>{it.host_id}</Mono> },
                { label: t("common:column.kind"), value: it.format ? `${kind}${t("common:comma")}${it.format}` : kind },
                { label: t("common:column.started"), value: iso(it.started_at) },
                { label: t("transfers:detail.finished"), value: it.finished_at && iso(it.finished_at) },
                TERMINAL_STATUSES.has(it.status)
                    ? { label: t("transfers:detail.averageSpeed"), value: formatBytesPerSec(transferAverageSpeed(it)) }
                    : { label: t("transfers:detail.speed"), value: <TransferPace it={it} /> },
                { label: t("transfers:detail.sourceBytes"), value: it.bytes_transferred },
                { label: t("transfers:detail.wireBytes"), value: it.wire_bytes },
                { label: t("transfers:detail.totalBytes"), value: it.total_bytes > 0 ? it.total_bytes : t("transfers:detail.unknown") },
                {
                    label: t("transfers:detail.paths"),
                    value: <span className="font-mono text-xs whitespace-pre-wrap">{it.paths.join("\n")}</span>,
                },
            ]}
        />
    );
}
