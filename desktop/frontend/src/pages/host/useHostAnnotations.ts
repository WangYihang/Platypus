import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { getHostAnnotations } from "@/lib/api";
import { deniedPermission } from "@/lib/deniedPermission";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";

// useHostAnnotations is a host's note and tags (#501), and whether the
// caller may edit them: the server says so in can_edit.
export function useHostAnnotations(projectID: string, hostID: string) {
    return useQuery({
        queryKey: qk.hostAnnotations(projectID, hostID),
        queryFn: () => getHostAnnotations(projectID, hostID),
    });
}

// useAnnotate runs one kind of edit and reloads what shows it: the
// annotations and the host list, with its tag chips and tag filter.
export function useAnnotate<T>(projectID: string, hostID: string, edit: (value: T) => Promise<unknown>, onDone?: () => void) {
    const queryClient = useQueryClient();
    const reload = () => queryClient.invalidateQueries({ queryKey: qk.hostAnnotations(projectID, hostID) });
    return useMutation({
        mutationFn: edit,
        onSuccess: () => {
            void reload();
            void queryClient.invalidateQueries({ queryKey: qk.hosts(projectID) });
            onDone?.();
        },
        onError: (e) => {
            // A 403 may mean the caller's role changed: refresh can_edit.
            if (deniedPermission(e)) void reload();
        },
    });
}

// annotateError is a failed edit in words. The server is authoritative on
// both permission and validation, so its message is shown as is.
export function annotateError(e: unknown): string | null {
    if (!e) return null;
    const permission = deniedPermission(e);
    return permission ? `You need the ${permission} permission to edit notes and tags.` : humanizeError(e);
}
