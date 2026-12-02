"use client";

import { Button } from "@hexta/ui";
import { EmptyState } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import type { useQuickReplies } from "../hooks/use-quick-replies";
import type { QuickReply } from "../types";

interface Props {
  list: ReturnType<typeof useQuickReplies>;
  /** Edit and delete are shown only to the owner; the API authorizes them again. */
  canManage: boolean;
  busy: boolean;
  onEdit: (reply: QuickReply) => void;
  onDelete: (reply: QuickReply) => void;
}

/** The tenant's quick replies with loading, error and empty states. */
export function QuickReplyList({ list, canManage, busy, onEdit, onDelete }: Props) {
  const t = useT();
  return (
    <section aria-labelledby="quick-reply-list" className="space-y-4 rounded-xl border border-border bg-surface p-5">
      <h3 id="quick-reply-list" className="font-semibold">
        {t("quickReplies.list", { count: list.rows.length })}
      </h3>
      {list.error && (
        <p role="alert" className="text-sm text-error">
          {list.error}
        </p>
      )}
      {list.loading && !list.rows.length ? (
        <p role="status">{t("quickReplies.loading")}</p>
      ) : !list.rows.length ? (
        !list.error && (
          <EmptyState
            title={t("quickReplies.emptyTitle")}
            description={canManage ? t("quickReplies.emptyOwner") : t("quickReplies.emptyMember")}
          />
        )
      ) : (
        <ul className="divide-y divide-border">
          {list.rows.map((row) => (
            <li key={row.id} className="flex flex-wrap items-start justify-between gap-3 py-3">
              <div className="min-w-0 flex-1 space-y-1">
                <p className="break-words font-medium">{row.title}</p>
                <p className="line-clamp-2 whitespace-pre-line break-words text-sm text-muted">{row.body}</p>
              </div>
              {canManage && (
                <div className="flex gap-2">
                  <Button type="button" variant="outline" size="sm" disabled={busy} onClick={() => onEdit(row)}>
                    {t("quickReplies.edit")}
                  </Button>
                  <Button type="button" variant="outline" size="sm" disabled={busy} onClick={() => onDelete(row)}>
                    {t("quickReplies.delete")}
                  </Button>
                </div>
              )}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
