import * as React from "react"

import StatusDot from "@/components/StatusDot"
import type { Tone } from "@/layout/theme"
import { cn } from "@/lib/cn"

const TONES: Record<Tone, string> = {
  neutral: "border-border text-text-secondary",
  success: "bg-success-soft text-success",
  warning: "bg-warning-soft text-warning",
  danger: "bg-danger-soft text-danger",
  critical: "bg-danger-solid text-on-solid",
  info: "bg-info-soft text-info",
}

// Badge is the only label for a status, a count or a tag. With `dot` it is
// a dot and plain text, for a state such as online; without, a tinted box.
// The text says what the colour means, so colour is never the only signal.
// Machine values (tags, capabilities, IDs) add className="font-mono".
export function Badge({
  tone = "neutral",
  dot = false,
  className,
  children,
  ...props
}: React.ComponentProps<"span"> & { tone?: Tone; dot?: boolean }) {
  return (
    <span
      data-slot="badge"
      data-tone={tone}
      className={cn(
        "inline-flex w-fit max-w-full shrink-0 items-center gap-1 text-xs font-medium whitespace-nowrap [&>svg]:size-3 [&>svg]:shrink-0",
        dot
          ? "gap-1.5 text-text-secondary"
          : cn("rounded-sm border border-transparent px-1.5 py-0.5", TONES[tone]),
        className
      )}
      {...props}
    >
      {dot && <StatusDot tone={tone} />}
      {children}
    </span>
  )
}
