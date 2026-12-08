package service

import (
	"context"
	"testing"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
)

func TestPublishingGroupsDriveAccess(t *testing.T) {
	f, channels, _ := channelServiceFixture(t)
	ctx := context.Background()
	connectPages(t, channels, f.tenant, f.owner, "page-a", "page-b")
	pageA := events.ChannelID(f.tenant, types.ChannelPlatformFacebook, "page-a")
	groups := NewPublishingGroupService(repository.NewPublishingGroupRepository(f.db), ChannelSettings{PublishingEnabled: true})
	input := types.PublishingGroupInput{Name: " Flagship ", RequireApproval: true, ChannelIDs: []string{pageA, pageA},
		Members: []types.PublishingGroupMember{{UserID: f.sale, Role: types.PublishingRoleEditor}}}

	// A member neither manages groups nor sees an ungrouped channel.
	_, err := groups.Create(ctx, f.tenant, f.sale, input)
	requireSalesStatus(t, err, 403)
	if manageable, _, list, err := groups.Groups(ctx, f.tenant, f.sale); err != nil || manageable || len(list) != 0 {
		t.Fatal("member must have nothing to manage", err)
	}
	if access, err := groups.Access(ctx, f.tenant, f.sale); err != nil || len(access) != 0 {
		t.Fatal("ungrouped channels are hidden", access, err)
	}
	if access, err := groups.Access(ctx, f.tenant, f.owner); err != nil || len(access) != 2 {
		t.Fatal("owner sees every channel", access, err)
	}

	created, err := groups.Create(ctx, f.tenant, f.owner, input)
	if err != nil || created.Name != "Flagship" || len(created.ChannelIDs) != 1 {
		t.Fatal("create", created, err)
	}
	access, err := groups.Access(ctx, f.tenant, f.sale)
	if err != nil || len(access) != 1 || access[0].ID != pageA || !access[0].CanCreate() || access[0].CanPublishDirectly() {
		t.Fatal("editor under approval", access, err)
	}
	duplicate := input
	duplicate.Name = "FLAGSHIP"
	_, err = groups.Create(ctx, f.tenant, f.owner, duplicate)
	requireSalesStatus(t, err, 409)

	// Channels and members of another workspace are refused, and so is another workspace's group.
	for _, bad := range []types.PublishingGroupInput{
		{Name: "x", ChannelIDs: []string{events.ChannelID(f.other, types.ChannelPlatformFacebook, "page-a")}},
		{Name: "x", Members: []types.PublishingGroupMember{{UserID: "stranger", Role: types.PublishingRoleViewer}}},
		{Name: "x", Members: []types.PublishingGroupMember{{UserID: f.sale, Role: "root"}}},
	} {
		_, err = groups.Create(ctx, f.tenant, f.owner, bad)
		requireSalesStatus(t, err, 400)
	}
	_, err = groups.Update(ctx, f.tenant, "stranger", created.ID, input)
	requireSalesStatus(t, err, 403)
	// The same person owning a second workspace cannot reach this group or channel from it.
	_, err = groups.Update(ctx, f.other, f.owner, created.ID, types.PublishingGroupInput{Name: "x", ExpectedVersion: created.Version})
	requireSalesStatus(t, err, 404)
	_, err = groups.Create(ctx, f.other, f.owner, types.PublishingGroupInput{Name: "x", ChannelIDs: []string{pageA}})
	requireSalesStatus(t, err, 400)

	input.ExpectedVersion, input.RequireApproval = created.Version, false
	updated, err := groups.Update(ctx, f.tenant, f.owner, created.ID, input)
	if err != nil || updated.Version != 2 {
		t.Fatal("update", err)
	}
	_, err = groups.Update(ctx, f.tenant, f.owner, created.ID, input)
	requireSalesStatus(t, err, 409)
	if access, _ = groups.Access(ctx, f.tenant, f.sale); len(access) != 1 || !access[0].CanPublishDirectly() {
		t.Fatal("editor without approval publishes directly", access)
	}

	// Leaving the workspace ends the group role.
	if err := f.db.Exec("DELETE FROM tenant_members WHERE tenant_id = ? AND user_id = ?", f.tenant, f.sale).Error; err != nil {
		t.Fatal(err)
	}
	_, err = groups.Access(ctx, f.tenant, f.sale)
	requireSalesStatus(t, err, 403)
	if _, list, _, _ := groups.Groups(ctx, f.tenant, f.owner); len(list) != 1 || len(list[0].Members) != 0 {
		t.Fatal("removed member must not be listed", list)
	}
	requireSalesStatus(t, groups.Delete(ctx, f.tenant, f.owner, created.ID, 1), 409)
	if err := groups.Delete(ctx, f.tenant, f.owner, created.ID, updated.Version); err != nil {
		t.Fatal(err)
	}

	off := NewPublishingGroupService(repository.NewPublishingGroupRepository(f.db), ChannelSettings{})
	_, err = off.Create(ctx, f.tenant, f.owner, input)
	requireSalesStatus(t, err, 403)
	if access, err := off.Access(ctx, f.tenant, f.owner); err != nil || len(access) != 0 {
		t.Fatal("nothing while publishing is off", access, err)
	}
}
