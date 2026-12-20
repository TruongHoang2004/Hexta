"use client";

import { useState } from "react";
import { useErrorText } from "@/lib/errors";
import { botsInboxes, type Bot, type BotInput, type Inbox, type InboxInput, type Team, type TeamInput } from "../services/bots-inboxes";
import { botInboxLimits, hoursToMinutes, minutesToHours, validHours, validName } from "../services/bot-inbox-forms";

export interface BotForm extends BotInput {
  id: string;
}

export interface InboxForm {
  id: string;
  name: string;
  first_agent_id: string;
  fallback_team_id: string;
  hours: number;
}

export interface TeamForm extends TeamInput {
  id: string;
}

export type Editing = { kind: "bot"; form: BotForm } | { kind: "inbox"; form: InboxForm } | { kind: "team"; form: TeamForm } | null;

export type BotsInboxesNotice = "botSaved" | "inboxSaved" | "teamSaved" | "moved";

/**
 * Owner edits on Settings › Bots & inboxes: one open form at a time (a bot or an inbox, new or existing) and moving a
 * channel between inboxes. Every successful write calls `onSaved` to reload the lists.
 */
export function useBotsInboxesEditor(tenantID: string, onSaved: () => void) {
  const errorText = useErrorText();
  const [editing, setEditing] = useState<Editing>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState<BotsInboxesNotice | "">("");

  function openBot(bot?: Bot) {
    setError("");
    setNotice("");
    setEditing({
      kind: "bot",
      form: bot
        ? {
            id: bot.id,
            name: bot.name,
            brain: bot.brain,
            team_id: bot.team_id ?? "",
            enabled: bot.enabled,
            review_required: bot.review_required,
            auto_send_answers: bot.auto_send_answers,
            auto_send_written_answers: bot.auto_send_written_answers,
          }
        : { id: "", name: "", brain: "ai", team_id: "", enabled: true, review_required: true },
    });
  }

  function openInbox(defaultTeam: string, inbox?: Inbox) {
    setError("");
    setNotice("");
    setEditing({
      kind: "inbox",
      form: inbox
        ? {
            id: inbox.id,
            name: inbox.name,
            first_agent_id: inbox.first_agent_id ?? "",
            fallback_team_id: inbox.fallback_team_id,
            hours: minutesToHours(inbox.turn_inactivity_minutes),
          }
        : { id: "", name: "", first_agent_id: "", fallback_team_id: defaultTeam, hours: botInboxLimits.defaultHours },
    });
  }

  function openTeam(team?: Team) {
    setError("");
    setNotice("");
    setEditing({ kind: "team", form: team ? { id: team.id, name: team.name, member_ids: team.member_ids } : { id: "", name: "", member_ids: [] } });
  }

  function changeTeam(patch: Partial<TeamForm>) {
    setEditing((current) => (current?.kind === "team" ? { kind: "team", form: { ...current.form, ...patch } } : current));
  }

  function changeBot(patch: Partial<BotForm>) {
    setEditing((current) => (current?.kind === "bot" ? { kind: "bot", form: { ...current.form, ...patch } } : current));
  }

  function changeInbox(patch: Partial<InboxForm>) {
    setEditing((current) => (current?.kind === "inbox" ? { kind: "inbox", form: { ...current.form, ...patch } } : current));
  }

  const valid =
    editing?.kind === "bot"
      ? validName(editing.form.name) && (editing.form.brain !== "team" || !!editing.form.team_id)
      : editing?.kind === "team"
        ? validName(editing.form.name) && editing.form.member_ids.length > 0
        : editing?.kind === "inbox"
        ? validName(editing.form.name) && validHours(editing.form.hours) && !!editing.form.fallback_team_id
        : false;

  async function run(action: () => Promise<unknown>, done: BotsInboxesNotice) {
    if (busy) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await action();
      setEditing(null);
      setNotice(done);
      onSaved();
    } catch (err) {
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  }

  function save() {
    if (!editing || !valid) return;
    if (editing.kind === "bot") {
      const { id, ...input } = editing.form;
      // Only a team bot carries a team. AI answer opt-ins exist only on an AI bot that is on without review; any other
      // state clears them (the API refuses an opt-in there).
      const autoSend = input.brain === "ai" && input.enabled && !input.review_required;
      const body = {
        ...input,
        name: input.name.trim(),
        team_id: input.brain === "team" ? input.team_id : "",
        auto_send_answers: id ? autoSend && !!input.auto_send_answers : undefined,
        auto_send_written_answers: id ? autoSend && !!input.auto_send_written_answers : undefined,
      };
      void run(() => (id ? botsInboxes.updateBot(tenantID, id, body) : botsInboxes.createBot(tenantID, body)), "botSaved");
      return;
    }
    if (editing.kind === "team") {
      const { id, ...input } = editing.form;
      const body = { ...input, name: input.name.trim() };
      void run(() => (id ? botsInboxes.updateTeam(tenantID, id, body) : botsInboxes.createTeam(tenantID, body)), "teamSaved");
      return;
    }
    const { id, hours, ...rest } = editing.form;
    const input: InboxInput = { ...rest, name: rest.name.trim(), turn_inactivity_minutes: hoursToMinutes(hours) };
    void run(() => (id ? botsInboxes.updateInbox(tenantID, id, input) : botsInboxes.createInbox(tenantID, input)), "inboxSaved");
  }

  function move(inbox: string, connection: string) {
    void run(() => botsInboxes.moveConnection(tenantID, inbox, connection), "moved");
  }

  return {
    editing,
    busy,
    error,
    notice,
    valid,
    openBot,
    openInbox,
    openTeam,
    changeTeam,
    changeBot,
    changeInbox,
    close: () => setEditing(null),
    save,
    move,
  };
}
