import * as React from "react"
import { AlertTriangle, CheckCircle2, CircleAlert, Info } from "lucide-react"

import { cn } from "@/lib/cn"

export type AlertTone = "neutral" | "info" | "success" | "warning" | "danger"

const ICONS: Record<AlertTone, React.ReactNode> = {
  neutral: <Info />,
  info: <Info className="text-info" />,
  success: <CheckCircle2 className="text-success" />,
  warning: <AlertTriangle className="text-warning" />,
  danger: <CircleAlert className="text-danger" />,
}

const BORDERS: Record<AlertTone, string> = {
  neutral: "border-border",
  info: "border-info",
  success: "border-success",
  warning: "border-warning",
  danger: "border-danger",
}

// Alert is the bordered row for a message about the content next to it:
// icon, optional title, text and an optional action. For a failed request
// use InlineError.
export function Alert({
  tone = "neutral",
  icon = ICONS[tone],
  title,
  action,
  className,
  children,
  ...props
}: Omit<React.ComponentProps<"div">, "title"> & {
  tone?: AlertTone
  icon?: React.ReactNode
  title?: React.ReactNode
  action?: React.ReactNode
}) {
  return (
    <div
      data-slot="alert"
      data-tone={tone}
      role={tone === "danger" || tone === "warning" ? "alert" : "status"}
      className={cn(
        "flex w-full flex-wrap items-center gap-x-3 gap-y-2 rounded-lg border px-4 py-2.5 text-sm text-text-secondary",
        BORDERS[tone],
        className
      )}
      {...props}
    >
      <div className="flex min-w-0 flex-1 basis-60 items-start gap-3 [&>svg]:mt-0.5 [&>svg]:size-4 [&>svg]:shrink-0">
        {icon}
        <div className="min-w-0 flex-1 break-words">
          {title && <div className="font-medium text-text-primary">{title}</div>}
          {children}
        </div>
      </div>
      {action}
    </div>
  )
}
