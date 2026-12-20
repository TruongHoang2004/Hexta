"use client";

/**
 * History entry with centered text marking where a session starts or closed, or where a stretch waiting for staff
 * starts (`tone="warning"` for the present wait). With an `id` it is a jump target for the session list.
 */
export function TurnDivider({
  id,
  tone = "muted",
  children,
}: {
  id?: string;
  tone?: "muted" | "warning";
  children: string;
}) {
  return (
    <li
      id={id}
      tabIndex={id ? -1 : undefined}
      className={`flex scroll-mt-2 items-center gap-3 text-xs focus-visible:outline focus-visible:outline-2 focus-visible:outline-primary ${
        tone === "warning" ? "text-warning" : "text-muted"
      }`}
    >
      <span aria-hidden="true" className={`h-px flex-1 ${tone === "warning" ? "bg-warning/50" : "bg-border"}`} />
      <span className="text-center">{children}</span>
      <span aria-hidden="true" className={`h-px flex-1 ${tone === "warning" ? "bg-warning/50" : "bg-border"}`} />
    </li>
  );
}
