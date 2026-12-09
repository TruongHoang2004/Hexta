"use client";

import { useEffect, useState } from "react";
import type { TenantMember } from "@hexta/sdk";
import { useMemberName } from "@/lib/members";
import { sdk } from "@/lib/sdk";

/** Names of post authors. Someone who may not list members sees short IDs. */
export function useAuthors(tenantID: string): (id: string) => string {
  const [members, setMembers] = useState<TenantMember[]>([]);
  useEffect(() => {
    if (!tenantID) return;
    let ignore = false;
    sdk.identity
      .getUsers(tenantID)
      .then((rows) => {
        if (!ignore) setMembers(rows);
      })
      .catch(() => {});
    return () => {
      ignore = true;
    };
  }, [tenantID]);
  const name = useMemberName(members);
  return (id) => (members.length ? name(id) : `#${id.slice(-6)}`);
}
