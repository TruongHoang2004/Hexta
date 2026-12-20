package bootstrap

import (
	"context"
	"testing"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// messagingFacade composes the read and write services so scenario tests can drive both sides.
// Conversations first rebuilds the read model, standing in for the asynchronous projector.
type messagingFacade struct {
	*service.MessagingCommandService
	*service.MessagingQueryService
	views repository.ConversationViewStore
}

func newMessagingFacade(repo *repository.MessagingRepository) *messagingFacade {
	return &messagingFacade{service.NewMessagingCommandService(repo), service.NewMessagingQueryService(repo), repo.ConversationViews()}
}

func (f *messagingFacade) Conversations(ctx context.Context, tenant, actor string, input types.MessagingQuery) (types.MessagingPage, *apperrors.Error) {
	if err := f.views.Rebuild(ctx, tenant); err != nil {
		return types.MessagingPage{}, err
	}
	return f.MessagingQueryService.Conversations(ctx, tenant, actor, input)
}

// claimAndSend takes a waiting conversation with the thread action claim and sends text on the member session it
// opens (EPIC-013 R4: claim is a thread action; send is a session action of the session's handler).
func (f *messagingFacade) claimAndSend(ctx context.Context, tenant, member, threadID string, version int64, text string) (*types.MessagingMessage, *apperrors.Error) {
	conversation, err := f.ClaimThread(ctx, tenant, member, threadID, version)
	if err != nil {
		return nil, err
	}
	turn := conversation.Turn
	return f.SendTurnMessage(ctx, tenant, member, turn.ID, types.TurnSendInput{ClientMessageID: uuid.NewString(), Text: text, ExpectedVersion: turn.Version})
}

// fixtureTenant creates an active tenant through the tenant repository, so it has its default team, default (team)
// agent and default bot like a real one (E10), and adds the members; everyone joins the default team.
func fixtureTenant(t *testing.T, db *gorm.DB, id, owner string, members ...string) {
	t.Helper()
	ctx := context.Background()
	tenants := repository.NewTenantDBRepository(db)
	if _, err := tenants.CreateTenant(ctx, &model.Tenant{ID: id, Name: "Fixture", Slug: id, OwnerID: owner, Status: model.TenantStatusActive}, owner); err != nil {
		t.Fatal(err)
	}
	for _, member := range members {
		if _, err := tenants.AddTenantMember(ctx, &model.TenantMember{TenantID: id, UserID: member, Role: model.RoleMember}); err != nil {
			t.Fatal(err)
		}
	}
}
