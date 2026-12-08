export type PublishingRole = "manager" | "approver" | "editor" | "viewer";

export interface GroupMember {
  user_id: string;
  role: PublishingRole;
}

export interface GroupInput {
  name: string;
  require_approval: boolean;
  channel_ids: string[];
  members: GroupMember[];
}

export interface ChannelGroup extends GroupInput {
  id: string;
  version: number;
}

export interface PublishingChannel {
  id: string;
  platform: string;
  name: string;
}

export interface ChannelGroups {
  // False for members who are not an owner or admin, and while publishing is off.
  can_manage: boolean;
  groups: ChannelGroup[];
  channels: PublishingChannel[];
}

export type PostStatus =
  | "draft"
  | "pending_approval"
  | "rejected"
  | "scheduled"
  | "publishing"
  | "processing"
  | "published"
  | "failed"
  | "unknown"
  | "cancelled";

export interface Post {
  id: string;
  channel_id: string;
  content: string;
  link_url?: string;
  media_ids?: string[];
  media_kind?: "image" | "video";
  reel?: boolean;
  status: PostStatus;
  scheduled_at?: string;
  version: number;
  review_note?: string;
  created_by: string;
  external_post_id?: string;
  error_category?: string;
  error_code?: string;
  retry_at?: string;
  updated_at: string;
}

export interface ChannelAccess {
  channel_id: string;
  platform: string;
  name: string;
  role: PublishingRole;
  require_approval: boolean;
  can_create: boolean;
  can_approve: boolean;
  can_publish_directly: boolean;
}

export interface NewPost {
  channel_ids: string[];
  content: string;
  link_url: string;
  media_ids: string[];
  reel: boolean;
  intent: "draft" | "schedule";
  scheduled_at?: string;
  publish_now?: boolean;
  library_item_id?: string;
  archive_item?: boolean;
  client_request_id: string;
}

export interface PostEdit {
  content: string;
  link_url: string;
  media_ids: string[];
  reel: boolean;
  scheduled_at?: string;
}

export type PostAction = "edit" | "publish" | "submit" | "approve" | "reject" | "cancel" | "resolvePublished" | "resolveMissing";

export interface Photo {
  media_id: string;
  status: string;
  /** Short-lived thumbnail link, once ready. */
  url?: string;
}

export interface PhotoUpload {
  media_id: string;
  put_url: string;
  put_headers: Record<string, string>;
}

export interface LibraryInput {
  /** Preferred channel; empty for any. */
  channel_id: string;
  title: string;
  content: string;
  link_url: string;
  media_ids: string[];
  reel: boolean;
}

export interface LibraryItem extends Omit<LibraryInput, "channel_id" | "link_url" | "media_ids" | "reel"> {
  id: string;
  channel_id?: string;
  link_url?: string;
  media_ids?: string[];
  media_kind?: "image" | "video";
  reel?: boolean;
  publish_count: number;
  archived_at?: string;
  version: number;
}

export interface SchedulePlan {
  start_date: string;
  timezone: string;
  time_slots: string[];
  /** 0 is Sunday; empty means every day. */
  weekdays: number[];
  min_gap_minutes: number;
  avoid_conflicts: boolean;
}

export interface BulkItem {
  content: string;
  link_url: string;
  media_ids: string[];
  reel: boolean;
  library_item_id?: string;
  scheduled_at?: string;
}

export interface BulkRequest {
  channel_ids: string[];
  items: BulkItem[];
  plan: SchedulePlan;
  intent: "schedule" | "draft";
  client_request_id?: string;
}

export interface PlannedTime {
  index: number;
  scheduled_at: string;
  explicit: boolean;
  note?: "conflicts_skipped" | "past_time";
  skipped?: number;
}

/** One row of the bulk form. `key` identifies the row while it is edited. */
export interface BulkDraft extends BulkItem {
  key: string;
  video: boolean;
  ready: boolean;
}
