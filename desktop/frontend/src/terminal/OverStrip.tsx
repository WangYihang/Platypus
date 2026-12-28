import { useEffect } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { TriangleAlert } from "lucide-react";

import { Button } from "@/components/ui/button";
import { useActiveServerId, useConnectionState } from "@/layout/server-switcher/hooks";
import { useHost } from "@/lib/queries/hosts";
import { whyNot } from "@/lib/permissions";
import { useAccess } from "@/lib/useAccess";
import { Strip } from "@/share/ShareBar";
import { type TextKey, useT } from "@/i18n";

import { type Over, type ShellEntry, useTerminals, whyNoTerminal } from "./terminals";

const WHY: Record<Over, TextKey> = {
    restarted: "terminal:over.restarted",
    lost: "terminal:over.lost",
    unattended: "terminal:over.unattended",
    notOpened: "terminal:over.notOpened",
};

/** Why the terminal below is over, though its tab stays, and the way to another one. */
export default function OverStrip({ shell, over }: { shell: ShellEntry; over: Over }) {
    const t = useT();
    const startAgain = useTerminals((s) => s.startAgain);
    const { data: host = shell.host } = useHost(shell.projectID, shell.host.id);
    const access = useAccess(shell.projectID);
    // What is known of the host is old while the server is away.
    const away = useConnectionState(useActiveServerId() ?? "") !== "connected";
    // Nor did it say meanwhile that a right was taken away.
    const client = useQueryClient();
    useEffect(() => {
        if (!away) void client.invalidateQueries({ queryKey: ["access"] });
    }, [away, client]);
    // Waiting is of no use then.
    const refused = away ? "" : whyNot(access, "hosts:exec");
    const why = away ? t("terminal:over.serverAway") : whyNoTerminal(host, access);
    return (
        <Strip
            className="bg-warning-soft"
            icon={<TriangleAlert className="text-warning" />}
            buttons={
                refused
                    ? undefined
                    : () => (
                          <Button size="sm" variant="outline" disabled={!!why} title={why} onClick={() => startAgain(shell.id)}>
                              {t("terminal:over.again")}
                          </Button>
                      )
            }
        >
            {refused ? t("terminal:over.refused", { what: t(WHY[over]), why: refused }) : why ? t("terminal:over.wait", { what: t(WHY[over]) }) : t(WHY[over])}
        </Strip>
    );
}
