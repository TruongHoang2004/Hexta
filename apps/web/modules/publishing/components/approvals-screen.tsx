"use client";

import { useWorkspace } from "@/components/layout/workspace-context";
import { useT } from "@/lib/i18n/provider";
import { useAuthors } from "../hooks/use-authors";
import { ApprovalList } from "./approval-list";
import { PostWorkspace } from "./post-workspace";

/** Posts waiting for approval. */
export function ApprovalsScreen() {
  const { tenant } = useWorkspace();
  const t = useT();
  const tenantID = tenant?.id ?? "";
  const authorName = useAuthors(tenantID);
  return (
    <PostWorkspace title={t("posts.approvals.title")} query={{ status: "pending_approval" }}>
      {(view) => <ApprovalList tenantID={tenantID} view={view} authorName={authorName} />}
    </PostWorkspace>
  );
}
