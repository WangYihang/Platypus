// uploadQuestions.ts: what uploads ask the user. An upload goes on while
// the user is on another page, so its questions are kept here, for
// components/UploadQuestions.tsx to show one after another.

import type { ReplaceQuestion } from "./upload-parts";

export interface PendingQuestion extends ReplaceQuestion {
    answer: (yes: boolean) => void;
}

let pending: PendingQuestion[] = [];
const listeners = new Set<() => void>();

function set(next: PendingQuestion[]) {
    pending = next;
    for (const fn of listeners) fn();
}

/** Resolves with whether the user wants the file replaced. */
export function askReplace(q: ReplaceQuestion): Promise<boolean> {
    return new Promise((resolve) => {
        const item: PendingQuestion = {
            ...q,
            answer: (yes) => {
                set(pending.filter((p) => p !== item));
                resolve(yes);
            },
        };
        set([...pending, item]);
    });
}

export const firstQuestion = (): PendingQuestion | undefined => pending[0];

export function onQuestionsChange(fn: () => void): () => void {
    listeners.add(fn);
    return () => listeners.delete(fn);
}
