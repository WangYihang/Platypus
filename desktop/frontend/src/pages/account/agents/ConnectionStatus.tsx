import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Clock } from "lucide-react";

import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { getAccountPAT } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { useT } from "@/i18n";

const POLL_MS = 3000;
const GIVE_UP_MS = 10 * 60_000;

// A failed request counts too, so that it ends when the server is away.
const lastAsked = (q: { dataUpdatedAt: number; errorUpdatedAt: number }) => Math.max(q.dataUpdatedAt, q.errorUpdatedAt);

// ConnectionStatus waits for the first connection with a token. It asks
// every few seconds, and stops when there is one or after ten minutes.
export default function ConnectionStatus({ tokenID }: { tokenID: string }) {
    const t = useT();
    const [until, setUntil] = useState(() => Date.now() + GIVE_UP_MS);
    const token = useQuery({
        queryKey: qk.accountPAT(tokenID),
        queryFn: () => getAccountPAT(tokenID),
        refetchInterval: ({ state }) => (state.data?.mcp_client || lastAsked(state) > until ? false : POLL_MS),
        refetchOnWindowFocus: true,
    });
    if (token.data?.mcp_client) {
        return (
            <Alert tone="success" title={t("account:agents.waiting.connected")}>
                {t("account:agents.waiting.connectedHint", { client: token.data.mcp_client.replace("/", " ") })}
            </Alert>
        );
    }
    if (lastAsked(token) > until) {
        return (
            <Alert
                tone="warning"
                title={t("account:agents.waiting.none")}
                action={
                    <Button
                        size="sm"
                        variant="outline"
                        onClick={() => {
                            setUntil(Date.now() + GIVE_UP_MS);
                            void token.refetch();
                        }}
                    >
                        {t("account:agents.waiting.again")}
                    </Button>
                }
            >
                {t("account:agents.waiting.stopped")}
            </Alert>
        );
    }
    return (
        <Alert icon={<Clock />} title={t("account:agents.waiting.title")}>
            {t("account:agents.waiting.hint")}
        </Alert>
    );
}
