import { sdk } from "@/lib/sdk";
import { putToStorage } from "@/lib/storage-upload";
import type { Photo, PhotoUpload } from "../types";

const base = (tenant: string) => `/api/v1/tenants/${tenant}/publishing/media`;

export const photoTypes = ["image/jpeg", "image/png", "image/webp", "image/gif"];
export const maxPhotoBytes = 10 * 1024 * 1024;
export const maxPhotos = 10;
export const maxVideoBytes = 100 * 1024 * 1024;
export const videoTypes = ["video/mp4", "video/quicktime", "video/webm"];

export const publishingPhotos = {
  async list(tenant: string, ids: string[], signal?: AbortSignal): Promise<Photo[]> {
    const res = await sdk.client.get<{ data: { items: Photo[] } }>(base(tenant), { params: { ids: ids.join(",") }, signal });
    return res.data.data.items;
  },
  /** Reserves, uploads and completes one image or video; it is usually still processing when this resolves. */
  async upload(tenant: string, file: File, signal: AbortSignal): Promise<string> {
    const res = await sdk.client.post<{ data: PhotoUpload }>(
      base(tenant),
      { filename: file.name.slice(-255) || "photo", content_type: file.type, size_bytes: file.size, client_upload_id: crypto.randomUUID() },
      { signal },
    );
    const slot = res.data.data;
    await putToStorage(slot.put_url, slot.put_headers, file, () => {}, signal);
    await sdk.client.post(`${base(tenant)}/${slot.media_id}/complete`, undefined, { signal });
    return slot.media_id;
  },
};
