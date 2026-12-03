"use client";

import { useCallback, useState } from "react";
import { ExpiredConnectionBanner } from "@/modules/settings";
import { secondaryClass } from "@/components/primitives";
import { useWorkspace } from "@/components/layout/workspace-context";
import { useT } from "@/lib/i18n/provider";
import { useAgentDirectory } from "../../hooks/use-agent-directory";
import { useChannelConnections } from "../../hooks/use-channel-connections";
import { useConversationStream } from "../../hooks/use-conversation-stream";
import { useInboxConversations } from "../../hooks/use-inbox-conversations";
import { useTenantMembers } from "../../hooks/use-tenant-members";
import { useWaitingCount } from "../../hooks/use-waiting-count";
import { ConversationList } from "./conversation-list";
import { ThreadPanel } from "./thread-panel";
import { WaitingStaffButton } from "./waiting-staff-button";

/** The desk: conversation list and the selected conversation. */
export function InboxScreen() {
  const { tenant, isOwner } = useWorkspace();
  const t = useT();
  const tenantID = tenant?.id ?? "";
  const [refresh, setRefresh] = useState(0);
  const [selected, setSelected] = useState("");
  // Pushed events reach the open conversation through `subscribe`; the list refreshes quietly from them.
  const [liveList, setLiveList] = useState(0);
  const onListChange = useCallback(() => setLiveList((v) => v + 1), []);
  const { status: streamStatus, subscribe } = useConversationStream(tenantID, onListChange);
  const list = useInboxConversations(tenantID, refresh, liveList);
  const { members, error: membersError } = useTenantMembers(tenantID);
  const connections = useChannelConnections(tenantID, refresh);
  const agents = useAgentDirectory(tenantID, refresh);
  const waitingCount = useWaitingCount(tenantID, refresh);
  const reloadList = () => setRefresh((v) => v + 1);
  if (!tenant) return null;
  // Small screens show the list or the open conversation, not both; the page intro is hidden with the list.
  const listOnly = selected ? "hidden lg:flex" : "flex";
  return (
    // Large screens: the desk fills the viewport under the shell header (4rem) and its padding (2 × 1.25rem); the
    // columns scroll inside so the reply bar stays at the bottom of the screen.
    <div className="flex flex-col gap-3 lg:h-[calc(100dvh-6.5rem)]">
      <div className={`${selected ? "hidden lg:flex" : "flex"} flex-wrap items-end justify-between gap-3`}>
        <div>
          <h1 className="text-2xl font-semibold">{t("desk.title")}</h1>
          <p className="mt-1 text-sm text-muted">{t("desk.subtitle")}</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <p role="status" className="text-xs text-muted">
            {streamStatus === "live" ? t("desk.liveOn") : t("desk.liveOff")}
          </p>
          <WaitingStaffButton
            count={waitingCount}
            active={list.filter === "waiting"}
            onOpen={() => {
              list.setFilter("waiting");
              reloadList();
            }}
          />
          <button type="button" className={secondaryClass} disabled={list.loading} onClick={reloadList}>
            {t("desk.refresh")}
          </button>
        </div>
      </div>
      <details className={`${selected ? "hidden lg:block" : ""} text-sm text-muted`}>
        <summary className="cursor-pointer select-none">{t("desk.noticeToggle")}</summary>
        <p role="note" className="mt-2 rounded-lg border border-border bg-surface p-3">
          {t("desk.notice")}
        </p>
      </details>
      <ExpiredConnectionBanner tenant={tenant.id} connections={connections ?? []} owner={isOwner} />
      <div className="flex min-h-0 flex-1 gap-4">
        <ConversationList
          tenantID={tenant.id}
          owner={isOwner}
          members={members}
          list={list}
          waitingCount={waitingCount}
          error={list.error || membersError}
          selected={selected}
          onSelect={setSelected}
          className={listOnly}
        />
        {selected ? (
          <ThreadPanel
            key={`${tenant.id}:${selected}`}
            tenantID={tenant.id}
            threadID={selected}
            owner={isOwner}
            members={members}
            connections={connections}
            agents={agents}
            subscribe={subscribe}
            onChanged={reloadList}
            onBack={() => setSelected("")}
          />
        ) : (
          <div className="hidden min-w-0 flex-1 rounded-xl border border-dashed border-border p-8 text-center text-muted lg:block">
            {t("desk.selectPrompt")}
          </div>
        )}
      </div>
    </div>
  );
}
