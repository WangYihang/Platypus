import { Loader2 } from "lucide-react"

import { cn } from "@/lib/cn"

// Spinner is the only spinning icon. In a button use <Button loading>, for
// a panel or page <StateView state="loading">.
export function Spinner({ className }: { className?: string }) {
  return <Loader2 data-slot="spinner" aria-hidden className={cn("size-4 shrink-0 animate-spin", className)} />
}
