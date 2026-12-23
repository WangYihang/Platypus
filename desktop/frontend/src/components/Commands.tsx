import Mono from "@/components/Mono";

/** Text with its commands, which are between backticks, as code. */
export default function Commands({ text }: { text: string }) {
    return text.split("`").map((part, i) => (i % 2 ? <Mono key={i}>{part}</Mono> : part));
}
