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
