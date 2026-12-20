// Public surface of the conversations module: routes and other modules import only from here.
export { InboxScreen } from "./components/inbox/inbox-screen";
// Settings › Agents and Teams (EPIC-013 R3): who answers each channel belongs to conversation handling.
export { AgentsScreen } from "./components/agents/agents-screen";
export { TeamsScreen } from "./components/agents/teams-screen";
// Used by Settings › Channels: the agent each channel connection answers with.
export { ConnectionAgentField } from "./components/agents/connection-agent-field";
export { useConnectionAgents } from "./hooks/use-connection-agent";
// Shared with the scripts module: names the members who edited or published a script version.
export { useTenantMembers } from "./hooks/use-tenant-members";
