"use client";

import { useCallback, useEffect, useReducer, useRef } from "react";
import { SDKApiError } from "@hexta/sdk";
import { useErrorText } from "@/lib/errors";
import { useLocale, useT } from "@/lib/i18n/provider";
import type { ChannelPlatform } from "@/modules/settings";
import {
  attachmentKind,
  attachmentRejection,
  attachments,
  maxAttachments,
  putToStorage,
  StorageUploadError,
  uploadFilename,
} from "../services/attachments";
import type { MessageAttachment } from "../services/messaging";
import { uploadsReducer, type PendingAttachment } from "./attachment-uploads-reducer";
import { formatBytes, mediaKindName } from "../utils";

/** Re-reads a processing attachment after 1s, growing 1.5x per round up to 5s, for at most two minutes. */
const FIRST_POLL_MS = 1000;
const MAX_POLL_MS = 5000;
const PROCESSING_WINDOW_MS = 120_000;

class ProcessingTimeout extends Error {}

function wait(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => {
      signal.removeEventListener("abort", stop);
      resolve();
    }, ms);
    function stop() {
      clearTimeout(timer);
      reject(new DOMException("Aborted", "AbortError"));
    }
    signal.addEventListener("abort", stop, { once: true });
  });
}

const settled = (attachment: MessageAttachment) =>
  attachment.status === "ready" || attachment.status === "failed" || attachment.status === "deleted";

/**
 * Staff attachments waiting to be sent with a reply on one turn. Each file is uploaded on its own:
 * create an upload slot, PUT the bytes to storage, complete, then poll until the media service marks it
 * ready or failed. Removing a file or leaving the turn aborts its work; the API collects unsent uploads.
 */
export function useAttachmentUploads({
  tenantID,
  turnID,
  platform,
}: {
  tenantID: string;
  turnID: string | null;
  platform: ChannelPlatform | null;
}) {
  const t = useT();
  const locale = useLocale();
  const errorText = useErrorText();
  const [state, dispatch] = useReducer(uploadsReducer, { items: [], notices: [] });
  const controllers = useRef(new Map<string, AbortController>());
  const previews = useRef(new Map<string, string>());

  const release = useCallback((id: string) => {
    controllers.current.get(id)?.abort();
    controllers.current.delete(id);
    const url = previews.current.get(id);
    if (url) URL.revokeObjectURL(url);
    previews.current.delete(id);
  }, []);

  // Uploads belong to one turn: a new turn or leaving the conversation drops them.
  useEffect(() => {
    const running = controllers.current;
    const urls = previews.current;
    return () => {
      for (const controller of running.values()) controller.abort();
      for (const url of urls.values()) URL.revokeObjectURL(url);
      running.clear();
      urls.clear();
      dispatch({ type: "cleared" });
    };
  }, [turnID]);

  function failureText(error: unknown): string {
    if (error instanceof ProcessingTimeout) return t("desk.attachments.processingTimeout");
    if (error instanceof StorageUploadError) return t("desk.attachments.uploadFailed");
    if (error instanceof SDKApiError && error.status === 413) return t("desk.attachments.tooLargeServer");
    // 409/422 explain a channel or file rule; show the API's own words.
    if (error instanceof SDKApiError && (error.status === 409 || error.status === 422) && error.message) {
      return error.message;
    }
    return errorText(error);
  }

  async function upload(turn: string, item: PendingAttachment, file: File, signal: AbortSignal) {
    const failedText = t("desk.attachments.processingFailed");
    try {
      const slot = await attachments.create(
        tenantID,
        turn,
        {
          filename: item.name,
          content_type: file.type || "application/octet-stream",
          size_bytes: file.size,
          client_upload_id: item.id,
        },
        signal,
      );
      dispatch({ type: "started", id: item.id, mediaID: slot.media_id, kind: slot.kind });
      let percent = 0;
      await putToStorage(
        slot.put_url,
        slot.put_headers,
        file,
        (fraction) => {
          const next = Math.floor(fraction * 100);
          if (next === percent) return;
          percent = next;
          dispatch({ type: "progress", id: item.id, progress: next / 100 });
        },
        signal,
      );
      dispatch({ type: "stored", id: item.id });
      let current = await attachments.complete(tenantID, turn, slot.media_id, signal);
      const deadline = Date.now() + PROCESSING_WINDOW_MS;
      let delay = FIRST_POLL_MS;
      while (!settled(current)) {
        if (Date.now() + delay > deadline) throw new ProcessingTimeout();
        await wait(delay, signal);
        delay = Math.min(delay * 1.5, MAX_POLL_MS);
        try {
          current = await attachments.get(tenantID, turn, slot.media_id, signal);
        } catch (error) {
          // A refused read ends the upload; a network blip is retried on the next round.
          if (error instanceof SDKApiError && error.status >= 400 && error.status < 500) throw error;
          if (signal.aborted) throw error;
        }
      }
      dispatch({ type: "attachment", id: item.id, attachment: current, failedText });
    } catch (error) {
      if (signal.aborted) return;
      dispatch({ type: "failed", id: item.id, error: failureText(error) });
    } finally {
      if (controllers.current.get(item.id)?.signal === signal) controllers.current.delete(item.id);
    }
  }

  function add(files: File[]) {
    if (!turnID || !files.length) return;
    const notices: string[] = [];
    const accepted: PendingAttachment[] = [];
    const started: { item: PendingAttachment; file: File }[] = [];
    let room = maxAttachments - state.items.length;
    let overflow = 0;
    for (const file of files) {
      const name = uploadFilename(file.name, t("desk.media.fileFallback"));
      const rejection = attachmentRejection(file, platform);
      if (rejection?.reason === "empty") {
        notices.push(t("desk.attachments.empty", { name }));
        continue;
      }
      if (rejection?.reason === "tooLarge") {
        notices.push(
          t("desk.attachments.tooLarge", {
            name,
            kind: mediaKindName(t, rejection.kind),
            limit: formatBytes(rejection.limit, locale),
          }),
        );
        continue;
      }
      if (rejection?.reason === "telegramTooLarge") {
        notices.push(t("desk.attachments.telegramTooLarge", { name, limit: formatBytes(rejection.limit, locale) }));
        continue;
      }
      if (room <= 0) {
        overflow++;
        continue;
      }
      room--;
      const id = crypto.randomUUID();
      const kind = attachmentKind(file.type);
      const previewURL = kind === "image" ? URL.createObjectURL(file) : undefined;
      if (previewURL) previews.current.set(id, previewURL);
      const item: PendingAttachment = { id, name, size: file.size, kind, status: "uploading", progress: 0, previewURL };
      accepted.push(item);
      started.push({ item, file });
    }
    if (overflow) notices.push(t("desk.attachments.tooMany", { max: maxAttachments, count: overflow }));
    dispatch({ type: "added", items: accepted, notices });
    for (const { item, file } of started) {
      const controller = new AbortController();
      controllers.current.set(item.id, controller);
      void upload(turnID, item, file, controller.signal);
    }
  }

  function remove(id: string) {
    release(id);
    dispatch({ type: "removed", id });
  }

  /** Drops every attachment, e.g. after they were sent. */
  const clear = useCallback(() => {
    for (const id of [...controllers.current.keys(), ...previews.current.keys()]) release(id);
    dispatch({ type: "cleared" });
  }, [release]);

  const { items, notices } = state;
  const ready = items.every((item) => item.status === "ready");
  return {
    items,
    notices,
    add,
    remove,
    clear,
    /** Media ids to send, in the order they were added; only meaningful when `ready`. */
    mediaIDs: items.flatMap((item) => (item.mediaID ? [item.mediaID] : [])),
    /** Every attachment can be sent (true when there are none). */
    ready,
    full: items.length >= maxAttachments,
  };
}

export type AttachmentUploads = ReturnType<typeof useAttachmentUploads>;

export type { PendingAttachment, UploadStatus } from "./attachment-uploads-reducer";
