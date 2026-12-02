"use client";

import Link from "next/link";
import { StatusChip, buttonClass, secondaryClass } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import type { MessagingDetail } from "../../services/messaging";
import { CustomerAvatar } from "./customer-avatar";
import { PlatformIcon } from "./platform-icon";

/** Customer facts and shortcuts beside the conversation; `children` holds owner-only controls. */
export function CustomerPanel({
  tenantID,
  detail,
  openOnSmall,
  children,
}: {
  tenantID: string;
  detail: MessagingDetail | null;
  /** Below the large breakpoint the panel shows only when opened from the thread header. */
  openOnSmall: boolean;
  children?: React.ReactNode;
}) {
  const t = useT();
  const source = detail?.conversation.source;
  const turn = detail?.conversation.turn;
  // A draft started here is linked to the open session; a closed session no longer accepts orders.
  const draftHref = `/tenants/${tenantID}/orders${turn?.lifecycle === "open" ? `?turn=${turn.id}` : ""}`;
  return (
    <aside
      aria-label={t("desk.customer.title")}
      className={`${openOnSmall ? "flex" : "hidden"} min-w-0 flex-[1_1_240px] flex-col gap-3 self-start rounded-xl border border-border bg-surface p-4 shadow-sm lg:flex`}
    >
      <h2 className="font-semibold">{t("desk.customer.title")}</h2>
      {detail && (
        <dl className="space-y-1 text-sm">
          <dt className="sr-only">{t("desk.conversation")}</dt>
          <dd className="flex items-center gap-3">
            <CustomerAvatar
              name={detail.conversation.thread.display_name}
              avatarURL={detail.conversation.thread.avatar_url}
              source={detail.conversation.source}
              size="lg"
            />
            <span className="min-w-0 break-words font-medium">{detail.conversation.thread.display_name}</span>
          </dd>
          {source && (
            <dd>
              <StatusChip>
                <span className="inline-flex items-center gap-1.5">
                  <PlatformIcon source={source} className="size-3.5" decorative />
                  {t(`desk.sources.${source}`)}
                </span>
              </StatusChip>
            </dd>
          )}
        </dl>
      )}
      <Link href={draftHref} className={`${buttonClass} text-center`} aria-describedby="draft-hint">
        {t("desk.customer.createDraft")}
      </Link>
      <p id="draft-hint" className="text-xs text-muted">
        {t("desk.customer.draftHint")}
      </p>
      <Link href={`/tenants/${tenantID}/storefront`} className={`${secondaryClass} text-center`}>
        {t("desk.customer.askConsultant")}
      </Link>
      {children}
    </aside>
  );
}
