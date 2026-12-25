import { type ReactNode, useCallback, useRef, useState } from "react";

import { loadCode } from "@/lib/staleCode";
import { withTexts } from "@/i18n";

import type { SendTransfer, ServerMessage, Transfer, TransferView } from "./transfer";
import type TransferPanel from "./TransferPanel";

type Message = ServerMessage | Uint8Array<ArrayBuffer>;

interface Loaded {
    transfer: Transfer;
    Panel: typeof TransferPanel;
}

// useTransfers runs the file transfers of one terminal. onMessage takes
// its transfer events, panel is what to show over it. The code for them is
// loaded with the first event; focusTerminal gives the keyboard back.
export function useTransfers(focusTerminal: () => void): {
    panel: ReactNode;
    onMessage: (message: Message, send: SendTransfer) => void;
    stop: () => void;
    /** Gives files to the rz that waits for them, if one does. */
    choose?: (files: File[]) => void;
} {
    const [view, setView] = useState<TransferView | null>(null);
    // Announced by screen readers; the terminal shows it too.
    const [result, setResult] = useState("");
    const [loaded, setLoaded] = useState<Loaded | null>(null);
    // One promise for all events, so that they keep their order.
    const loading = useRef<Promise<Transfer> | null>(null);

    const onMessage = useCallback((message: Message, send: SendTransfer) => {
        loading.current ??= loadCode(withTexts(() => Promise.all([import("./transfer"), import("./TransferPanel")]), "terminal")).then(
            ([{ Transfer }, { default: Panel }]) => {
                const transfer = new Transfer(send, (next, outcome = "") => {
                    setView(next);
                    setResult(outcome);
                });
                setLoaded({ transfer, Panel });
                return transfer;
            },
        );
        loading.current.then(
            (transfer) => transfer.receive(message),
            () => {
                // Offline, or the server has a newer web UI by now.
                loading.current = null;
                send({ type: "cancel" });
            },
        );
    }, []);
    const stop = useCallback(() => {
        void loading.current?.then((transfer) => transfer.stop(), () => {});
    }, []);

    const panel = loaded && (
        <>
            {view && <loaded.Panel view={view} transfer={loaded.transfer} onLeave={focusTerminal} />}
            <span role="status" className="sr-only">
                {result}
            </span>
        </>
    );
    const choose = loaded && view?.step === "pick" ? (files: File[]) => loaded.transfer.choose(view.id, files) : undefined;
    return { panel, onMessage, stop, choose };
}
