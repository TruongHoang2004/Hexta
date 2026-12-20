import type { ReactNode } from "react";

/** A titled panel around one chart; the chart itself carries its accessible name. */
export function ChartCard({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="rounded-xl border border-border bg-surface p-4">
      <h3 className="mb-3 text-sm font-semibold">{title}</h3>
      <div className="h-64 text-xs">{children}</div>
    </section>
  );
}
