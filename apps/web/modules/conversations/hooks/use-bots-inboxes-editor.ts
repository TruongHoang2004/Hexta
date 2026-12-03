"use client";

import { useState } from "react";
import { useErrorText } from "@/lib/errors";
import { botsInboxes, type Bot, type BotInput, type Inbox, type InboxInput } from "../services/bots-inboxes";
import { botInboxLimits, hoursToMinutes, inboxBot, minutesToHours, validHours, validName } from "../services/bot-inbox-forms";

export interface BotForm extends BotInput {
  id: string;
}

export interface InboxForm {
  id: string;
  name: string;
  bot_id: string;
  fallback_team_id: string;
  hours: number;
}

export type Editing = { kind: "bot"; form: BotForm } | { kind: "inbox"; form: InboxForm } | null;

export type BotsInboxesNotice = "botSaved" | "inboxSaved" | "moved";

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
        ? { id: bot.id, name: bot.name, brain: bot.brain, enabled: bot.enabled, review_required: bot.review_required }
        : { id: "", name: "", brain: "ai", enabled: true, review_required: true },
    });
  }

  function openInbox(bots: Bot[], defaultTeam: string, inbox?: Inbox) {
    setError("");
    setNotice("");
    setEditing({
      kind: "inbox",
      form: inbox
        ? {
            id: inbox.id,
            name: inbox.name,
            bot_id: inboxBot(bots, inbox.first_agent_id)?.id ?? "",
            fallback_team_id: inbox.fallback_team_id,
            hours: minutesToHours(inbox.turn_inactivity_minutes),
          }
        : { id: "", name: "", bot_id: "", fallback_team_id: defaultTeam, hours: botInboxLimits.defaultHours },
    });
  }

  function changeBot(patch: Partial<BotForm>) {
    setEditing((current) => (current?.kind === "bot" ? { kind: "bot", form: { ...current.form, ...patch } } : current));
  }

  function changeInbox(patch: Partial<InboxForm>) {
    setEditing((current) => (current?.kind === "inbox" ? { kind: "inbox", form: { ...current.form, ...patch } } : current));
  }

  const valid =
    editing?.kind === "bot"
      ? validName(editing.form.name)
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
      const body = { ...input, name: input.name.trim() };
      void run(() => (id ? botsInboxes.updateBot(tenantID, id, body) : botsInboxes.createBot(tenantID, body)), "botSaved");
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
    changeBot,
    changeInbox,
    close: () => setEditing(null),
    save,
    move,
  };
}
