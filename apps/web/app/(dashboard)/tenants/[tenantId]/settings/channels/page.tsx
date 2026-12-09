import { ChannelGroupsSection } from "@/modules/publishing";
import { ChannelsScreen } from "@/modules/settings";

export default function Page() {
  return (
    <>
      <ChannelsScreen />
      <ChannelGroupsSection />
    </>
  );
}
