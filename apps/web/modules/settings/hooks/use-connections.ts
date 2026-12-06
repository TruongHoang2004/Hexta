"use client";

import { useCallback } from "react";
import { useErrorText } from "@/lib/errors";
import { useT } from "@/lib/i18n/provider";
import { connections, facebook, telegram, testPlatform } from "../services/channels";
import type { ChannelConnection, ChannelPlatform, ConfirmedAction } from "../types";
import { connectionName, isTestPlatformURL, telegramTokenPattern } from "../utils";
import { useConnectionList } from "./use-connection-list";

const confirmKey = {
  facebook: {
    pause: "channels.facebook.confirmPause",
    resume: "channels.facebook.confirmResume",
    disconnect: "channels.facebook.confirmDisconnect",
  },
  telegram: {
    pause: "channels.telegram.confirmPause",
    resume: "channels.telegram.confirmResume",
    disconnect: "channels.telegram.confirmDisconnect",
  },
  testplatform: {
    pause: "channels.testplatform.confirmPause",
    resume: "channels.testplatform.confirmResume",
    disconnect: "channels.testplatform.confirmDisconnect",
  },
} as const satisfies Record<ChannelPlatform, Record<ConfirmedAction, string>>;

/**
 * Every connection of the workspace (any number per type) with the owner actions: connect a new
 * Facebook Page, Telegram bot or test platform, pause/resume/disconnect any connection, rotate a
 * credential (or change the test platform URL) where the type supports it. Raw tokens are cleared by
 * the calling forms and never kept here.
 */
export function useConnections(tenantID: string) {
  const t = useT();
  const errorText = useErrorText();
  const load = useCallback((tenant: string, signal: AbortSignal) => connections.list(tenant, signal), []);
  const list = useConnectionList<ChannelConnection>(tenantID, load);

  const statusText = (row: ChannelConnection) =>
    row.status !== "auth_expired" || row.platform === "facebook"
      ? t(`channels.status.${row.status}`)
      : row.platform === "telegram"
        ? t("channels.telegram.tokenRejected")
        : t("channels.testplatform.urlRejected");

  async function connectFacebook() {
    if (!tenantID || list.busy) return;
    list.setBusy("connect");
    list.setError("");
    try {
      // Leaves the app for Meta; the callback page returns here after Page selection.
      window.location.assign(await facebook.start(tenantID));
    } catch (err) {
      list.setError(errorText(err));
      list.setBusy("");
    }
  }

  function connectTelegram(token: string) {
    if (!tenantID || list.busy || !telegramTokenPattern.test(token)) return Promise.resolve(false);
    return list.mutate("connect", async () => {
      const created = await telegram.connect(tenantID, token);
      return t("channels.telegram.connected", { name: connectionName(created) });
    });
  }

  function connectTestPlatform(url: string) {
    if (!tenantID || list.busy || !isTestPlatformURL(url)) return Promise.resolve(false);
    return list.mutate("connect", async () => {
      const created = await testPlatform.connect(tenantID, url.trim());
      return t("channels.testplatform.connected", { name: connectionName(created) });
    });
  }

  /** Replaces a bot's token, or moves a test platform connection to a new URL (same bot). */
  function rotate(row: ChannelConnection, value: string) {
    const url = row.platform === "testplatform";
    if (!tenantID || list.busy || !(url ? isTestPlatformURL(value) : telegramTokenPattern.test(value))) return Promise.resolve(false);
    return list.mutate(row.id, async () => {
      const updated = await connections.update(tenantID, row.id, "rotate_token", url ? { base_url: value.trim() } : { bot_token: value });
      return url
        ? t("channels.testplatform.moved", { name: connectionName(updated) })
        : t("channels.telegram.rotated", { name: connectionName(updated) });
    });
  }

  function act(row: ChannelConnection, action: ConfirmedAction) {
    if (!tenantID || list.busy || !window.confirm(t(confirmKey[row.platform][action]))) return;
    return list.mutate(row.id, async () => {
      const updated = await connections.update(tenantID, row.id, action);
      return t("channels.nowStatus", { name: connectionName(updated), status: statusText(updated) });
    });
  }

  return { ...list, statusText, connectFacebook, connectTelegram, connectTestPlatform, rotate, act };
}
