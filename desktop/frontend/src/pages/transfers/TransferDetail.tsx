import DataList from "@/components/DataList";
import Mono from "@/components/Mono";
import TransferPace from "@/components/TransferPace";
import { TERMINAL_STATUSES, type TransferItem, formatBytesPerSec, transferAverageSpeed } from "@/lib/transfers";

const iso = (at: string) => new Date(at).toISOString();

// TransferDetail is a transfer in full, beneath its row.
export default function TransferDetail({ it }: { it: TransferItem }) {
    return (
        <DataList
            items={[
                ...(it.error_message
                    ? [{ label: "Error", value: <span className="text-danger">{it.error_message}</span> }]
                    : []),
                { label: "Host ID", value: <Mono>{it.host_id}</Mono> },
                { label: "Kind", value: it.format ? `${it.kind}, ${it.format}` : it.kind },
                { label: "Started", value: iso(it.started_at) },
                { label: "Finished", value: it.finished_at && iso(it.finished_at) },
                TERMINAL_STATUSES.has(it.status)
                    ? { label: "Average speed", value: formatBytesPerSec(transferAverageSpeed(it)) }
                    : { label: "Speed", value: <TransferPace it={it} /> },
                { label: "Source bytes", value: it.bytes_transferred },
                { label: "Wire bytes", value: it.wire_bytes },
                { label: "Total bytes", value: it.total_bytes > 0 ? it.total_bytes : "unknown" },
                {
                    label: "Paths",
                    value: <span className="font-mono text-xs whitespace-pre-wrap">{it.paths.join("\n")}</span>,
                },
            ]}
        />
    );
}
