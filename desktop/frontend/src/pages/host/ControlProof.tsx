import { ReactNode } from "react";
import { QueryClient, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { toast } from "sonner";

import CopyButton from "../../components/CopyButton";
import DataList from "../../components/DataList";
import Mono from "../../components/Mono";
import { palette, space } from "../../layout/theme";
import {
    HostControlProof,
    getHostControlProof,
    rotateHostControlProof,
} from "../../lib/api";
import { humanizeError } from "../../lib/humanizeError";
import { qk } from "../../lib/queryKeys";
import { fromNow } from "../../lib/time";

import { HostActionButton } from "./HostContext";
import { Badge } from "@/components/ui/badge";
import StateView from "@/components/StateView";

interface Props {
    projectID: string;
    hostID: string;
}

function proofTimestamp(value: string | undefined): ReactNode {
    if (!value) return "—";
    return <span title={value}>{fromNow(value)}</span>;
}

function proofStatusPill(proof: HostControlProof | undefined): ReactNode {
    if (!proof?.token) {
        return <Badge tone="neutral">not issued</Badge>;
    }
    if (proof.last_error) {
        return <Badge tone="danger">write failed</Badge>;
    }
    if (proof.written_at) {
        return <Badge tone="success">written</Badge>;
    }
    return <Badge tone="warning">pending write</Badge>;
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

function errorValue(lastError: string): ReactNode {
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
                {
                    label: "Control proof",
                    value: (
                        <span className="flex flex-wrap items-center gap-2">
                            {tokenValue(proof?.token)}
                            {proofStatusPill(proof)}
                        </span>
                    ),
                },
                { label: "File", value: pathValue(proof?.path) },
                { label: "Issued", value: proofTimestamp(proof?.issued_at) },
                { label: "Written", value: proofTimestamp(proof?.written_at) },
                ...(proof?.last_error ? [{ label: "Last error", value: errorValue(proof.last_error) }] : []),
            ]}
        />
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

// ControlProof is the token written to ~/.platypus/proof.json on the host.
// Verifying is a manual comparison: someone reads the file there and
// compares its token with this one. Nothing reads it back.
export default function ControlProof({ projectID, hostID }: Props) {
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
    if (!proof) {
        return (
            <StateView
                state="loading"
                what="the control proof"
                error={proofQuery.error}
                onRetry={proofQuery.refetch}
            />
        );
    }
    return (
        <div data-testid="host-control-proof">
            <ProofDetails proof={proof} />
            <p className="border-t border-border pt-2 text-xs">
                To verify, read the file on the host and compare its token with the one above.
            </p>
            <HostActionButton
                needs="hosts:exec"
                size="sm"
                variant="outline"
                className="mt-3"
                loading={rotate.isPending}
                onClick={() => rotate.mutate()}
                title="Replace the token and write the new one to the host"
            >
                {proof.token ? "Regenerate token" : "Issue token"}
            </HostActionButton>
        </div>
    );
}
