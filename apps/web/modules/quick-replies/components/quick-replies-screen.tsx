"use client";

import { useState } from "react";
import { Button } from "@hexta/ui";
import { ConfirmDialog, ConflictBanner, Notice } from "@/components/primitives";
import { useWorkspace } from "@/components/layout/workspace-context";
import { useT } from "@/lib/i18n/provider";
import { useQuickReplies } from "../hooks/use-quick-replies";
import { useQuickReplyEditor } from "../hooks/use-quick-reply-editor";
import { quickReplyLimits } from "../types";
import { QuickReplyForm } from "./quick-reply-form";
import { QuickReplyList } from "./quick-reply-list";

/**
 * Settings › Quick replies: canned texts staff insert into the reply box from the desk and edit before sending.
 * Every member reads them; only the owner creates, edits and deletes.
 */
export function QuickRepliesScreen() {
  const { tenant, isOwner } = useWorkspace();
  const t = useT();
  const tenantID = tenant?.id ?? "";
  const [revision, setRevision] = useState(0);
  const list = useQuickReplies(tenantID, revision);
  const editor = useQuickReplyEditor(tenantID, () => setRevision((value) => value + 1));
  const full = list.rows.length >= quickReplyLimits.count;

  return (
    <div className="max-w-3xl space-y-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 className="text-lg font-semibold">{t("quickReplies.title")}</h2>
          <p className="mt-1 text-sm text-muted">{t("quickReplies.intro")}</p>
        </div>
        {isOwner && !editor.editing && (
          <Button type="button" disabled={editor.busy || full} onClick={() => editor.open("new")}>
            {t("quickReplies.add")}
          </Button>
        )}
      </div>
      {editor.conflict ? (
        <ConflictBanner message={t("quickReplies.conflict")} actionLabel={t("quickReplies.reload")} onReload={editor.reload} />
      ) : (
        <Notice error={editor.error} success={editor.notice ? t(`quickReplies.notice.${editor.notice}`) : ""} />
      )}
      {isOwner && full && <p className="text-sm text-muted">{t("quickReplies.full", { max: quickReplyLimits.count })}</p>}
      {!isOwner && <p className="text-sm text-muted">{t("quickReplies.ownerOnly")}</p>}
      {editor.editing && (
        <QuickReplyForm
          creating={editor.editing === "new"}
          form={editor.form}
          valid={editor.valid}
          busy={editor.busy}
          onChange={editor.change}
          onSave={editor.save}
          onCancel={editor.close}
        />
      )}
      <QuickReplyList list={list} canManage={isOwner} busy={editor.busy} onEdit={editor.open} onDelete={editor.askDelete} />
      <ConfirmDialog
        open={editor.deleting !== null}
        title={t("quickReplies.confirmDelete.title")}
        confirmLabel={t("quickReplies.confirmDelete.action")}
        cancelLabel={t("common.cancel")}
        busy={editor.busy}
        onCancel={() => editor.askDelete(null)}
        onConfirm={editor.confirmDelete}
      >
        <p>{t("quickReplies.confirmDelete.body", { title: editor.deleting?.title ?? "" })}</p>
      </ConfirmDialog>
    </div>
  );
}
