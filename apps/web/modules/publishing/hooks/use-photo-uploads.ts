"use client";

import { useEffect, useRef, useState } from "react";
import { useErrorText } from "@/lib/errors";
import { useT } from "@/lib/i18n/provider";
import { maxPhotoBytes, maxPhotos, maxVideoBytes, photoTypes, publishingPhotos, videoTypes } from "../services/photos";
import { usePhotos } from "./use-photos";

const accepts = (file: File) =>
  file.size > 0 &&
  ((photoTypes.includes(file.type) && file.size <= maxPhotoBytes) ||
    (videoTypes.includes(file.type) && file.size <= maxVideoBytes));

/** The images or one video of the post being written: uploading, order of picking, and whether all are ready. */
export function usePhotoUploads(tenantID: string, initial: string[], initialVideo: boolean) {
  const t = useT();
  const errorText = useErrorText();
  const [ids, setIDs] = useState(initial);
  const [uploading, setUploading] = useState(0);
  const [video, setVideo] = useState(initialVideo);
  const [error, setError] = useState("");
  const abort = useRef<AbortController | null>(null);
  useEffect(() => {
    abort.current = new AbortController();
    return () => abort.current?.abort();
  }, []);
  const photos = usePhotos(tenantID, ids);

  async function add(files: File[]) {
    setError("");
    const accepted = files.filter(accepts);
    if (accepted.length < files.length) setError(t("posts.photos.rejected"));
    // A post is either images or a single video.
    const wantsVideo = accepted.some((file) => videoTypes.includes(file.type));
    if (wantsVideo && (accepted.length > 1 || ids.length + uploading > 0)) {
      setError(t("posts.photos.oneVideo"));
      return;
    }
    const room = video ? 0 : maxPhotos - ids.length - uploading;
    if (accepted.length > room) setError(video ? t("posts.photos.oneVideo") : t("posts.photos.tooMany", { count: maxPhotos }));
    const signal = abort.current!.signal;
    const chosen = accepted.slice(0, Math.max(room, 0));
    if (chosen.length && wantsVideo) setVideo(true);
    setUploading((n) => n + chosen.length);
    // One after another, so the post shows them in the order they were picked.
    for (const file of chosen) {
      try {
        const id = await publishingPhotos.upload(tenantID, file, signal);
        if (!signal.aborted) setIDs((current) => [...current, id]);
      } catch (err) {
        if (!signal.aborted) {
          setError(errorText(err));
          if (wantsVideo) setVideo(false);
        }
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
    video,
    remove: (id: string) => {
      setIDs((current) => current.filter((other) => other !== id));
      setVideo(false);
    },
    ready: uploading === 0 && ids.every((id) => photos[id]?.status === "ready"),
  };
}
