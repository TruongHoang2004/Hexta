"use client";

import { useReducer } from "react";
import { isConflict, useErrorText } from "@/lib/errors";
import { quickReplies } from "../services/quick-replies";
import type { QuickReply, QuickReplyInput } from "../types";

export type QuickReplyNotice = "created" | "updated" | "deleted" | null;

interface State {
  /** null: no form open; otherwise the reply being edited, or "new". */
  editing: QuickReply | "new" | null;
  form: QuickReplyInput;
  /** Reply waiting for delete confirmation. */
  deleting: QuickReply | null;
  busy: boolean;
  error: string;
  conflict: boolean;
  notice: QuickReplyNotice;
}

type Action =
  | { type: "open"; reply: QuickReply | "new" }
  | { type: "close" }
  | { type: "change"; patch: Partial<QuickReplyInput> }
  | { type: "askDelete"; reply: QuickReply | null }
  | { type: "start" }
  | { type: "done"; notice: QuickReplyNotice }
  | { type: "fail"; error: string; conflict: boolean }
  | { type: "reset" };

const empty: QuickReplyInput = { title: "", body: "" };

const initial: State = { editing: null, form: empty, deleting: null, busy: false, error: "", conflict: false, notice: null };

function reducer(state: State, action: Action): State {
  switch (action.type) {
    case "open":
      return {
        ...state,
        editing: action.reply,
        form: action.reply === "new" ? empty : { title: action.reply.title, body: action.reply.body },
        error: "",
        conflict: false,
        notice: null,
      };
    case "close":
      return { ...state, editing: null, form: empty, error: "", conflict: false };
    case "change":
      return { ...state, form: { ...state.form, ...action.patch } };
    case "askDelete":
      return { ...state, deleting: action.reply, error: "", conflict: false, notice: null };
    case "start":
      return { ...state, busy: true, error: "", conflict: false, notice: null };
    case "done":
      return { ...initial, notice: action.notice };
    case "fail":
      return { ...state, busy: false, deleting: null, error: action.error, conflict: action.conflict };
    case "reset":
      return initial;
  }
}

/**
 * Create, edit and delete for the owner. Every write sends the version last read, so a reply changed meanwhile
 * is a conflict the owner resolves by reloading; `onSaved` reloads the list.
 */
export function useQuickReplyEditor(tenantID: string, onSaved: () => void) {
  const errorText = useErrorText();
  const [state, dispatch] = useReducer(reducer, initial);

  async function run(write: () => Promise<unknown>, notice: QuickReplyNotice) {
    if (state.busy) return;
    dispatch({ type: "start" });
    try {
      await write();
      dispatch({ type: "done", notice });
      onSaved();
    } catch (err) {
      const conflict = isConflict(err);
      dispatch({ type: "fail", error: conflict ? "" : errorText(err), conflict });
    }
  }

  function save() {
    const editing = state.editing;
    if (!editing) return;
    const input = { title: state.form.title.trim(), body: state.form.body.trim() };
    void run(
      () => (editing === "new" ? quickReplies.create(tenantID, input) : quickReplies.update(tenantID, editing, input)),
      editing === "new" ? "created" : "updated",
    );
  }

  function confirmDelete() {
    const reply = state.deleting;
    if (!reply) return;
    void run(() => quickReplies.remove(tenantID, reply), "deleted");
  }

  return {
    ...state,
    valid: state.form.title.trim().length > 0 && state.form.body.trim().length > 0,
    open: (reply: QuickReply | "new") => dispatch({ type: "open", reply }),
    close: () => dispatch({ type: "close" }),
    change: (patch: Partial<QuickReplyInput>) => dispatch({ type: "change", patch }),
    askDelete: (reply: QuickReply | null) => dispatch({ type: "askDelete", reply }),
    save,
    confirmDelete,
    /** After a conflict: drop the stale form and reload the list. */
    reload: () => {
      dispatch({ type: "reset" });
      onSaved();
    },
  };
}
