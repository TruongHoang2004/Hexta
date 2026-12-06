"use client";

import { useEffect, useReducer } from "react";
import { useErrorText } from "@/lib/errors";
import { botConfigurePermissions, type BotConfigureGrant } from "../services/bot-playbooks";

interface State {
  grants: BotConfigureGrant[];
  loading: boolean;
  busy: boolean;
  error: string;
}

type Action =
  | { type: "loaded"; grants: BotConfigureGrant[] }
  | { type: "failed"; error: string }
  | { type: "start" }
  | { type: "done"; grants: BotConfigureGrant[] };

function reducer(state: State, action: Action): State {
  switch (action.type) {
    case "loaded":
      return { ...state, grants: action.grants, loading: false, error: "" };
    case "failed":
      return { ...state, loading: false, busy: false, error: action.error };
    case "start":
      return { ...state, busy: true, error: "" };
    case "done":
      return { ...state, grants: action.grants, busy: false };
  }
}

/** The members the owner allowed to configure bots, and the toggle that changes it (owner only). */
export function useBotConfigureGrants(tenantID: string, enabled: boolean) {
  const errorText = useErrorText();
  const [state, dispatch] = useReducer(reducer, { grants: [], loading: enabled, busy: false, error: "" });
  useEffect(() => {
    if (!tenantID || !enabled) return;
    const abort = new AbortController();
    botConfigurePermissions.list(tenantID, abort.signal).then(
      (grants) => {
        if (!abort.signal.aborted) dispatch({ type: "loaded", grants });
      },
      (err: unknown) => {
        if (!abort.signal.aborted) dispatch({ type: "failed", error: errorText(err) });
      },
    );
    return () => abort.abort();
  }, [tenantID, enabled, errorText]);
  return {
    ...state,
    isGranted: (userID: string) => state.grants.some((grant) => grant.user_id === userID),
    async set(userID: string, granted: boolean) {
      if (state.busy) return;
      dispatch({ type: "start" });
      try {
        dispatch({ type: "done", grants: await botConfigurePermissions.set(tenantID, userID, granted) });
      } catch (err) {
        dispatch({ type: "failed", error: errorText(err) });
      }
    },
  };
}
