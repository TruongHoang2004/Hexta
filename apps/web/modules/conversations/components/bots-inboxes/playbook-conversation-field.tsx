"use client";

import { Button, Input } from "@hexta/ui";
import { Picker } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import type { TestTurn } from "../../services/bot-tests";

const maxTurns = 20;

interface Props {
  turns: TestTurn[];
  readOnly?: boolean;
  onChange: (turns: TestTurn[]) => void;
}

/** Earlier messages of a sample conversation (oldest first), each from the customer or the shop. */
export function PlaybookConversationField({ turns, readOnly = false, onChange }: Props) {
  const t = useT();
  const update = (index: number, patch: Partial<TestTurn>) => onChange(turns.map((turn, i) => (i === index ? { ...turn, ...patch } : turn)));
  return (
    <div className="space-y-2">
      <p className="text-sm font-medium">{t("botsInboxes.playbook.conv.title")}</p>
      {turns.map((turn, index) => (
        <div key={index} className="flex flex-wrap items-center gap-2">
          <div className="w-36">
            <Picker
              options={[
                { value: "customer", label: t("botsInboxes.playbook.conv.customer") },
                { value: "shop", label: t("botsInboxes.playbook.conv.shop") },
              ]}
              value={turn.role}
              disabled={readOnly}
              onChange={(value) => update(index, { role: value === "shop" ? "shop" : "customer" })}
            />
          </div>
          <div className="min-w-48 flex-1">
            <Input value={turn.text} maxLength={1000} readOnly={readOnly} aria-label={t("botsInboxes.playbook.conv.text")} onChange={(e) => update(index, { text: e.target.value })} />
          </div>
          {!readOnly && (
            <Button type="button" variant="outline" size="sm" onClick={() => onChange(turns.filter((_, i) => i !== index))}>
              {t("botsInboxes.playbook.conv.remove")}
            </Button>
          )}
        </div>
      ))}
      {!readOnly && turns.length < maxTurns && (
        <Button type="button" variant="outline" size="sm" onClick={() => onChange([...turns, { role: turns.at(-1)?.role === "customer" ? "shop" : "customer", text: "" }])}>
          {t("botsInboxes.playbook.conv.add")}
        </Button>
      )}
    </div>
  );
}
