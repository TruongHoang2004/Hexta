"use client";

import { useEffect, useState } from "react";
import { publishingPhotos } from "../services/photos";
import type { Photo } from "../types";

const batch = 100;
const waiting = new Set(["pending", "processing"]);

/** Thumbnails by photo ID, asked again while any is still processing. */
export function usePhotos(tenantID: string, ids: string[]): Record<string, Photo> {
  const [photos, setPhotos] = useState<Record<string, Photo>>({});
  const [round, setRound] = useState(0);
  const key = [...new Set(ids)].sort().join(",");
  useEffect(() => {
    if (!tenantID || !key) return;
    const abort = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;
    const wanted = key.split(",");
    const requests = [];
    for (let i = 0; i < wanted.length; i += batch) {
      requests.push(publishingPhotos.list(tenantID, wanted.slice(i, i + batch), abort.signal));
    }
    Promise.all(requests)
      .then((pages) => {
        if (abort.signal.aborted) return;
        const found = pages.flat();
        setPhotos(Object.fromEntries(found.map((photo) => [photo.media_id, photo])));
        if (found.some((photo) => waiting.has(photo.status))) timer = setTimeout(() => setRound((v) => v + 1), 2000);
      })
      // Thumbnails are decoration: a failed read leaves placeholders.
      .catch(() => {});
    return () => {
      abort.abort();
      clearTimeout(timer);
    };
  }, [tenantID, key, round]);
  return photos;
}
