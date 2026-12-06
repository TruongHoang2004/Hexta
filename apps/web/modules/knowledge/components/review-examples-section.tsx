"use client";

import { Button } from "@hexta/ui";
import { ConfirmDialog, EmptyState, Pager, SegmentedFilter, StatusChip, inputClass, type ChipTone } from "@/components/primitives";
import { useLocale, useT } from "@/lib/i18n/provider";
import { useReviewExamples } from "../hooks/use-review-examples";
import type { ReviewExample, ReviewOutcome, ReviewPriority, ReviewSort } from "../types";
import { KnowledgeSyncChip } from "./knowledge-sync-chip";

const outcomeTone: Record<ReviewOutcome, ChipTone> = { sent: "success", edited: "warning", discarded: "danger" };
const priorities: ReviewPriority[] = [2, 1, 0];

/**
 * Knowledge › Review examples (owner decision 2026-12-04): every AI answer staff sent, edited or discarded, masked of
 * customer data, which the bot reads as guidance for similar questions. Filter by outcome, sort by priority; the
 * owner sets each example's priority or deletes it.
 */
export function ReviewExamplesSection({ tenantID }: { tenantID: string }) {
  const t = useT();
  const list = useReviewExamples(tenantID);
  const outcomes: { value: ReviewOutcome | "all"; label: string }[] = [
    { value: "all", label: t("reviewExamples.outcome.all") },
    { value: "edited", label: t("reviewExamples.outcome.edited") },
    { value: "sent", label: t("reviewExamples.outcome.sent") },
    { value: "discarded", label: t("reviewExamples.outcome.discarded") },
  ];
  const sorts: { value: ReviewSort; label: string }[] = [
    { value: "priority", label: t("reviewExamples.sort.priority") },
    { value: "newest", label: t("reviewExamples.sort.newest") },
  ];
  return (
    <section aria-labelledby="review-examples" className="space-y-4 rounded-xl border border-border bg-surface p-5">
      <div className="space-y-1">
        <h3 id="review-examples" className="font-semibold">
          {t("reviewExamples.title")}
        </h3>
        <p className="text-sm text-muted">{t("reviewExamples.intro")}</p>
      </div>
      <div className="flex flex-wrap items-center gap-3">
        <SegmentedFilter
          label={t("reviewExamples.filterLabel")}
          options={outcomes}
          value={list.outcome || "all"}
          onChange={(value) => list.setOutcome(value === "all" ? "" : value)}
        />
        <SegmentedFilter label={t("reviewExamples.sortLabel")} options={sorts} value={list.sort} onChange={list.setSort} />
      </div>
      {list.error && (
        <p role="alert" className="text-sm text-error">
          {list.error}
        </p>
      )}
      {list.loading && !list.rows.length ? (
        <p role="status">{t("reviewExamples.loading")}</p>
      ) : !list.rows.length ? (
        !list.error && <EmptyState title={t("reviewExamples.emptyTitle")} description={t("reviewExamples.emptyBody")} />
      ) : (
        <ul className="space-y-3">
          {list.rows.map((row) => (
            <ReviewExampleItem
              key={row.id}
              example={row}
              canManage={list.canManage}
              busy={list.busy}
              onPriority={(priority) => void list.setPriority(row, priority)}
              onDelete={() => list.askDelete(row)}
            />
          ))}
        </ul>
      )}
      <Pager page={list.page} total={list.total} onChange={list.setPage} disabled={list.loading} />
      <ConfirmDialog
        open={list.deleting !== null}
        title={t("reviewExamples.confirmDelete.title")}
        confirmLabel={t("reviewExamples.confirmDelete.action")}
        cancelLabel={t("common.cancel")}
        busy={list.busy}
        onCancel={() => list.askDelete(null)}
        onConfirm={list.confirmDelete}
      >
        <p>{t("reviewExamples.confirmDelete.body")}</p>
      </ConfirmDialog>
    </section>
  );
}

function ReviewExampleItem({
  example,
  canManage,
  busy,
  onPriority,
  onDelete,
}: {
  example: ReviewExample;
  canManage: boolean;
  busy: boolean;
  onPriority: (priority: ReviewPriority) => void;
  onDelete: () => void;
}) {
  const t = useT();
  const locale = useLocale();
  const headingID = `review-example-${example.id}`;
  const priorityID = `review-priority-${example.id}`;
  return (
    <li aria-labelledby={headingID} className="space-y-2 rounded-lg border border-border bg-background p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <StatusChip tone={outcomeTone[example.outcome]}>{t(`reviewExamples.outcome.${example.outcome}`)}</StatusChip>
          {!canManage && <StatusChip tone="neutral">{t(`reviewExamples.priority.${example.priority}`)}</StatusChip>}
          <span className="text-xs text-muted">{new Date(example.created_at).toLocaleString(locale)}</span>
        </div>
        <KnowledgeSyncChip state={example.sync_state} error={example.sync_error} />
      </div>
      <dl className="space-y-1 text-sm">
        <div>
          <dt id={headingID} className="text-xs text-muted">
            {t("reviewExamples.question")}
          </dt>
          <dd className="whitespace-pre-line break-words">{example.question}</dd>
        </div>
        <div>
          <dt className="text-xs text-muted">{t("reviewExamples.aiText")}</dt>
          <dd className={`whitespace-pre-line break-words ${example.outcome === "discarded" ? "line-through opacity-70" : ""}`}>
            {example.ai_text}
          </dd>
        </div>
        {example.outcome === "edited" && example.final_text && (
          <div>
            <dt className="text-xs text-muted">{t("reviewExamples.finalText")}</dt>
            <dd className="whitespace-pre-line break-words font-medium">{example.final_text}</dd>
          </div>
        )}
      </dl>
      {canManage && (
        <div className="flex flex-wrap items-center gap-2">
          <label htmlFor={priorityID} className="text-sm text-muted">
            {t("reviewExamples.priorityLabel")}
          </label>
          <select
            id={priorityID}
            className={`${inputClass} w-auto`}
            value={example.priority}
            disabled={busy}
            onChange={(e) => onPriority(Number(e.target.value) as ReviewPriority)}
          >
            {priorities.map((value) => (
              <option key={value} value={value}>
                {t(`reviewExamples.priority.${value}`)}
              </option>
            ))}
          </select>
          <Button type="button" variant="outline" size="sm" disabled={busy} onClick={onDelete}>
            {t("reviewExamples.delete")}
          </Button>
        </div>
      )}
    </li>
  );
}
