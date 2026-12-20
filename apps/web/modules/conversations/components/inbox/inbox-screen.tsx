"use client";

import { useCallback, useState } from "react";
import { ExpiredConnectionBanner } from "@/modules/settings";
import { useWorkspace } from "@/components/layout/workspace-context";
import { useT } from "@/lib/i18n/provider";
import { useChannelConnections } from "../../hooks/use-channel-connections";
import { useConversationStream } from "../../hooks/use-conversation-stream";
import { useDeskDirectory } from "../../hooks/use-desk-directory";
import { useDeskSummary } from "../../hooks/use-desk-summary";
import { useInboxConversations } from "../../hooks/use-inbox-conversations";
import { useTenantMembers } from "../../hooks/use-tenant-members";
import { ConversationList } from "./conversation-list";
import { ThreadPanel } from "./thread-panel";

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
  const directory = useDeskDirectory(tenantID, refresh);
  const summary = useDeskSummary(tenantID, refresh);
  const reloadList = () => setRefresh((v) => v + 1);
  if (!tenant) return null;
  // Small screens show the list or the open conversation, not both.
  const listOnly = selected ? "hidden lg:flex" : "flex";
  return (
    // Large screens: the desk fills the whole viewport (the shell has no header and gives this page no padding);
    // the columns scroll inside so the reply bar stays at the bottom of the screen.
    <div className="flex flex-col lg:h-dvh">
      <ExpiredConnectionBanner tenant={tenant.id} connections={connections ?? []} owner={isOwner} />
      <div className="flex min-h-0 flex-1">
        <ConversationList
          tenantID={tenant.id}
          owner={isOwner}
          members={members}
          directory={directory}
          list={list}
          summary={summary}
          live={streamStatus === "live"}
          onOpenWaiting={() => {
            list.setFilter("waiting");
            reloadList();
          }}
          onRefresh={reloadList}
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
            directory={directory}
            subscribe={subscribe}
            onChanged={reloadList}
            onBack={() => setSelected("")}
          />
        ) : (
          <div className="hidden min-w-0 flex-1 items-center justify-center p-8 text-center text-muted lg:flex">
            {t("desk.selectPrompt")}
          </div>
        )}
      </div>
    </div>
  );
}
