"use client";

import { useState } from "react";
import { Checkbox, Textarea } from "@hexta/ui";
import { EmptyState, Field, buttonClass, secondaryClass } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import { useApprovalSelection } from "../hooks/use-approval-selection";
import { publishingPosts } from "../services/posts";
import type { PostView } from "./post-workspace";

interface Props {
  tenantID: string;
  view: PostView;
  authorName: (id: string) => string;
}

/** Waiting posts the person may approve, one at a time or many at once with a note. */
export function ApprovalList({ tenantID, view, authorName }: Props) {
  const t = useT();
  const approvable = new Set(view.channels.filter((c) => c.can_approve).map((c) => c.channel_id));
  const posts = view.posts.filter((post) => approvable.has(post.channel_id));
  const selection = useApprovalSelection(posts);
  const [note, setNote] = useState("");
  if (!posts.length) return <EmptyState title={approvable.size ? t("posts.approvals.empty") : t("posts.approvals.noRole")} />;

  async function decide(decision: "approve" | "reject") {
    // A rejected request changes nothing; the list reloads and changed posts drop out of the selection.
    if (await view.run(() => publishingPosts.review(tenantID, selection.selected, decision, note.trim()))) {
      selection.all(false);
      setNote("");
    }
  }

  const count = selection.selected.length;
  return (
    <div className="space-y-3">
      <div className="space-y-3 rounded-xl border border-border bg-surface p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <label className="flex items-center gap-2 text-sm">
            <Checkbox checked={count === posts.length} onCheckedChange={(next) => selection.all(next === true)} />
            {t("posts.approvals.selectAll")}
          </label>
          <span role="status" className="text-sm text-muted">
            {t("posts.approvals.selected", { count })}
          </span>
        </div>
        <Field title={t("posts.approvals.note")}>
          <Textarea rows={2} maxLength={1000} value={note} onChange={(event) => setNote(event.target.value)} />
        </Field>
        <div className="flex flex-wrap gap-2">
          <button type="button" className={buttonClass} disabled={view.busy || !count} onClick={() => void decide("approve")}>
            {t("posts.approvals.approve")}
          </button>
          <button type="button" className={secondaryClass} disabled={view.busy || !count} onClick={() => void decide("reject")}>
            {t("posts.approvals.reject")}
          </button>
        </div>
        {selection.changed && <p className="text-sm text-muted">{t("posts.approvals.changed")}</p>}
      </div>
      <ul className="space-y-3">
        {posts.map((post) => (
          <li key={post.id} className="flex items-start gap-3">
            <Checkbox
              className="mt-5"
              aria-label={t("posts.approvals.select", {
                channel: view.channels.find((c) => c.channel_id === post.channel_id)?.name ?? "",
              })}
              checked={selection.has(post)}
              onCheckedChange={(next) => selection.toggle(post, next === true)}
            />
            <div className="min-w-0 flex-1 space-y-1">
              <p className="text-xs text-muted">{t("posts.approvals.author", { name: authorName(post.created_by) })}</p>
              {view.card(post)}
            </div>
          </li>
        ))}
      </ul>
    </div>
  );
}
