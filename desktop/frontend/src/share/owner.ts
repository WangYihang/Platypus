import { stayConnected } from "./socket";

// The owner's side of something shared: internal/share/people.go.

export interface Guest {
    id: number;
    name: string;
    /** An administrator who looks on without a share. */
    uninvited?: boolean;
    asks?: boolean;
}

export interface Shared {
    shared: boolean;
    guests: Guest[];
    /** The ID of the guest who may type. */
    typing?: number;
}

/** Where a guest has the pointer on a desktop. */
export interface Pointer {
    x: number;
    y: number;
    name?: string;
}

export type OwnerMessage = { type: "share" | "unshare" | "take_back" } | { type: "allow" | "refuse"; guest: number };

export interface OwnShare extends Shared {
    id: string;
    pointer?: Pointer;
    tell: (message: OwnerMessage) => void;
}

type FromServer = ({ type: "state" } & Shared) | ({ type: "pointer" } & Pointer);

/** Follows who looks on at what this page opened under id. It gives nothing while the
 *  server cannot be reached, which stops guests from typing too. */
export function followGuests(id: string, onChange: (share: OwnShare | undefined) => void): () => void {
    let send: (data: string) => void = () => {};
    let now: OwnShare | undefined;
    const change = (share?: OwnShare) => onChange((now = share));
    return stayConnected(`/api/v1/shared/${encodeURIComponent(id)}/owner/ws`, {
        onOpen: (to) => (send = to),
        onMessage: (data) => {
            if (typeof data !== "string") return;
            const message = JSON.parse(data) as FromServer;
            if (message.type === "pointer") return now && change({ ...now, pointer: message });
            const { shared, guests, typing } = message;
            change({ id, shared, guests: guests ?? [], typing, pointer: typing ? now?.pointer : undefined, tell: (m) => send(JSON.stringify(m)) });
        },
        onAway: () => change(),
        onEnd: () => change(),
    });
}
