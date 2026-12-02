"use client";

/** History entry with a centered date pill where the messages of a new calendar day start. */
export function DayDivider({ label }: { label: string }) {
  return (
    <li className="flex justify-center py-1">
      <span className="rounded-full bg-border/60 px-3 py-0.5 text-xs text-muted">{label}</span>
    </li>
  );
}
