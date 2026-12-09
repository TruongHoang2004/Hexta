"use client";

import { X } from "lucide-react";
import { Input } from "@hexta/ui";
import { Field, Notice } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import type { usePhotoUploads } from "../hooks/use-photo-uploads";
import { maxPhotos, photoTypes, videoTypes } from "../services/photos";
import { PhotoThumb } from "./photo-thumb";

/** Adds and removes the images or video of a post. */
export function PhotoPicker({ uploads, disabled }: { uploads: ReturnType<typeof usePhotoUploads>; disabled: boolean }) {
  const t = useT();
  return (
    <div className="space-y-2">
      <Field title={t("posts.photos.label", { count: maxPhotos })}>
        <Input
          type="file"
          multiple
          accept={[...photoTypes, ...videoTypes].join(",")}
          disabled={disabled || uploads.ids.length + uploads.uploading >= (uploads.video ? 1 : maxPhotos)}
          onChange={(event) => {
            void uploads.add(Array.from(event.target.files ?? []));
            event.target.value = "";
          }}
        />
      </Field>
      <Notice error={uploads.error} />
      {uploads.uploading > 0 && (
        <p role="status" className="text-sm text-muted">
          {t("posts.photos.uploading", { count: uploads.uploading })}
        </p>
      )}
      <ul className="flex flex-wrap gap-2">
        {uploads.ids.map((id, index) => (
          <li key={id} className="relative">
            <PhotoThumb photo={uploads.photos[id]} label={t("posts.photos.alt", { number: index + 1 })} />
            <button
              type="button"
              className="absolute -right-1 -top-1 rounded-full border border-border bg-surface p-0.5"
              aria-label={t("posts.photos.remove", { number: index + 1 })}
              onClick={() => uploads.remove(id)}
            >
              <X aria-hidden className="h-3.5 w-3.5" />
            </button>
          </li>
        ))}
      </ul>
    </div>
  );
}
