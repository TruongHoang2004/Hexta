"use client";

import { Checkbox } from "@hexta/ui";
import { useT } from "@/lib/i18n/provider";
import { liveTools, type LiveTool } from "../../services/bot-playbooks";

interface Props {
  disabled: LiveTool[];
  readOnly: boolean;
  onChange: (disabled: LiveTool[]) => void;
}

/** The live tools (product search, stock, order status) this bot may use; all are on by default. */
export function PlaybookToolsField({ disabled, readOnly, onChange }: Props) {
  const t = useT();
  return (
    <fieldset className="space-y-2">
      <legend className="text-sm font-semibold">{t("agents.playbook.toolsTitle")}</legend>
      <p className="text-xs text-muted">{t("agents.playbook.toolsHint")}</p>
      {liveTools.map((tool) => (
        <label key={tool} className="flex items-start gap-2 text-sm">
          <Checkbox
            checked={!disabled.includes(tool)}
            disabled={readOnly}
            onCheckedChange={(checked) => onChange(checked === true ? disabled.filter((item) => item !== tool) : [...disabled, tool])}
          />
          <span>
            {t(`agents.playbook.tools.${tool}`)}
            <span className="block text-xs text-muted">{t(`agents.playbook.tools.${tool}Hint`)}</span>
          </span>
        </label>
      ))}
    </fieldset>
  );
}
