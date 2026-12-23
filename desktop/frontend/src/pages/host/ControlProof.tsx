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
import { t, useT } from "@/i18n";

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
        return <Badge tone="neutral">{t("host:proof.state.notIssued")}</Badge>;
    }
    if (proof.last_error) {
        return <Badge tone="danger">{t("host:proof.state.failed")}</Badge>;
    }
    if (proof.written_at) {
        return <Badge tone="success">{t("host:proof.state.written")}</Badge>;
    }
    return <Badge tone="warning">{t("host:proof.state.pending")}</Badge>;
}

function tokenValue(token: string | undefined): ReactNode {
    if (!token) {
        return <span>{t("host:proof.notYet")}</span>;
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
                label={t("host:proof.copy")}
                successMessage={t("host:proof.copied")}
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
    const t = useT();
    return (
        <DataList
            items={[
                {
                    label: t("host:proof.title"),
                    value: (
                        <span className="flex flex-wrap items-center gap-2">
                            {tokenValue(proof?.token)}
                            {proofStatusPill(proof)}
                        </span>
                    ),
                },
                { label: t("host:proof.file"), value: pathValue(proof?.path) },
                { label: t("host:proof.issued"), value: proofTimestamp(proof?.issued_at) },
                { label: t("host:proof.written"), value: proofTimestamp(proof?.written_at) },
                ...(proof?.last_error ? [{ label: t("host:proof.lastError"), value: errorValue(proof.last_error) }] : []),
            ]}
        />
    );
}

function notifyProofRotated(fresh: HostControlProof) {
    if (fresh.last_error) {
        toast.error(t("host:proof.rotatedNotWritten", { error: fresh.last_error }));
        return;
    }
    toast.success(t("host:proof.rotated"));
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
    const t = useT();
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
                what={t("host:proof.this")}
                error={proofQuery.error}
                onRetry={proofQuery.refetch}
            />
        );
    }
    return (
        <div data-testid="host-control-proof">
            <ProofDetails proof={proof} />
            <p className="border-t border-border pt-2 text-xs">
                {t("host:proof.verify")}
            </p>
            <HostActionButton
                needs="hosts:exec"
                size="sm"
                variant="outline"
                className="mt-3"
                loading={rotate.isPending}
                onClick={() => rotate.mutate()}
                title={t("host:proof.regenerateHint")}
            >
                {proof.token ? t("host:proof.regenerate") : t("host:proof.issue")}
            </HostActionButton>
        </div>
    );
}
