// Public surface of the scripts module (MVP 5 bot reply scripts): routes import only from here.
export { ScriptsScreen } from "./components/scripts/scripts-screen";
export { ScriptPermissionsScreen } from "./components/permissions/script-permissions-screen";
// Shared with the conversations module: a bot playbook rule answers with one of the workspace's active scripts.
export { scripts as scriptsApi } from "./services/scripts";
export type { ScriptSummary } from "./types";
