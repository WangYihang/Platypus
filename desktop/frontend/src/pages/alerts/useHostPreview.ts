import { useState } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";

import { type HostMessageSettings, type HostTemplate, previewHostMessage } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { useDebouncedValue } from "@/lib/useDebouncedValue";

// useHostPreview asks what a channel would say of a host, a moment after the last
// change. Without a host it is an example.
export function useHostPreview(projectID: string, message: HostMessageSettings & { host_template?: HostTemplate }) {
    const [host, setHost] = useState("");
    const [online, setOnline] = useState(false);
    const asked = useDebouncedValue(JSON.stringify(message), 300);
    const query = useQuery({
        queryKey: qk.hostPreview(projectID, asked, host, online),
        queryFn: () => previewHostMessage(projectID, { ...(JSON.parse(asked) as typeof message), host_id: host || undefined, online }),
        placeholderData: keepPreviousData,
        gcTime: 0,
    });
    return { answer: query.data, error: query.error, retry: query.refetch, host, setHost, online, setOnline };
}
