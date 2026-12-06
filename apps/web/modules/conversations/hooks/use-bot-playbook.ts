"use client";

import { useEffect, useReducer, useRef } from "react";
import { isConflict, useErrorText } from "@/lib/errors";
import {
  botPlaybooks,
  emptyPlaybook,
  normalizePlaybook,
  playbookProblem,
  type BotPlaybook,
  type PlaybookContent,
  type LiveTool,
  type PlaybookHours,
  type PlaybookPersona,
  type PlaybookRule,
  type PlaybookPreset,
} from "../services/bot-playbooks";

export type PlaybookNotice = "saved" | "published" | "restored" | "";

interface State {
  /** Last server state; null until the first load succeeds. */
  playbook: BotPlaybook | null;
  presets: PlaybookPreset[];
  form: PlaybookContent;
  loading: boolean;
  busy: boolean;
  error: string;
  conflict: boolean;
  notice: PlaybookNotice;
  revision: number;
}

type Action =
  | { type: "loadStart" }
  | { type: "loaded"; playbook: BotPlaybook; presets: PlaybookPreset[] }
  | { type: "failed"; error: string }
  | { type: "edit"; form: PlaybookContent }
  | { type: "discard" }
  | { type: "writeStart" }
  | { type: "written"; playbook: BotPlaybook; notice: PlaybookNotice }
  | { type: "writeFailed"; error: string; conflict: boolean }
  | { type: "reload" }
  | { type: "synced"; playbook: BotPlaybook };

/** The content the editor starts from: the draft, else the published version, else empty. */
function sourceContent(playbook: BotPlaybook | null): PlaybookContent {
  return playbook?.draft?.content ?? playbook?.active?.content ?? emptyPlaybook();
}

const initial: State = {
  playbook: null,
  presets: [],
  form: emptyPlaybook(),
  loading: true,
  busy: false,
  error: "",
  conflict: false,
  notice: "",
  revision: 0,
};

function reducer(state: State, action: Action): State {
  switch (action.type) {
    case "loadStart":
      return { ...state, loading: true };
    case "loaded":
      return { ...state, playbook: action.playbook, presets: action.presets, form: sourceContent(action.playbook), loading: false, error: "", conflict: false };
    case "failed":
      return { ...state, loading: false, error: action.error };
    case "edit":
      return { ...state, form: action.form, notice: "" };
    case "discard":
      return { ...state, form: sourceContent(state.playbook), error: "", notice: "" };
    case "writeStart":
      return { ...state, busy: true, error: "", notice: "" };
    case "written":
      return { ...state, playbook: action.playbook, form: sourceContent(action.playbook), busy: false, notice: action.notice };
    case "writeFailed":
      return { ...state, busy: false, error: action.error, conflict: action.conflict };
    case "synced":
      // Only the server state moves (for example the tested hash); the edits stay.
      return { ...state, playbook: action.playbook };
    case "reload":
      // A conflict reload replaces the edits with what is saved now.
      return { ...state, conflict: false, notice: "", error: "", revision: state.revision + 1 };
  }
}

const same = (a: PlaybookContent, b: PlaybookContent) => JSON.stringify(normalizePlaybook(a)) === JSON.stringify(normalizePlaybook(b));

/**
 * Loads an AI bot's playbook and Hexta's presets and, for the owner, saves the edited draft, publishes it or copies the
 * published version back into the draft, each with the playbook's optimistic version. A version changed elsewhere is
 * a conflict the owner resolves by reloading. The editor is keyed by bot, so a new bot starts from a fresh state.
 */
export function useBotPlaybook(tenantID: string, botID: string) {
  const errorText = useErrorText();
  const [state, dispatch] = useReducer(reducer, initial);
  // Ignores a write that resolves after the workspace changed.
  const target = useRef(`${tenantID}/${botID}`);

  useEffect(() => {
    target.current = `${tenantID}/${botID}`;
    if (!tenantID || !botID) return;
    const abort = new AbortController();
    dispatch({ type: "loadStart" });
    Promise.all([botPlaybooks.get(tenantID, botID, abort.signal), botPlaybooks.presets(tenantID, abort.signal)]).then(
      ([playbook, presets]) => {
        if (!abort.signal.aborted) dispatch({ type: "loaded", playbook, presets });
      },
      (err: unknown) => {
        if (!abort.signal.aborted) dispatch({ type: "failed", error: errorText(err) });
      },
    );
    return () => abort.abort();
  }, [tenantID, botID, state.revision, errorText]);

  const { playbook, form } = state;
  const normalized = normalizePlaybook(form);
  const problem = playbookProblem(normalized);
  const dirty = playbook !== null && !same(form, sourceContent(playbook));
  // Something to publish: unsaved edits or a saved draft.
  const publishable = playbook !== null && (dirty || playbook.draft !== null);

  async function run(write: (current: BotPlaybook) => Promise<BotPlaybook>, notice: PlaybookNotice): Promise<boolean> {
    if (!playbook || state.busy) return false;
    const key = target.current;
    dispatch({ type: "writeStart" });
    try {
      const value = await write(playbook);
      if (target.current === key) dispatch({ type: "written", playbook: value, notice });
      return target.current === key;
    } catch (err) {
      if (target.current !== key) return false;
      const conflict = isConflict(err);
      dispatch({ type: "writeFailed", error: conflict ? "" : errorText(err), conflict });
      return false;
    }
  }

  return {
    playbook,
    presets: state.presets,
    form,
    problem,
    dirty,
    publishable,
    loading: state.loading,
    busy: state.busy,
    error: state.error,
    conflict: state.conflict,
    notice: state.notice,
    edit: (patch: Partial<PlaybookPersona>) => dispatch({ type: "edit", form: { ...form, persona: { ...form.persona, ...patch } } }),
    setRules: (rules: PlaybookRule[]) => dispatch({ type: "edit", form: { ...form, rules } }),
    setHours: (hours: PlaybookHours | null) => dispatch({ type: "edit", form: { ...form, hours } }),
    setDisabledTools: (disabled_tools: LiveTool[]) => dispatch({ type: "edit", form: { ...form, disabled_tools } }),
    setKnowledgeTags: (knowledge_tags: string[]) => dispatch({ type: "edit", form: { ...form, knowledge_tags } }),
    applyPreset: (preset: PlaybookPreset) => dispatch({ type: "edit", form: structuredClone(preset.content) }),
    discard: () => dispatch({ type: "discard" }),
    saveDraft: () =>
      problem ? Promise.resolve(false) : run((current) => botPlaybooks.saveDraft(tenantID, botID, normalized, current.version), "saved"),
    // Unsaved edits are saved first, then the draft is published.
    publish: () =>
      problem
        ? Promise.resolve(false)
        : run(async (current) => {
            const saved = dirty ? await botPlaybooks.saveDraft(tenantID, botID, normalized, current.version) : current;
            return botPlaybooks.publish(tenantID, botID, saved.version);
          }, "published"),
    restoreActive: () =>
      run((current) => (current.active ? botPlaybooks.restore(tenantID, botID, current.active.id, current.version) : Promise.resolve(current)), "restored"),
    reload: () => dispatch({ type: "reload" }),
    /** Re-reads the server state without touching the edits (after a test run recorded its result). */
    refresh: () => {
      botPlaybooks.get(tenantID, botID).then(
        (value) => dispatch({ type: "synced", playbook: value }),
        () => undefined,
      );
    },
  };
}

export type BotPlaybookState = ReturnType<typeof useBotPlaybook>;
