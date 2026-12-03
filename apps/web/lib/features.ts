// Build-time feature switches (NEXT_PUBLIC_* values are inlined when the web image is built).

/** Google sign-in buttons on /login and /register. Hidden unless the build sets NEXT_PUBLIC_GOOGLE_LOGIN=true. */
export const googleLoginEnabled = process.env.NEXT_PUBLIC_GOOGLE_LOGIN === "true";

/**
 * The desk acts on conversations through the agent action endpoints (send, transfer, resolve). Rollback switch:
 * building with NEXT_PUBLIC_CONVERSATION_ACTIONS=legacy uses the older turn command routes, which the API keeps.
 */
export const conversationActionsEnabled = process.env.NEXT_PUBLIC_CONVERSATION_ACTIONS !== "legacy";
