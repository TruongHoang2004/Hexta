// Client-side mirror of the API's AI instructions validation (pure, no React or SDK) so the owner sees problems
// before saving. The API trims and enforces the same rules again; this never grants anything.

/** Longest instructions the API accepts, in Unicode code points after trimming. */
export const aiInstructionsMaxLength = 2000;

/** Why a draft cannot be saved; each value has a localized message under replyMode.instructions.problems. */
export type AIInstructionsProblem = "tooLong" | "control" | "braces";

// Control characters (Go unicode.IsControl: C0, DEL and C1) other than tab and newline.
const controlChars = /[\u0000-\u0008\u000B-\u001F\u007F-\u009F]/;

/** Code points, the unit the API counts (a JavaScript string length counts UTF-16 units). */
export const runeCount = (text: string) => [...text].length;

/** The text the API stores for a draft. */
// Go's strings.TrimSpace also trims U+0085 (NEL), which String.prototype.trim keeps.
export const normalizeAIInstructions = (text: string) => text.replace(/^[\s\u0085]+|[\s\u0085]+$/g, "");

/** First rule the draft breaks, or null when the API would accept it. An empty draft is valid: it clears them. */
export function aiInstructionsProblem(draft: string): AIInstructionsProblem | null {
  const text = normalizeAIInstructions(draft);
  if (runeCount(text) > aiInstructionsMaxLength) return "tooLong";
  if (controlChars.test(text)) return "control";
  // Braces look like template variables to the prompt builder.
  if (text.includes("{") || text.includes("}")) return "braces";
  return null;
}
