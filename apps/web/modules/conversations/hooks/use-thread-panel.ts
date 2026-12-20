"use client";

import { useMemo, useState } from "react";
import type { TenantMember } from "@hexta/sdk";
import { useT } from "@/lib/i18n/provider";
import { useMemberName } from "@/lib/members";
import { platformLabel, type ChannelConnection } from "@/modules/settings";
import { useAuthStore } from "@/store/useAuthStore";
import { botMode, deskAccess, teamMembers, type DeskDirectory, type Viewer } from "../services/desk-actions";
import { openSession, resentReplies, withLatestSession } from "../services/history";
import type { MessagingMessage, MessagingSession, MessagingTurn } from "../services/messaging";
import { canResend, handlerName, latestSession, replyLock, threadPlatform } from "../utils";
import { useAttachmentUploads } from "./use-attachment-uploads";
import type { StreamListener } from "./use-conversation-stream";
import { useDeskCommands } from "./use-desk-commands";
import { useMediaRefresh } from "./use-media-refresh";
import { useMessageResend } from "./use-message-resend";
import { useReplySender } from "./use-reply-sender";
import { useSessionJump } from "./use-session-jump";
import { useSessions } from "./use-sessions";
import { useThread } from "./use-thread";

/** A session dialog of the thread: closing the open session, or recording a closed one's outcome. */
export type SessionDialog = { mode: "close" | "outcome"; turn: MessagingTurn } | null;

/**
 * Everything the selected conversation needs: the conversation and its sessions, what the viewer may do in its
 * current state (take, take over, release, return to the bot, close, assign, reply), the reply box with its uploads
 * keyed by the open session the viewer handles, resends, session jumps and the thread's dialogs. Every change reloads
 * the conversation and tells the desk (`onChanged`) so the list follows.
 */
export function useThreadPanel(args: {
  tenantID: string;
  threadID: string;
  owner: boolean;
  members: TenantMember[];
  connections: ChannelConnection[] | null;
  directory: DeskDirectory | null;
  subscribe: (listener: StreamListener) => () => void;
  onChanged: () => void;
}) {
  const { tenantID, threadID, owner, members, connections, directory, subscribe, onChanged } = args;
  const t = useT();
  const memberName = useMemberName(members);
  const userID = useAuthStore((state) => state.user?.id);
  const thread = useThread({ tenantID, threadID, subscribe });
  const { detail } = thread;
  const conversation = detail?.conversation;
  const turn = conversation?.turn ?? null;
  const agent = detail?.agent;
  const platform = threadPlatform(detail);
  const changed = () => {
    thread.reload();
    onChanged();
  };
  const commands = useDeskCommands({ tenantID, conversation, onChanged: changed });
  const sessions = useSessions({
    tenantID,
    threadID,
    // Re-read the sessions whenever the conversation's state, its latest session or its newest message changes.
    refresh: `${conversation?.thread.version}:${turn?.id}:${turn?.version}:${conversation?.thread.last_seq}`,
    onChanged: changed,
  });
  // The conversation's latest session joins the list as soon as the conversation shows it, so its divider and the
  // open session do not wait for the session list to reload.
  const lastSeq = conversation?.thread.last_seq ?? 0;
  const latest = useMemo(() => (turn ? latestSession(turn, lastSeq) : null), [turn, lastSeq]);
  const sessionItems = useMemo(() => withLatestSession(sessions.items, latest), [sessions.items, latest]);
  const team = teamMembers(directory, agent?.team_id);
  const teamName = (agent?.team_id && directory?.teams[agent.team_id]?.name) || "";
  const viewer: Viewer = { userID, owner, team };
  const access = deskAccess({ state: conversation?.thread.state, turn, agent, viewer });
  const memberHandler = turn?.lifecycle === "open" && turn.handler_kind === "member" ? turn.handler_member_id : null;
  const lock = replyLock({
    t,
    detail,
    access,
    connections,
    channelName: platform ? platformLabel[platform] : "",
    handlerName: memberName(memberHandler),
    teamName,
  });
  const current = openSession(sessionItems, turn?.id);
  const media = useMediaRefresh({ detail, poll: thread.poll });
  // Uploads belong to the open session the viewer handles; a new session or losing it drops them.
  const uploads = useAttachmentUploads({ tenantID, turnID: access.handling && turn ? turn.id : null, platform });
  const sender = useReplySender({
    tenantID,
    realChannel: !!platform,
    onSent: () => {
      uploads.clear();
      changed();
    },
    onStale: changed,
  });
  const resender = useMessageResend({ tenantID, onSent: changed, onStale: changed });
  const resentInHistory = useMemo(() => resentReplies(detail?.messages ?? [], sessionItems), [detail?.messages, sessionItems]);
  const jump = useSessionJump(thread);
  const [releaseOpen, setReleaseOpen] = useState(false);
  const [sessionDialog, setSessionDialog] = useState<SessionDialog>(null);
  const busy = thread.busy || sender.busy || commands.busy;
  const agentName = agent?.name ?? "";

  return {
    detail,
    conversation,
    turn,
    platform,
    access,
    lock,
    viewer,
    team,
    teamName,
    mode: botMode(agent),
    /** The member handling the open session, when it is not the viewer; "" otherwise. */
    otherHandler: memberHandler && memberHandler !== userID ? memberName(memberHandler) : "",
    userID,
    memberName,
    /** Who handled a session: the bot agent's name or the member's. */
    handler: (session: MessagingSession) => handlerName(t, session.turn, agentName, memberName),
    thread,
    commands,
    sessions: { ...sessions, items: sessionItems },
    media,
    uploads,
    sender,
    resender,
    jump,
    busy,
    /** Busy, or a send is uncertain: actions could act on stale state. */
    disabled: busy || sender.uncertain,
    error: thread.error || commands.error || sender.error || resender.error,
    /** Whether a failed reply may be sent again (their own, in the open session they handle). */
    canResend: (message: MessagingMessage) =>
      !resender.resent.has(message.id) &&
      !resentInHistory.has(message.id) &&
      canResend(message, current, userID, lock.canReply),
    releaseOpen,
    setReleaseOpen,
    sessionDialog,
    setSessionDialog,
    changed,
  };
}
