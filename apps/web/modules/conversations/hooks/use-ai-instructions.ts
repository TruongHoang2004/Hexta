"use client";

import { useEffect, useReducer, useRef } from "react";
import { isConflict, useErrorText } from "@/lib/errors";
import { aiInstructions, type AIInstructions } from "../services/ai-instructions";
import { aiInstructionsProblem, normalizeAIInstructions, runeCount } from "../services/ai-instructions-rules";

interface State {
  /** Last server state; null until the first load succeeds. */
  current: AIInstructions | null;
  draft: string;
  loading: boolean;
  saving: boolean;
  error: string;
  conflict: boolean;
  saved: boolean;
  revision: number;
}

type Action =
  | { type: "loadStart"; reset: boolean }
  | { type: "loaded"; value: AIInstructions }
  | { type: "loadFailed"; error: string }
  | { type: "edit"; draft: string }
  | { type: "discard" }
  | { type: "saveStart" }
  | { type: "saved"; value: AIInstructions }
  | { type: "saveFailed"; error: string; conflict: boolean }
  | { type: "reload" };

const initial: State = {
  current: null,
  draft: "",
  loading: true,
  saving: false,
  error: "",
  conflict: false,
  saved: false,
  revision: 0,
};

function reducer(state: State, action: Action): State {
  switch (action.type) {
    case "loadStart":
      // Another workspace: never keep (or save) the previous workspace's text or version.
      return action.reset ? { ...initial, revision: state.revision } : { ...state, loading: true };
    case "loaded":
      return { ...state, current: action.value, draft: action.value.instructions, loading: false, error: "", conflict: false };
    case "loadFailed":
      return { ...state, loading: false, error: action.error };
    case "edit":
      return { ...state, draft: action.draft, saved: false };
    case "discard":
      return { ...state, draft: state.current?.instructions ?? "", error: "", saved: false };
    case "saveStart":
      return { ...state, saving: true, error: "", conflict: false, saved: false };
    case "saved":
      return { ...state, current: action.value, draft: action.value.instructions, saving: false, saved: true };
    case "saveFailed":
      return { ...state, saving: false, error: action.error, conflict: action.conflict };
    case "reload":
      // A conflict reload replaces the draft with what is saved now.
      return { ...state, saved: false, error: "", conflict: false, revision: state.revision + 1 };
  }
}

/**
 * Loads the tenant's AI instructions and, for the owner, saves the edited draft with its optimistic version. A
 * version changed elsewhere is a conflict the owner resolves by reloading.
 */
export function useAIInstructions(tenantID: string) {
  const errorText = useErrorText();
  const [state, dispatch] = useReducer(reducer, initial);
  // Ignores a save that resolves after the workspace changed.
  const tenantRef = useRef(tenantID);
  // The workspace whose instructions the state holds; a load for any other one starts from empty.
  const loadedTenant = useRef("");

  useEffect(() => {
    const reset = tenantRef.current !== tenantID || loadedTenant.current !== tenantID;
    tenantRef.current = tenantID;
    if (!tenantID) return;
    const abort = new AbortController();
    dispatch({ type: "loadStart", reset });
    aiInstructions.get(tenantID, abort.signal).then(
      (value) => {
        if (abort.signal.aborted) return;
        loadedTenant.current = tenantID;
        dispatch({ type: "loaded", value });
      },
      (err: unknown) => {
        if (!abort.signal.aborted) dispatch({ type: "loadFailed", error: errorText(err) });
      },
    );
    return () => abort.abort();
  }, [tenantID, state.revision, errorText]);

  const problem = aiInstructionsProblem(state.draft);
  const dirty = state.current !== null && normalizeAIInstructions(state.draft) !== state.current.instructions;

  async function save(): Promise<boolean> {
    const current = state.current;
    if (!current || state.saving || problem) return false;
    const tenant = tenantID;
    dispatch({ type: "saveStart" });
    try {
      const value = await aiInstructions.update(tenant, normalizeAIInstructions(state.draft), current.version);
      if (tenantRef.current === tenant) dispatch({ type: "saved", value });
      return true;
    } catch (err) {
      if (tenantRef.current !== tenant) return false;
      const conflict = isConflict(err);
      dispatch({ type: "saveFailed", error: conflict ? "" : errorText(err), conflict });
      return false;
    }
  }

  return {
    current: state.current,
    draft: state.draft,
    length: runeCount(normalizeAIInstructions(state.draft)),
    problem,
    dirty,
    loading: state.loading,
    saving: state.saving,
    error: state.error,
    conflict: state.conflict,
    saved: state.saved,
    edit: (draft: string) => dispatch({ type: "edit", draft }),
    discard: () => dispatch({ type: "discard" }),
    save,
    reload: () => dispatch({ type: "reload" }),
  };
}

export type AIInstructionsState = ReturnType<typeof useAIInstructions>;
