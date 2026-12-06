"use client";

import { useEffect, useReducer } from "react";
import { isConflict, useErrorText } from "@/lib/errors";
import {
  botTests,
  emptyTestCase,
  normalizeTestCase,
  testCaseProblem,
  type BotTestCase,
  type TestCaseContent,
  type TestRun,
  type Which,
} from "../services/bot-tests";

interface Editing {
  /** The case being edited; null for a new one. */
  test: BotTestCase | null;
  name: string;
  content: TestCaseContent;
}

interface State {
  items: BotTestCase[];
  loading: boolean;
  busy: boolean;
  running: boolean;
  error: string;
  conflict: boolean;
  run: TestRun | null;
  editing: Editing | null;
  revision: number;
}

type Action =
  | { type: "loadStart" }
  | { type: "loaded"; items: BotTestCase[] }
  | { type: "failed"; error: string }
  | { type: "open"; editing: Editing | null }
  | { type: "change"; patch: Partial<Pick<Editing, "name" | "content">> }
  | { type: "writeStart" }
  | { type: "written"; items: BotTestCase[] }
  | { type: "writeFailed"; error: string; conflict: boolean }
  | { type: "runStart" }
  | { type: "ran"; run: TestRun }
  | { type: "runFailed"; error: string }
  | { type: "reload" };

const initial: State = { items: [], loading: true, busy: false, running: false, error: "", conflict: false, run: null, editing: null, revision: 0 };

function reducer(state: State, action: Action): State {
  switch (action.type) {
    case "loadStart":
      return { ...state, loading: true };
    case "loaded":
      return { ...state, items: action.items, loading: false, error: "", conflict: false, editing: null };
    case "failed":
      return { ...state, loading: false, error: action.error };
    case "open":
      return { ...state, editing: action.editing, error: "", conflict: false };
    case "change":
      return state.editing ? { ...state, editing: { ...state.editing, ...action.patch } } : state;
    case "writeStart":
      return { ...state, busy: true, error: "", conflict: false };
    case "written":
      return { ...state, items: action.items, busy: false, editing: null, run: null };
    case "writeFailed":
      return { ...state, busy: false, error: action.error, conflict: action.conflict };
    case "runStart":
      return { ...state, running: true, error: "", run: null };
    case "ran":
      return { ...state, running: false, run: action.run };
    case "runFailed":
      return { ...state, running: false, error: action.error };
    case "reload":
      return { ...state, conflict: false, error: "", revision: state.revision + 1 };
  }
}

/**
 * A bot's test cases: every member reads them; the owner adds, edits, deletes and runs them on the draft or the
 * published playbook. A passing run records the content as tested, which automatic AI answers need.
 */
export function useBotTests(tenantID: string, botID: string, onTested: () => void) {
  const errorText = useErrorText();
  const [state, dispatch] = useReducer(reducer, initial);

  useEffect(() => {
    if (!tenantID || !botID) return;
    const abort = new AbortController();
    dispatch({ type: "loadStart" });
    botTests.list(tenantID, botID, abort.signal).then(
      (items) => {
        if (!abort.signal.aborted) dispatch({ type: "loaded", items });
      },
      (err: unknown) => {
        if (!abort.signal.aborted) dispatch({ type: "failed", error: errorText(err) });
      },
    );
    return () => abort.abort();
  }, [tenantID, botID, state.revision, errorText]);

  const editing = state.editing;
  const normalized = editing ? normalizeTestCase(editing.content) : null;
  const problem = editing && normalized ? testCaseProblem(editing.name, normalized) : null;

  async function write(action: () => Promise<BotTestCase[]>) {
    dispatch({ type: "writeStart" });
    try {
      dispatch({ type: "written", items: await action() });
    } catch (err) {
      const conflict = isConflict(err);
      dispatch({ type: "writeFailed", error: conflict ? "" : errorText(err), conflict });
    }
  }

  return {
    ...state,
    problem,
    openNew: () => dispatch({ type: "open", editing: { test: null, name: "", content: emptyTestCase() } }),
    openEdit: (test: BotTestCase) => dispatch({ type: "open", editing: { test, name: test.name, content: structuredClone(test.content) } }),
    close: () => dispatch({ type: "open", editing: null }),
    change: (patch: Partial<Pick<Editing, "name" | "content">>) => dispatch({ type: "change", patch }),
    save: () => {
      if (!editing || !normalized || problem || state.busy) return Promise.resolve();
      const { test, name } = editing;
      return write(async () => {
        if (test) await botTests.update(tenantID, botID, test, name.trim(), normalized);
        else await botTests.create(tenantID, botID, name.trim(), normalized);
        return botTests.list(tenantID, botID);
      });
    },
    remove: (test: BotTestCase) => write(() => botTests.remove(tenantID, botID, test)),
    reload: () => dispatch({ type: "reload" }),
    async runAll(which: Which) {
      if (state.running) return;
      dispatch({ type: "runStart" });
      try {
        dispatch({ type: "ran", run: await botTests.run(tenantID, botID, which) });
        onTested();
      } catch (err) {
        dispatch({ type: "runFailed", error: errorText(err) });
      }
    },
  };
}

export type BotTestsState = ReturnType<typeof useBotTests>;
