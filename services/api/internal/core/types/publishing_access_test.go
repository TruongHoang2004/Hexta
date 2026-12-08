package types

import "testing"

func TestResolvePublishingAccess(t *testing.T) {
	channels := []PublishingChannel{{ID: "a"}, {ID: "b"}, {ID: "alone"}}
	groups := []PublishingGroup{
		{ChannelIDs: []string{"a", "b"}, Members: []PublishingGroupMember{{UserID: "u", Role: PublishingRoleEditor}}},
		{ChannelIDs: []string{"a"}, Members: []PublishingGroupMember{{UserID: "u", Role: PublishingRoleApprover}}},
		{ChannelIDs: []string{"b"}, RequireApproval: true, Members: []PublishingGroupMember{{UserID: "other", Role: PublishingRoleViewer}}},
	}
	got := ResolvePublishingAccess(false, "u", channels, groups)
	if len(got) != 2 || got[0].Role != PublishingRoleApprover || got[1].Role != PublishingRoleEditor {
		t.Fatal("most able role per channel, ungrouped channel hidden", got)
	}
	if !got[0].CanPublishDirectly() || !got[1].CanCreate() || got[1].CanApprove() || got[1].CanPublishDirectly() {
		t.Fatal("approval from any group holding the channel binds editors", got)
	}
	admin := ResolvePublishingAccess(true, "boss", channels, groups)
	if len(admin) != 3 || admin[2].Role != PublishingRoleManager || !admin[1].CanPublishDirectly() {
		t.Fatal("administrators manage every channel", admin)
	}
	viewer := ResolvePublishingAccess(false, "other", channels, groups)
	if len(viewer) != 1 || viewer[0].CanCreate() || viewer[0].CanPublishDirectly() {
		t.Fatal("viewer", viewer)
	}
	unknown := ResolvePublishingAccess(false, "x", channels, []PublishingGroup{{ChannelIDs: []string{"a"}, Members: []PublishingGroupMember{{UserID: "x", Role: "root"}}}})
	if len(unknown) != 0 {
		t.Fatal("an unknown role grants nothing", unknown)
	}
}
