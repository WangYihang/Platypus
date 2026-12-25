type Listener = () => void;
const listeners = new Set<Listener>();

/** Calls back after something on a host changed: a file, a service or a container. */
export function onChange(listener: Listener): () => void {
    listeners.add(listener);
    return () => listeners.delete(listener);
}

export const changed = () => listeners.forEach((l) => l());
