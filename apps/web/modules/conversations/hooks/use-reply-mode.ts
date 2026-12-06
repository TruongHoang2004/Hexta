"use client";

import { useEffect, useState } from "react";
import { isConflict, useErrorText } from "@/lib/errors";
import { replyMode, type AutoAnswerKind, type ReplyMode, type ReplySettings } from "../services/reply-mode";

/** Loads the tenant's reply mode and, for the owner, saves a change with its optimistic version. */
export function useReplyMode(tenantID: string) {
  const errorText = useErrorText();
  const [settings, setSettings] = useState<ReplySettings | null>(null);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [conflict, setConflict] = useState(false);
  const [saved, setSaved] = useState<ReplyMode | null>(null);
  const [savedAnswers, setSavedAnswers] = useState<{ kind: AutoAnswerKind; on: boolean } | null>(null);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    if (!tenantID) return;
    const abort = new AbortController();
    async function load() {
      setLoading(true);
      try {
        const next = await replyMode.get(tenantID, abort.signal);
        if (abort.signal.aborted) return;
        setSettings(next);
        setError("");
        setConflict(false);
      } catch (err) {
        if (!abort.signal.aborted) setError(errorText(err));
      } finally {
        if (!abort.signal.aborted) setLoading(false);
      }
    }
    void load();
    return () => abort.abort();
  }, [tenantID, revision, errorText]);

  async function save(mode: ReplyMode): Promise<boolean> {
    if (!settings || saving) return false;
    setSaving(true);
    setError("");
    setSaved(null);
    setSavedAnswers(null);
    try {
      setSettings(await replyMode.update(tenantID, mode, settings.version));
      setSaved(mode);
      return true;
    } catch (err) {
      setConflict(isConflict(err));
      if (!isConflict(err)) setError(errorText(err));
      return false;
    } finally {
      setSaving(false);
    }
  }

  /**
   * Turns one automatic AI answer opt-in (price template or written answers) on or off (auto_send only); a not-ready
   * tenant is rejected with 409 by the API.
   */
  async function saveAnswers(kind: AutoAnswerKind, on: boolean): Promise<boolean> {
    if (!settings || saving) return false;
    setSaving(true);
    setError("");
    setSaved(null);
    setSavedAnswers(null);
    try {
      const optIns = kind === "written" ? { auto_send_written_answers: on } : { auto_send_answers: on };
      setSettings(await replyMode.update(tenantID, settings.reply_mode, settings.version, optIns));
      setSavedAnswers({ kind, on });
      return true;
    } catch (err) {
      // A 409 is either a stale version or a readiness bar no longer met: show it and refresh the shown version and
      // readiness so the owner sees the current state.
      setError(errorText(err));
      try {
        setSettings(await replyMode.get(tenantID));
      } catch {
        // Keep the original error; the next load retries.
      }
      return false;
    } finally {
      setSaving(false);
    }
  }

  return {
    settings,
    savedAnswers,
    saveAnswers,
    loading,
    saving,
    error,
    conflict,
    saved,
    save,
    reload: () => {
      setSaved(null);
      setRevision((v) => v + 1);
    },
  };
}
