/** Shared chart styling on the app's theme variables, so charts follow light and dark mode. */
export const chartColors = {
  primary: "var(--primary)",
  success: "var(--success)",
  warning: "var(--warning)",
  error: "var(--error)",
  muted: "var(--muted)",
  grid: "var(--border)",
} as const;

export const tooltipStyle = {
  backgroundColor: "var(--surface)",
  border: "1px solid var(--border)",
  borderRadius: 6,
  color: "var(--foreground)",
} as const;

export const axisTick = { fill: "var(--muted)", fontSize: 11 } as const;
