import { sdk } from "@/lib/sdk";
import type { ChannelPlatform } from "@/modules/settings";
import type { MessageAttachment } from "./messaging";

export type OutboundKind = MessageAttachment["kind"];

export interface CreateAttachmentInput {
  filename: string;
  content_type: string;
  size_bytes: number;
  /** Idempotency key: repeating the request with the same id returns the same upload. */
  client_upload_id: string;
}

/** A presigned upload slot for one staff attachment on a turn. */
export interface AttachmentUpload {
  media_id: string;
  kind: OutboundKind;
  put_url: string;
  /** Send exactly these headers with the PUT; the browser adds Content-Length itself. */
  put_headers: Record<string, string>;
  expires_at: string;
}

const MB = 1024 * 1024;
/** Most attachments one send may carry. */
export const maxAttachments = 10;
/** Upload limits per kind, matching the API (413 above them). */
export const attachmentLimits: Record<OutboundKind, number> = { image: 10 * MB, video: 100 * MB, file: 100 * MB };
/** Telegram bots cannot send videos or files larger than this; the API refuses such a send with 409. */
export const telegramFileLimit = 20 * MB;
const imageTypes = ["image/jpeg", "image/png", "image/webp", "image/gif"];
const maxFilenameLength = 255;

/** The kind the API assigns to a content type: four image types, any video, everything else is a file. */
export function attachmentKind(contentType: string): OutboundKind {
  const type = contentType.toLowerCase();
  if (imageTypes.includes(type)) return "image";
  if (type.startsWith("video/")) return "video";
  return "file";
}

export type AttachmentRejection =
  | { reason: "empty" }
  | { reason: "tooLarge"; kind: OutboundKind; limit: number }
  | { reason: "telegramTooLarge"; limit: number };

/** Why a file cannot be attached to a reply on this channel, or null when it can. UI check only; the API decides. */
export function attachmentRejection(file: File, platform: ChannelPlatform | null): AttachmentRejection | null {
  if (file.size <= 0) return { reason: "empty" };
  const kind = attachmentKind(file.type);
  if (file.size > attachmentLimits[kind]) return { reason: "tooLarge", kind, limit: attachmentLimits[kind] };
  if (platform === "telegram" && kind !== "image" && file.size > telegramFileLimit) {
    return { reason: "telegramTooLarge", limit: telegramFileLimit };
  }
  return null;
}

/** A filename the API accepts (1-255 characters), keeping the extension when it has to shorten the name. */
export function uploadFilename(name: string, fallback: string): string {
  const trimmed = name.trim() || fallback;
  if (trimmed.length <= maxFilenameLength) return trimmed;
  const dot = trimmed.lastIndexOf(".");
  const extension = dot > 0 && trimmed.length - dot <= 16 ? trimmed.slice(dot) : "";
  return trimmed.slice(0, maxFilenameLength - extension.length) + extension;
}

/** The PUT to storage failed; status 0 means the request did not reach it. */
export class StorageUploadError extends Error {
  constructor(public readonly status: number) {
    super(`storage upload failed (${status})`);
    this.name = "StorageUploadError";
  }
}

// Headers the browser owns; setting them is refused or wrong.
const browserHeaders = new Set(["content-length", "host", "connection"]);

/**
 * PUTs the file to the presigned URL with exactly the given headers, reporting progress (0..1).
 * Uses XMLHttpRequest for upload progress; it never sends the API credentials to storage.
 */
export function putToStorage(
  url: string,
  headers: Record<string, string>,
  file: File,
  onProgress: (fraction: number) => void,
  signal: AbortSignal,
): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal.aborted) {
      reject(new DOMException("Aborted", "AbortError"));
      return;
    }
    const xhr = new XMLHttpRequest();
    const abort = () => xhr.abort();
    xhr.open("PUT", url);
    for (const [name, value] of Object.entries(headers)) {
      if (!browserHeaders.has(name.toLowerCase())) xhr.setRequestHeader(name, value);
    }
    xhr.upload.onprogress = (event) => {
      if (event.lengthComputable && event.total > 0) onProgress(event.loaded / event.total);
    };
    xhr.onload = () => {
      signal.removeEventListener("abort", abort);
      if (xhr.status >= 200 && xhr.status < 300) resolve();
      else reject(new StorageUploadError(xhr.status));
    };
    xhr.onerror = () => {
      signal.removeEventListener("abort", abort);
      reject(new StorageUploadError(0));
    };
    xhr.onabort = () => {
      signal.removeEventListener("abort", abort);
      reject(new DOMException("Aborted", "AbortError"));
    };
    signal.addEventListener("abort", abort, { once: true });
    xhr.send(file);
  });
}

const base = (tenant: string, turn: string) => `/api/v1/tenants/${tenant}/turns/${turn}/attachments`;

/** Staff attachments for a reply: only the assigned sale under staff control may call these (403 otherwise). */
export const attachments = {
  async create(
    tenant: string,
    turn: string,
    input: CreateAttachmentInput,
    signal?: AbortSignal,
  ): Promise<AttachmentUpload> {
    const result = await sdk.client.post<{ data: AttachmentUpload }>(base(tenant, turn), input, { signal });
    return result.data.data;
  },
  /** Tells the API the bytes are in storage; the attachment is usually still processing afterwards. */
  async complete(tenant: string, turn: string, mediaID: string, signal?: AbortSignal): Promise<MessageAttachment> {
    const result = await sdk.client.post<{ data: MessageAttachment }>(
      `${base(tenant, turn)}/${mediaID}/complete`,
      undefined,
      { signal },
    );
    return result.data.data;
  },
  async get(tenant: string, turn: string, mediaID: string, signal?: AbortSignal): Promise<MessageAttachment> {
    const result = await sdk.client.get<{ data: MessageAttachment }>(`${base(tenant, turn)}/${mediaID}`, { signal });
    return result.data.data;
  },
};
