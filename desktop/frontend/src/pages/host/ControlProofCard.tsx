import { ReactNode } from "react";
import { QueryClient, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { toast } from "sonner";

import Card from "../../components/Card";
import CopyButton from "../../components/CopyButton";
import DataList from "../../components/DataList";
import Mono from "../../components/Mono";
import StatusPill from "../../components/StatusPill";
import { font, palette, space } from "../../layout/theme";
import {
    HostControlProof,
    getHostControlProof,
    rotateHostControlProof,
} from "../../lib/api";
import { humanizeError } from "../../lib/humanizeError";
import { qk } from "../../lib/queryKeys";
import { fromNow } from "../../lib/time";

import { Button } from "@/components/ui/button";

interface Props {
    projectID: string;
    hostID: string;
}

function proofTimestamp(value: string | undefined): string {
    if (!value) return "—";
    return `${value} (${fromNow(value)})`;
}

function proofStatusPill(proof: HostControlProof | undefined): ReactNode {
    if (!proof?.token) {
        return <StatusPill tone="neutral">not issued</StatusPill>;
    }
    if (proof.last_error) {
        return <StatusPill tone="danger">write failed</StatusPill>;
    }
    if (proof.written_at) {
        return <StatusPill tone="success">written</StatusPill>;
    }
    return <StatusPill tone="warning">pending write</StatusPill>;
}

function tokenValue(token: string | undefined): ReactNode {
    if (!token) {
        return <span>Not issued yet</span>;
    }
    return (
        <span
            style={{
                display: "inline-flex",
                alignItems: "center",
                gap: space[2],
                flexWrap: "wrap",
            }}
        >
            <span data-testid="control-proof-token">
                <Mono>{token}</Mono>
            </span>
            <CopyButton
                text={token}
                label="Copy token"
                successMessage="Control proof token copied"
            />
        </span>
    );
}

function pathValue(path: string | undefined): ReactNode {
    if (!path) {
        return <Mono>~/.platypus/proof.json</Mono>;
    }
    return (
        <span data-testid="control-proof-path">
            <Mono>{path}</Mono>
        </span>
    );
}

function errorValue(lastError: string | undefined): ReactNode {
    if (!lastError) {
        return "—";
    }
    return (
        <span
            data-testid="control-proof-error"
            style={{ color: palette.danger }}
        >
            {lastError}
        </span>
    );
}

function ProofDetails({ proof }: { proof: HostControlProof | undefined }) {
    return (
        <DataList
            items={[
                { label: "Token", value: tokenValue(proof?.token) },
                { label: "File", value: pathValue(proof?.path) },
                { label: "Issued", value: proofTimestamp(proof?.issued_at) },
                { label: "Written", value: proofTimestamp(proof?.written_at) },
                { label: "Last error", value: errorValue(proof?.last_error) },
            ]}
        />
    );
}

function ProofError({
    error,
    onRetry,
}: {
    error: unknown;
    onRetry: () => void;
}) {
    return (
        <div
            role="alert"
            style={{
                display: "flex",
                alignItems: "center",
                justifyContent: "space-between",
                gap: space[3],
            }}
        >
            <span>Failed to load control proof: {humanizeError(error)}</span>
            <Button type="button" size="sm" variant="outline" onClick={onRetry}>
                Retry
            </Button>
        </div>
    );
}

function notifyProofRotated(fresh: HostControlProof) {
    if (fresh.last_error) {
        toast.error(`Token rotated, but write failed: ${fresh.last_error}`);
        return;
    }
    toast.success("Control proof token rotated");
}

function cacheRotatedProof(
    queryClient: QueryClient,
    projectID: string,
    hostID: string,
    fresh: HostControlProof,
) {
    queryClient.setQueryData(qk.hostControlProof(projectID, hostID), fresh);
    notifyProofRotated(fresh);
}

// ControlProofCard shows the per-host control proof written to
// ~/.platypus/proof.json on the target machine. Verification is a
// manual comparison: the operator reads the file on the host and
// compares its token with the one shown here. No readback RPC exists.
export default function ControlProofCard({ projectID, hostID }: Props) {
    const queryClient = useQueryClient();
    const proofQuery = useQuery<HostControlProof>({
        queryKey: qk.hostControlProof(projectID, hostID),
        queryFn: () => getHostControlProof(projectID, hostID),
    });

    const rotate = useMutation({
        mutationFn: () => rotateHostControlProof(projectID, hostID),
        onSuccess: (fresh) =>
            cacheRotatedProof(queryClient, projectID, hostID, fresh),
        onError: (e) => toast.error(humanizeError(e)),
    });

    const proof = proofQuery.data;
    let body: ReactNode = <ProofDetails proof={proof} />;
    if (proofQuery.isLoading) {
        body = <div data-testid="control-proof-loading">Loading…</div>;
    } else if (proofQuery.error) {
        body = (
            <ProofError
                error={proofQuery.error}
                onRetry={() => void proofQuery.refetch()}
            />
        );
    }

    return (
        <Card
            data-testid="host-control-proof-card"
            header={
                <span
                    style={{
                        display: "flex",
                        alignItems: "center",
                        justifyContent: "space-between",
                        gap: space[2],
                        width: "100%",
                    }}
                >
                    <span
                        style={{
                            display: "flex",
                            alignItems: "center",
                            gap: space[2],
                        }}
                    >
                        <span>Control proof</span>
                        {proofStatusPill(proof)}
                    </span>
                    <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        disabled={rotate.isPending}
                        onClick={() => rotate.mutate()}
                        title="Regenerate the control proof token"
                    >
                        {rotate.isPending ? "生成中…" : "重新生成"}
                    </Button>
                </span>
            }
            padding={5}
        >
            {body}
            <div
                style={{
                    marginTop: space[3],
                    color: palette.textMuted,
                    fontSize: font.size.xs,
                }}
            >
                Verify by reading <Mono>~/.platypus/proof.json</Mono> on the
                target host and comparing its token with the value above.
            </div>
        </Card>
    );
}
