"use client";

import { Button, Textarea } from "@hexta/ui";
import { ConflictBanner, Field, Notice } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import type { AIInstructionsState } from "../../hooks/use-ai-instructions";
import { aiInstructionsMaxLength } from "../../services/ai-instructions-rules";

/**
 * Settings › Reply mode › AI instructions (owner request 2026-12-03): the owner's own guidance for how the AI words
 * the replies it drafts. Members read it; only the owner edits. It never changes prices, policies or facts.
 */
export function AIInstructionsCard({ state, isOwner }: { state: AIInstructionsState; isOwner: boolean }) {
  const t = useT();
  const { current, problem } = state;
  const busy = state.saving || state.loading;

  return (
    <section aria-labelledby="ai-instructions-title" className="space-y-3 rounded-xl border border-border bg-surface p-4">
      <h3 id="ai-instructions-title" className="font-semibold">
        {t("replyMode.instructions.title")}
      </h3>
      <p className="text-sm text-muted">{t("replyMode.instructions.body")}</p>
      <p className="text-sm text-muted">{t("replyMode.instructions.limits")}</p>
      {state.conflict ? (
        <ConflictBanner
          message={t("replyMode.instructions.conflict")}
          actionLabel={t("replyMode.reload")}
          onReload={state.reload}
        />
      ) : (
        <Notice error={state.error} success={state.saved ? t("replyMode.instructions.saved") : ""} />
      )}
      {state.loading && !current ? (
        <p role="status" className="text-sm">
          {t("replyMode.instructions.loading")}
        </p>
      ) : (
        current && (
          <form
            className="space-y-3"
            onSubmit={(event) => {
              event.preventDefault();
              if (isOwner && state.dirty) void state.save();
            }}
          >
            <Field title={t("replyMode.instructions.label")}>
              <Textarea
                className="min-h-40"
                value={state.draft}
                readOnly={!isOwner}
                disabled={isOwner && busy}
                placeholder={isOwner ? t("replyMode.instructions.placeholder") : t("replyMode.instructions.empty")}
                aria-invalid={problem !== null}
                aria-describedby="ai-instructions-hint"
                onChange={(event) => state.edit(event.target.value)}
              />
              <span id="ai-instructions-hint" className="block text-xs font-normal text-muted">
                {t("replyMode.instructions.counter", { count: state.length, max: aiInstructionsMaxLength })}
              </span>
            </Field>
            {isOwner && problem && (
              <p role="alert" className="text-sm text-error">
                {t(`replyMode.instructions.problems.${problem}`, { max: aiInstructionsMaxLength })}
              </p>
            )}
            {isOwner ? (
              <div className="flex flex-wrap gap-2">
                <Button type="submit" disabled={busy || !state.dirty || problem !== null}>
                  {state.saving ? t("replyMode.instructions.saving") : t("common.save")}
                </Button>
                <Button type="button" variant="outline" disabled={busy || !state.dirty} onClick={state.discard}>
                  {t("replyMode.instructions.discard")}
                </Button>
              </div>
            ) : (
              <p className="text-sm text-muted">{t("replyMode.instructions.ownerOnly")}</p>
            )}
          </form>
        )
      )}
    </section>
  );
}
