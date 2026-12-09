"use client";

import { useState, type ReactNode } from "react";
import { Notice, buttonClass } from "@/components/primitives";
import { useWorkspace } from "@/components/layout/workspace-context";
import { useT } from "@/lib/i18n/provider";
import { usePhotos } from "../hooks/use-photos";
import { usePostActions } from "../hooks/use-post-actions";
import { usePosts } from "../hooks/use-posts";
import { usePublishingAccess } from "../hooks/use-publishing-access";
import { publishingPosts, type PostQuery } from "../services/posts";
import type { ChannelAccess, Post } from "../types";
import { PostCard } from "./post-card";
import { PostComposer } from "./post-composer";
import { PostConfirm } from "./post-confirm";

export interface PostView {
  posts: Post[];
  channels: ChannelAccess[];
  /** Renders a post with its actions. */
  card: (post: Post) => ReactNode;
  compose: (at?: Date) => void;
  busy: boolean;
  /** Runs a change and reloads; resolves to whether it succeeded. */
  run: (change: () => Promise<unknown>) => Promise<boolean>;
}

interface Props {
  title: string;
  query: PostQuery;
  toolbar?: ReactNode;
  children: (view: PostView) => ReactNode;
}

/** What the post screens share: loading, the composer and post actions. */
export function PostWorkspace({ title, query, toolbar, children }: Props) {
  const { tenant } = useWorkspace();
  const t = useT();
  const tenantID = tenant?.id ?? "";
  const access = usePublishingAccess(tenantID);
  const { posts, error, busy, run } = usePosts(tenantID, query);
  // The open composer: a post being edited, or a new one with an optional time.
  const [composing, setComposing] = useState<{ post?: Post; at?: Date } | null>(null);
  const actions = usePostActions(tenantID, run, (post) => setComposing({ post }));
  const channels = access.channels ?? [];
  const photos = usePhotos(tenantID, (posts ?? []).flatMap((post) => post.media_ids ?? []));
  const writable = channels.some((c) => c.can_create);
  const finish = async (change: () => Promise<unknown>) => {
    if (await run(change)) setComposing(null);
  };
  const view: PostView = {
    posts: posts ?? [],
    channels,
    busy,
    run,
    compose: (at) => {
      if (writable) setComposing({ at });
    },
    card: (post) => (
      <PostCard
        key={post.id}
        post={post}
        photos={photos}
        access={channels.find((c) => c.channel_id === post.channel_id)}
        busy={busy}
        onAction={actions.start}
      />
    ),
  };
  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-2xl font-semibold">{title}</h1>
        {writable && (
          <button type="button" className={buttonClass} disabled={busy} onClick={() => setComposing({})}>
            {t("posts.new")}
          </button>
        )}
      </div>
      <Notice error={access.error || error} />
      {access.channels && !channels.length && <p className="text-sm text-muted">{t("posts.noChannels")}</p>}
      {composing && (
        <PostComposer
          key={composing.post?.id ?? composing.at?.toISOString() ?? "new"}
          tenantID={tenantID}
          channels={channels}
          post={composing.post}
          at={composing.at}
          busy={busy}
          onCancel={() => setComposing(null)}
          onCreate={(input) => void finish(() => publishingPosts.create(tenantID, input))}
          onEdit={(input) => void finish(() => publishingPosts.edit(tenantID, composing.post!, input))}
        />
      )}
      {toolbar}
      {posts && access.channels ? children(view) : !error && !access.error && <p role="status">{t("common.loading")}</p>}
      <PostConfirm action={actions.pending?.action} busy={busy} onConfirm={() => void actions.confirm()} onCancel={actions.dismiss} />
    </div>
  );
}
