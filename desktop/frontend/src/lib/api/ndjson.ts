/** Calls onLine for each line of an answer as it comes, until it returns true
 *  for the last one. */
export async function readLines(response: Response, onLine: (line: string) => boolean): Promise<void> {
    const reader = response.body!.pipeThrough(new TextDecoderStream()).getReader();
    for (let rest = ""; ; ) {
        const { done, value } = await reader.read();
        if (done) return;
        const lines = (rest + value).split("\n");
        rest = lines.pop()!;
        if (lines.some(onLine)) return;
    }
}
