"use client";

import { useT } from "@/lib/i18n/provider";
import { customerIntents, type PlaybookRule } from "../../services/bot-playbooks";
import { testRoutes, type TestFailure } from "../../services/bot-tests";

interface Props {
  failures: TestFailure[];
  /** The playbook's rules, to name a rule that did not apply. */
  rules: PlaybookRule[];
}

/** Why a test case failed, worded from the API's failure codes with the expected and actual values. */
export function PlaybookTestFailures({ failures, rules }: Props) {
  const t = useT();
  const none = t("botsInboxes.playbook.tests.failures.none");
  // Values outside the known lists (a newer API) are shown as they are.
  const route = (value: string) => {
    const known = testRoutes.find((item) => item === value);
    return known ? t(`botsInboxes.playbook.route.${known}`) : value || none;
  };
  const intent = (value: string) => {
    const known = customerIntents.find((item) => item === value);
    return known ? t(`desk.intent.${known}`) : value || none;
  };
  const words = (failure: TestFailure) => {
    switch (failure.code) {
      case "route":
        return t("botsInboxes.playbook.tests.failures.route", { expected: route(failure.expected), actual: route(failure.actual) });
      case "intent":
        return t("botsInboxes.playbook.tests.failures.intent", { expected: intent(failure.expected), actual: intent(failure.actual) });
      case "rule": {
        const rule = rules.find((item) => item.id === failure.expected);
        return t("botsInboxes.playbook.tests.failures.rule", { rule: rule?.name || failure.expected });
      }
      case "missing_phrase":
      case "forbidden_phrase":
        return t(`botsInboxes.playbook.tests.failures.${failure.code}`, { phrase: failure.expected });
      default:
        return t(`botsInboxes.playbook.tests.failures.${failure.code === "rate_limited" ? "rate_limited" : "run_error"}`);
    }
  };
  return (
    <ul className="list-disc pl-5 text-xs text-error">
      {failures.map((failure, index) => (
        <li key={`${failure.code}-${failure.expected}-${index}`}>{words(failure)}</li>
      ))}
    </ul>
  );
}
