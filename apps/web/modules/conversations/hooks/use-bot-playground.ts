"use client";

import { useReducer } from "react";
import { useErrorText } from "@/lib/errors";
import { botTests, type PlaygroundResult, type TestTurn, type Which } from "../services/bot-tests";

interface State {
  which: Which;
  conversation: TestTurn[];
  message: string;
  busy: boolean;
  error: string;
  result: PlaygroundResult | null;
}

type Action =
  | { type: "edit"; patch: Partial<Pick<State, "which" | "conversation" | "message">> }
  | { type: "start" }
  | { type: "done"; result: PlaygroundResult }
  | { type: "failed"; error: string };

const initial: State = { which: "draft", conversation: [], message: "", busy: false, error: "", result: null };

function reducer(state: State, action: Action): State {
  switch (action.type) {
    case "edit":
      return { ...state, ...action.patch };
    case "start":
      return { ...state, busy: true, error: "", result: null };
    case "done":
      return { ...state, busy: false, result: action.result };
    case "failed":
      return { ...state, busy: false, error: action.error };
  }
}

/** Tries one sample message on a bot's playbook (owner only): nothing is sent to a customer. */
export function useBotPlayground(tenantID: string, botID: string) {
  const errorText = useErrorText();
  const [state, dispatch] = useReducer(reducer, initial);
  return {
    ...state,
    canRun: !state.busy && state.message.trim() !== "",
    edit: (patch: Partial<Pick<State, "which" | "conversation" | "message">>) => dispatch({ type: "edit", patch }),
    async run() {
      if (state.busy || !state.message.trim()) return;
      dispatch({ type: "start" });
      try {
        const conversation = state.conversation.filter((turn) => turn.text.trim());
        dispatch({ type: "done", result: await botTests.playground(tenantID, botID, state.which, conversation, state.message.trim()) });
      } catch (err) {
        dispatch({ type: "failed", error: errorText(err) });
      }
    },
  };
}

export type BotPlaygroundState = ReturnType<typeof useBotPlayground>;
