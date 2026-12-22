// The events of terminals, from App.web.ts to Terminal.tsx.

type Handler = (...args: any[]) => void;

const bus = new EventTarget();
// Track all handlers keyed by event name so EventsOff can remove them
// without callers holding a reference to the specific Handler.
const handlers = new Map<string, Set<EventListener>>();

export function EventsOn(name: string, fn: Handler): void {
    const listener: EventListener = (ev) => {
        const detail = (ev as CustomEvent).detail;
        if (Array.isArray(detail)) {
            fn(...detail);
        } else {
            fn(detail);
        }
    };
    if (!handlers.has(name)) handlers.set(name, new Set());
    handlers.get(name)!.add(listener);
    bus.addEventListener(name, listener);
}

export function EventsOff(name: string, ..._fns: Handler[]): void {
    const set = handlers.get(name);
    if (!set) return;
    for (const l of set) bus.removeEventListener(name, l);
    handlers.delete(name);
}

export function emitEvent(name: string, ...args: any[]): void {
    const detail = args.length === 1 ? args[0] : args;
    bus.dispatchEvent(new CustomEvent(name, { detail }));
}
