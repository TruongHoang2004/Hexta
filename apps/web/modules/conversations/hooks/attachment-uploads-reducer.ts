import type { OutboundKind } from "../services/attachments";
import type { MessageAttachment } from "../services/messaging";

/**
 * uploading: asking the API for an upload slot, then PUTting the bytes (progress 0..1);
 * processing: the bytes are stored and the media service is checking them;
 * ready: the attachment can be sent; failed: it cannot, and must be removed.
 */
export type UploadStatus = "uploading" | "processing" | "ready" | "failed";

export interface PendingAttachment {
  /** Local id, also the client_upload_id of the create request. */
  id: string;
  name: string;
  size: number;
  kind: OutboundKind;
  status: UploadStatus;
  progress: number;
  mediaID?: string;
  /** Local object URL of an image, shown before and after the upload. */
  previewURL?: string;
  /** Server thumbnail of a ready image. */
  thumbURL?: string;
  error?: string;
}

export interface UploadsState {
  items: PendingAttachment[];
  /** Why files the user picked were not added. Replaced on every add. */
  notices: string[];
}

export type UploadsAction =
  | { type: "added"; items: PendingAttachment[]; notices: string[] }
  | { type: "started"; id: string; mediaID: string; kind: OutboundKind }
  | { type: "progress"; id: string; progress: number }
  | { type: "stored"; id: string }
  | { type: "attachment"; id: string; attachment: MessageAttachment; failedText: string }
  | { type: "failed"; id: string; error: string }
  | { type: "removed"; id: string }
  | { type: "cleared" };

function patch(state: UploadsState, id: string, change: Partial<PendingAttachment>): UploadsState {
  return { ...state, items: state.items.map((item) => (item.id === id ? { ...item, ...change } : item)) };
}

export function uploadsReducer(state: UploadsState, action: UploadsAction): UploadsState {
  switch (action.type) {
    case "added":
      return { items: [...state.items, ...action.items], notices: action.notices };
    case "started":
      return patch(state, action.id, { mediaID: action.mediaID, kind: action.kind });
    case "progress":
      return patch(state, action.id, { progress: action.progress });
    case "stored":
      return patch(state, action.id, { status: "processing", progress: 1 });
    case "attachment": {
      const { attachment } = action;
      if (attachment.status === "ready") {
        return patch(state, action.id, { status: "ready", thumbURL: attachment.thumb_url });
      }
      if (attachment.status === "failed" || attachment.status === "deleted") {
        return patch(state, action.id, { status: "failed", error: action.failedText });
      }
      return patch(state, action.id, { status: "processing" });
    }
    case "failed":
      return patch(state, action.id, { status: "failed", error: action.error });
    case "removed":
      return { ...state, items: state.items.filter((item) => item.id !== action.id) };
    case "cleared":
      return { items: [], notices: [] };
  }
}
