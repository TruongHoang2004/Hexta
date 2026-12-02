"use client";

import { useState } from "react";
import Link from "next/link";
import { Zap } from "lucide-react";
import { Input, Popover, PopoverContent, PopoverTrigger, buttonVariants, cn } from "@hexta/ui";
import { useT } from "@/lib/i18n/provider";
import { useQuickReplies } from "../hooks/use-quick-replies";

/**
 * Reply-box button that lists the tenant's quick replies; picking one hands its text to `onPick` (the box inserts
 * it for editing, nothing is sent). The list loads the first time it opens and filters by name or text.
 */
export function QuickReplyPicker({
  tenantID,
  owner,
  disabled,
  onPick,
}: {
  tenantID: string;
  owner: boolean;
  disabled: boolean;
  onPick: (text: string) => void;
}) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const [opened, setOpened] = useState(false);
  const [query, setQuery] = useState("");
  const list = useQuickReplies(tenantID, 0, opened);
  const needle = query.trim().toLocaleLowerCase();
  const rows = needle
    ? list.rows.filter((row) => `${row.title}\n${row.body}`.toLocaleLowerCase().includes(needle))
    : list.rows;
  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (next) setOpened(true);
        else setQuery("");
      }}
    >
      <PopoverTrigger
        type="button"
        disabled={disabled}
        aria-label={t("quickReplies.pick")}
        title={t("quickReplies.pick")}
        className={cn(buttonVariants({ variant: "ghost", size: "icon" }), "size-10 shrink-0 rounded-full text-muted")}
      >
        <Zap aria-hidden="true" className="size-5" />
      </PopoverTrigger>
      <PopoverContent align="start" side="top" className="w-[min(22rem,calc(100vw-2rem))] p-2">
        <Input
          autoFocus
          value={query}
          placeholder={t("quickReplies.search")}
          aria-label={t("quickReplies.search")}
          onChange={(event) => setQuery(event.target.value)}
        />
        <div className="mt-2 max-h-72 overflow-y-auto">
          {list.error ? (
            <p role="alert" className="p-2 text-sm text-error">
              {list.error}
            </p>
          ) : list.loading && !list.loaded ? (
            <p role="status" className="p-2 text-sm text-muted">
              {t("quickReplies.loading")}
            </p>
          ) : !list.rows.length ? (
            <div className="space-y-2 p-2 text-sm text-muted">
              <p>{owner ? t("quickReplies.emptyOwner") : t("quickReplies.emptyMember")}</p>
              {owner && (
                <Link href={`/tenants/${tenantID}/settings/quick-replies`} className="font-medium text-primary hover:underline">
                  {t("quickReplies.manage")}
                </Link>
              )}
            </div>
          ) : !rows.length ? (
            <p className="p-2 text-sm text-muted">{t("quickReplies.noMatch")}</p>
          ) : (
            <ul aria-label={t("quickReplies.title")}>
              {rows.map((row) => (
                <li key={row.id}>
                  <button
                    type="button"
                    className="w-full rounded-md px-2 py-2 text-left hover:bg-background focus-visible:bg-background focus-visible:outline-none"
                    onClick={() => {
                      onPick(row.body);
                      setOpen(false);
                      setQuery("");
                    }}
                  >
                    <span className="block truncate text-sm font-medium">{row.title}</span>
                    <span className="line-clamp-2 block whitespace-pre-line text-xs text-muted">{row.body}</span>
                  </button>
                </li>
              ))}
            </ul>
          )}
        </div>
      </PopoverContent>
    </Popover>
  );
}
