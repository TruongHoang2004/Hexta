import { redirect } from "next/navigation";

// Replaced by Settings › Agents (EPIC-013 R3): inboxes and the reply mode became the agent of each channel.
export default async function Page({ params }: { params: Promise<{ tenantId: string }> }) {
  const { tenantId } = await params;
  redirect(`/tenants/${tenantId}/settings/agents`);
}
