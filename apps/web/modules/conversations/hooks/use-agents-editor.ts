"use client";

import { useState } from "react";
import { useErrorText } from "@/lib/errors";
import { agentsApi, type Agent, type Team, type TeamInput } from "../services/agents";
import { agentLimits, hoursToMinutes, minutesToHours, validHours, validName } from "../services/agent-forms";

export interface AgentForm {
  id: string;
  kind: "ai" | "team";
  name: string;
  team_id: string;
  enabled: boolean;
  review_required: boolean;
  hours: number;
  is_default: boolean;
  /** The agent was the default when the form opened: the flag cannot be cleared, only moved to another agent. */
  was_default: boolean;
}

export interface TeamForm extends TeamInput {
  id: string;
}

export type Editing = { kind: "agent"; form: AgentForm } | { kind: "team"; form: TeamForm } | null;

export type AgentsNotice = "agentSaved" | "teamSaved";

/**
 * Owner edits on Settings › Agents and Teams: one open form at a time (an agent or a team, new or existing). Every
 * successful write calls `onSaved` to reload the lists.
 */
export function useAgentsEditor(tenantID: string, onSaved: () => void) {
  const errorText = useErrorText();
  const [editing, setEditing] = useState<Editing>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState<AgentsNotice | "">("");

  function openAgent(defaultTeam: string, agent?: Agent) {
    setError("");
    setNotice("");
    setEditing({
      kind: "agent",
      form: agent
        ? {
            id: agent.id,
            kind: agent.type === "team" ? "team" : "ai",
            name: agent.name,
            team_id: agent.team_id,
            enabled: agent.status === "active",
            review_required: agent.review_policy !== "none",
            hours: minutesToHours(agent.session_inactivity_minutes),
            is_default: agent.is_default,
            was_default: agent.is_default,
          }
        : { id: "", kind: "ai", name: "", team_id: defaultTeam, enabled: false, review_required: true, hours: agentLimits.defaultHours, is_default: false, was_default: false },
    });
  }

  function openTeam(team?: Team) {
    setError("");
    setNotice("");
    setEditing({ kind: "team", form: team ? { id: team.id, name: team.name, member_ids: team.member_ids } : { id: "", name: "", member_ids: [] } });
  }

  function changeAgent(patch: Partial<AgentForm>) {
    setEditing((current) => (current?.kind === "agent" ? { kind: "agent", form: { ...current.form, ...patch } } : current));
  }

  function changeTeam(patch: Partial<TeamForm>) {
    setEditing((current) => (current?.kind === "team" ? { kind: "team", form: { ...current.form, ...patch } } : current));
  }

  const valid =
    editing?.kind === "agent"
      ? validName(editing.form.name) && validHours(editing.form.hours) && !!editing.form.team_id
      : editing?.kind === "team"
        ? validName(editing.form.name) && editing.form.member_ids.length > 0
        : false;

  async function run(action: () => Promise<unknown>, done: AgentsNotice) {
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
    if (editing.kind === "agent") {
      const { id, kind, hours, was_default: _wasDefault, ...rest } = editing.form;
      void _wasDefault;
      const body = { ...rest, name: rest.name.trim(), session_inactivity_minutes: hoursToMinutes(hours) };
      void run(() => (id ? agentsApi.updateAgent(tenantID, id, body) : agentsApi.createAgent(tenantID, { ...body, kind })), "agentSaved");
      return;
    }
    const { id, ...input } = editing.form;
    const body = { ...input, name: input.name.trim() };
    void run(() => (id ? agentsApi.updateTeam(tenantID, id, body) : agentsApi.createTeam(tenantID, body)), "teamSaved");
  }

  return { editing, busy, error, notice, valid, openAgent, openTeam, changeAgent, changeTeam, save, close: () => setEditing(null) };
}
