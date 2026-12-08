"use client";

import { useState } from "react";
import { EmptyState, SegmentedFilter } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import type { PostStatus } from "../types";
import { PostWorkspace } from "./post-workspace";

const filters = ["all", "scheduled", "pending_approval", "published", "failed", "unknown", "draft"] as const;
type Filter = (typeof filters)[number];

/** Posts of the channels the person can see, latest scheduled first. */
export function PostsScreen() {
  const t = useT();
  const [filter, setFilter] = useState<Filter>("all");
  const status: PostStatus | undefined = filter === "all" ? undefined : filter;
  return (
    <PostWorkspace
      title={t("posts.title")}
      query={{ status }}
      toolbar={
        <SegmentedFilter
          label={t("posts.filter")}
          options={filters.map((value) => ({ value, label: value === "all" ? t("posts.all") : t(`posts.status.${value}`) }))}
          value={filter}
          onChange={setFilter}
        />
      }
    >
      {({ posts, card }) => (posts.length ? <div className="space-y-3">{posts.map(card)}</div> : <EmptyState title={t("posts.empty")} />)}
    </PostWorkspace>
  );
}
