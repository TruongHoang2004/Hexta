"use client";

import { useCallback, useState } from "react";
import { ExpiredConnectionBanner } from "@/modules/settings";
import { secondaryClass } from "@/components/primitives";
import { useWorkspace } from "@/components/layout/workspace-context";
import { useT } from "@/lib/i18n/provider";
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
  const waitingCount = useWaitingCount(tenantID, refresh);
  const reloadList = () => setRefresh((v) => v + 1);
  if (!tenant) return null;
  // Small screens show the list or the open conversation, not both; the page intro is hidden with the list.
  const listOnly = selected ? "hidden lg:flex" : "flex";
  return (
    <div className="space-y-4">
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
      <p role="note" className={`${selected ? "hidden lg:block" : ""} rounded-lg border border-border bg-surface p-3 text-sm text-muted`}>
        {t("desk.notice")}
      </p>
      <ExpiredConnectionBanner tenant={tenant.id} connections={connections ?? []} owner={isOwner} />
      <div className="flex flex-wrap items-start gap-4">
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
            subscribe={subscribe}
            onChanged={reloadList}
            onBack={() => setSelected("")}
          />
        ) : (
          <div className="hidden flex-[999_1_420px] rounded-xl border border-dashed border-border p-8 text-center text-muted lg:block">
            {t("desk.selectPrompt")}
          </div>
        )}
      </div>
    </div>
  );
}
