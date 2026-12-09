"use client";

import { useState } from "react";
import { publishingPosts } from "../services/posts";
import type { Post, PostAction } from "../types";

/** Actions that cannot be taken back ask first. */
const confirmed: PostAction[] = ["publish", "cancel", "reject", "resolvePublished", "resolveMissing"];

/** Turns a card's action into the API call, holding the ones that need confirmation. */
export function usePostActions(
  tenantID: string,
  run: (change: () => Promise<unknown>) => Promise<boolean>,
  onEdit: (post: Post) => void,
) {
  const [pending, setPending] = useState<{ action: PostAction; post: Post } | null>(null);

  function perform(action: PostAction, post: Post) {
    return run(() => {
      switch (action) {
        case "approve":
        case "reject":
          return publishingPosts.review(tenantID, [post], action);
        case "resolvePublished":
        case "resolveMissing":
          return publishingPosts.resolve(tenantID, post, action === "resolvePublished");
        case "publish":
        case "submit":
        case "cancel":
          return publishingPosts.act(tenantID, post, action);
        default:
          return Promise.resolve();
      }
    });
  }

  return {
    pending,
    start(action: PostAction, post: Post) {
      if (action === "edit") onEdit(post);
      else if (confirmed.includes(action)) setPending({ action, post });
      else void perform(action, post);
    },
    dismiss: () => setPending(null),
    async confirm() {
      if (pending) await perform(pending.action, pending.post);
      setPending(null);
    },
  };
}
