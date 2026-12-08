"use client";

import { useEffect, useRef, useState } from "react";
import { useErrorText } from "@/lib/errors";
import { useT } from "@/lib/i18n/provider";
import { maxPhotoBytes, maxPhotos, photoTypes, publishingPhotos } from "../services/photos";
import { usePhotos } from "./use-photos";

/** The photos of the post being written: uploading, ordering by pick, and whether all are ready. */
export function usePhotoUploads(tenantID: string, initial: string[]) {
  const t = useT();
  const errorText = useErrorText();
  const [ids, setIDs] = useState(initial);
  const [uploading, setUploading] = useState(0);
  const [error, setError] = useState("");
  const abort = useRef<AbortController | null>(null);
  useEffect(() => {
    abort.current = new AbortController();
    return () => abort.current?.abort();
  }, []);
  const photos = usePhotos(tenantID, ids);

  async function add(files: File[]) {
    setError("");
    const room = maxPhotos - ids.length - uploading;
    const accepted = files.filter((file) => photoTypes.includes(file.type) && file.size > 0 && file.size <= maxPhotoBytes);
    if (accepted.length < files.length) setError(t("posts.photos.rejected"));
    if (accepted.length > room) setError(t("posts.photos.tooMany", { count: maxPhotos }));
    const signal = abort.current!.signal;
    const chosen = accepted.slice(0, Math.max(room, 0));
    setUploading((n) => n + chosen.length);
    // One after another, so the post shows them in the order they were picked.
    for (const file of chosen) {
      try {
        const id = await publishingPhotos.upload(tenantID, file, signal);
        if (!signal.aborted) setIDs((current) => [...current, id]);
      } catch (err) {
        if (!signal.aborted) setError(errorText(err));
      } finally {
        if (!signal.aborted) setUploading((n) => n - 1);
      }
    }
  }

  return {
    ids,
    photos,
    uploading,
    error,
    add,
    remove: (id: string) => setIDs((current) => current.filter((other) => other !== id)),
    ready: uploading === 0 && ids.every((id) => photos[id]?.status === "ready"),
  };
}
