import { QueryCache, QueryClient } from "@tanstack/react-query";

import { NoAnswerError } from "@/lib/answer";
import { ApiError, isForbidden } from "@/lib/apiError";
import { qk } from "@/lib/queryKeys";

/** The one QueryClient for all pages. Data is fresh for 30 s and read again
 *  on focus; one retry bridges a short failure without hiding a real one. */
export function newQueryClient(): QueryClient {
    const client: QueryClient = new QueryClient({
        queryCache: new QueryCache({
            onError: (error, query) => {
                // Deleted, or not the user's to see any more: what came before is not
                // shown as if it were still so. An offline host has a code of its own.
                if (!(error instanceof ApiError) || error.code !== "not_found") return;
                query.setState({ data: undefined });
                // It may be the whole project, which is not listed then.
                void client.invalidateQueries({ queryKey: qk.projects() }, { cancelRefetch: false });
            },
        }),
        defaultOptions: {
            queries: {
                staleTime: 30_000,
                refetchOnWindowFocus: true,
                // A role that may not does not on the second try either, and
                // after no answer the user has waited long enough.
                retry: (failures, error) => failures < 1 && !isForbidden(error) && !(error instanceof NoAnswerError),
            },
        },
    });
    return client;
}
