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

export type OwnerMessage = { type: "share" | "unshare" | "take_back" } | { type: "allow" | "refuse"; guest: number };

export interface OwnShare extends Shared {
    id: string;
    tell: (message: OwnerMessage) => void;
}

/** Follows who looks on at what this page opened under id. It gives nothing while the
 *  server cannot be reached, which stops guests from typing too. */
export function followGuests(id: string, onChange: (share: OwnShare | undefined) => void): () => void {
    let send: (data: string) => void = () => {};
    return stayConnected(`/api/v1/shared/${encodeURIComponent(id)}/owner/ws`, {
        onOpen: (to) => (send = to),
        onMessage: (data) => {
            if (typeof data !== "string") return;
            const { shared, guests, typing } = JSON.parse(data) as Shared;
            onChange({ id, shared, guests: guests ?? [], typing, tell: (message) => send(JSON.stringify(message)) });
        },
        onAway: () => onChange(undefined),
        onEnd: () => onChange(undefined),
    });
}
