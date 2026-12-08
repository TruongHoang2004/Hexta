"use client";

import { useState } from "react";
import type { Post } from "../types";

/**
 * Posts picked for a bulk decision, each with the version the person saw. A post that changes afterwards drops out,
 * so nobody approves content they have not read.
 */
export function useApprovalSelection(posts: Post[]) {
  const [picked, setPicked] = useState<Record<string, number>>({});
  const selected = posts.filter((post) => picked[post.id] === post.version);
  return {
    selected,
    changed: posts.some((post) => post.id in picked && picked[post.id] !== post.version),
    has: (post: Post) => picked[post.id] === post.version,
    toggle: (post: Post, on: boolean) =>
      setPicked((current) => {
        const next = { ...current };
        if (on) next[post.id] = post.version;
        else delete next[post.id];
        return next;
      }),
    all: (on: boolean) => setPicked(on ? Object.fromEntries(posts.map((post) => [post.id, post.version])) : {}),
  };
}
