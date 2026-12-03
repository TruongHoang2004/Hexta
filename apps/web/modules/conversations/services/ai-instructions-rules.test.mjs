import { test } from "node:test";
import assert from "node:assert/strict";
import {
  aiInstructionsMaxLength,
  aiInstructionsProblem,
  normalizeAIInstructions,
  runeCount,
} from "./ai-instructions-rules.ts";

test("empty and whitespace-only drafts are valid and clear the instructions", () => {
  assert.equal(aiInstructionsProblem(""), null);
  assert.equal(aiInstructionsProblem("  \n\t "), null);
  assert.equal(normalizeAIInstructions("  \n "), "");
});

test("newlines and tabs are allowed, other control characters are not", () => {
  assert.equal(aiInstructionsProblem("Xưng “shop”.\n\tGọi khách là “bạn”."), null);
  assert.equal(aiInstructionsProblem("a\u0000b"), "control");
  assert.equal(aiInstructionsProblem("a\rb"), "control");
  assert.equal(aiInstructionsProblem("a\u007Fb"), "control");
  assert.equal(aiInstructionsProblem("a\u0085b"), "control");
});

test("braces are rejected because they look like template variables", () => {
  assert.equal(aiInstructionsProblem("Chào {name}"), "braces");
  assert.equal(aiInstructionsProblem("chỉ dấu }"), "braces");
});

test("length is counted in code points after trimming", () => {
  const max = "a".repeat(aiInstructionsMaxLength);
  assert.equal(aiInstructionsProblem(`  ${max}\n`), null);
  assert.equal(aiInstructionsProblem(`${max}b`), "tooLong");
  // An emoji is two UTF-16 units but one code point.
  assert.equal(runeCount("😀"), 1);
  assert.equal(aiInstructionsProblem("😀".repeat(aiInstructionsMaxLength)), null);
});

test("a leading or trailing NEL is trimmed like Go's strings.TrimSpace", () => {
  assert.equal(normalizeAIInstructions("\u0085Xưng em\u0085"), "Xưng em");
  assert.equal(aiInstructionsProblem("Xưng em\u0085"), null);
});
