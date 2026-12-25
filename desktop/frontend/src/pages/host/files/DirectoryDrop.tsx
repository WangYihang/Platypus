import type { ReactNode } from "react";

import DropZone from "@/drop/DropZone";
import { useT } from "@/i18n";
import type { Host } from "@/lib/api";

import { DRIVES } from "./paths";

interface Props {
    projectID: string;
    agentID: string;
    host: Host | null;
    folder: string;
    canWrite: boolean;
    onUploaded: () => void;
    children: ReactNode;
}

/** DirectoryDrop uploads what is dropped on the listing of a folder into it, as the page itself writes. */
export default function DirectoryDrop({ projectID, agentID, host, folder, canWrite, onUploaded, children }: Props) {
    const t = useT();
    const find = async () => {
        if (!canWrite) throw new Error(t("drop:error.forbidden"));
        return { agent_id: agentID, os: host?.os ?? "", folder, sure: folder !== DRIVES, user: "", drop_ticket: "" };
    };
    return (
        <DropZone id={`files ${agentID}`} projectId={projectID} host={host?.hostname ?? ""} find={find} onUploaded={onUploaded}>
            {children}
        </DropZone>
    );
}
