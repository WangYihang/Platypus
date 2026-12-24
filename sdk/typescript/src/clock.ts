/** The tests replace it, so that a pause takes no time. */
export const clock = {
    sleep: (seconds: number) => new Promise<void>((resolve) => setTimeout(resolve, seconds * 1000)),
};
