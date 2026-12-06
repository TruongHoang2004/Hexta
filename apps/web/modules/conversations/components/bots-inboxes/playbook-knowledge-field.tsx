"use client";

import { Checkbox } from "@hexta/ui";
import { useLocale, useT } from "@/lib/i18n/provider";
import { knowledgeTagKey, normalizeKnowledgeTags, playbookKnowledgeTagsMax } from "../../services/bot-playbooks";

interface Props {
  /** The tenant's tags (product categories, document tags). */
  available: string[];
  selected: string[];
  readOnly: boolean;
  onChange: (selected: string[]) => void;
}

/**
 * Which knowledge this bot answers from (tenant bot customization P5, owner decision B5). Nothing selected: all of it.
 * With tags selected: products and documents with one of them, plus everything untagged.
 */
export function PlaybookKnowledgeField({ available, selected, readOnly, onChange }: Props) {
  const t = useT();
  const keys = new Set(selected.map(knowledgeTagKey));
  // A selected tag no product or document uses any more still shows, so it can be cleared.
  const locale = useLocale();
  const tags = normalizeKnowledgeTags([...available, ...selected]).sort((a, b) => a.localeCompare(b, locale));
  const full = selected.length >= playbookKnowledgeTagsMax;
  return (
    <fieldset className="space-y-2">
      <legend className="text-sm font-semibold">{t("botsInboxes.playbook.knowledgeTitle")}</legend>
      <p className="text-xs text-muted">
        {selected.length === 0 ? t("botsInboxes.playbook.knowledgeAll") : t("botsInboxes.playbook.knowledgeScoped")}
      </p>
      {tags.length === 0 ? (
        <p className="text-xs text-muted">{t("botsInboxes.playbook.knowledgeNone")}</p>
      ) : (
        <div className="flex flex-wrap gap-x-4 gap-y-2">
          {tags.map((tag) => {
            const key = knowledgeTagKey(tag);
            const checked = keys.has(key);
            return (
              <label key={key} className="flex items-center gap-2 text-sm">
                <Checkbox
                  checked={checked}
                  disabled={readOnly || (!checked && full)}
                  onCheckedChange={(value) =>
                    onChange(value === true ? [...selected, tag] : selected.filter((item) => knowledgeTagKey(item) !== key))
                  }
                />
                {tag}
              </label>
            );
          })}
        </div>
      )}
    </fieldset>
  );
}
