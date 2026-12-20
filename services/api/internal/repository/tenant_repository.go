package repository

import (
	"context"
	stdErrors "errors"

	"github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"gorm.io/gorm"
)

type ITenantRepository interface {
	CreateTenant(ctx context.Context, tenant *model.Tenant, ownerID string) (*model.Tenant, *errors.Error)
	GetTenantByID(ctx context.Context, id string) (*model.Tenant, *errors.Error)
	// GetCurrentTenant always reads the database; authorization must not use cached tenant status.
	GetCurrentTenant(ctx context.Context, id string) (*model.Tenant, *errors.Error)
	GetTenantBySlug(ctx context.Context, slug string) (*model.Tenant, *errors.Error)
	UpdateTenant(ctx context.Context, tenant *model.Tenant) (*model.Tenant, *errors.Error)
	GetUserTenants(ctx context.Context, userID string) ([]*model.Tenant, *errors.Error)
	GetTenantMember(ctx context.Context, tenantID, userID string) (*model.TenantMember, *errors.Error)
	ListTenantMembers(ctx context.Context, tenantID string) ([]*model.TenantMember, *errors.Error)
	// TenantMemberEmails maps each current member's user ID to the email of their sign-in identity.
	TenantMemberEmails(ctx context.Context, tenantID string) (map[string]string, *errors.Error)
	AddTenantMember(ctx context.Context, member *model.TenantMember) (*model.TenantMember, *errors.Error)
}

type TenantRepository struct {
	*baseRepository
}

func NewTenantDBRepository(db *gorm.DB) *TenantRepository {
	return &TenantRepository{baseRepository: NewBaseRepository(db)}
}

func (r *TenantRepository) CreateTenant(ctx context.Context, tenant *model.Tenant, ownerID string) (*model.Tenant, *errors.Error) {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(tenant).Error; err != nil {
			return err
		}

		ownerMember := &model.TenantMember{
			TenantID: tenant.ID,
			UserID:   ownerID,
			Role:     model.RoleOwner,
		}

		if err := tx.Create(ownerMember).Error; err != nil {
			return err
		}

		// The new tenant gets its default team, default agent and disabled AI bot (E10); the owner joins the default team.
		return newAgentSync(ctx, tx).memberJoined(tenant.ID, ownerID)
	})

	if err != nil {
		return nil, r.returnError(ctx, err)
	}

	return tenant, nil
}

func (r *TenantRepository) GetTenantByID(ctx context.Context, id string) (*model.Tenant, *errors.Error) {
	var tenant model.Tenant
	if err := r.db.WithContext(ctx).Where("id = ?", id).First(&tenant).Error; err != nil {
		if stdErrors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, r.returnError(ctx, err)
	}
	return &tenant, nil
}

func (r *TenantRepository) GetCurrentTenant(ctx context.Context, id string) (*model.Tenant, *errors.Error) {
	return r.GetTenantByID(ctx, id)
}

func (r *TenantRepository) GetTenantBySlug(ctx context.Context, slug string) (*model.Tenant, *errors.Error) {
	var tenant model.Tenant
	if err := r.db.WithContext(ctx).Where("slug = ?", slug).First(&tenant).Error; err != nil {
		if stdErrors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, r.returnError(ctx, err)
	}
	return &tenant, nil
}

func (r *TenantRepository) UpdateTenant(ctx context.Context, tenant *model.Tenant) (*model.Tenant, *errors.Error) {
	if err := r.db.WithContext(ctx).Save(tenant).Error; err != nil {
		return nil, r.returnError(ctx, err)
	}
	return tenant, nil
}

func (r *TenantRepository) GetUserTenants(ctx context.Context, userID string) ([]*model.Tenant, *errors.Error) {
	var tenants []*model.Tenant
	err := r.db.WithContext(ctx).
		Joins("JOIN tenant_members ON tenant_members.tenant_id = tenants.id").
		Where("tenant_members.user_id = ?", userID).
		Order("tenants.created_at DESC").
		Find(&tenants).Error

	if err != nil {
		return nil, r.returnError(ctx, err)
	}
	return tenants, nil
}

func (r *TenantRepository) GetTenantMember(ctx context.Context, tenantID, userID string) (*model.TenantMember, *errors.Error) {
	var member model.TenantMember
	if err := r.db.WithContext(ctx).Where("tenant_id = ? AND user_id = ?", tenantID, userID).First(&member).Error; err != nil {
		if stdErrors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, r.returnError(ctx, err)
	}
	return &member, nil
}

func (r *TenantRepository) ListTenantMembers(ctx context.Context, tenantID string) ([]*model.TenantMember, *errors.Error) {
	var members []*model.TenantMember
	if err := r.db.WithContext(ctx).Where("tenant_id = ?", tenantID).Order("created_at ASC").Find(&members).Error; err != nil {
		return nil, r.returnError(ctx, err)
	}
	return members, nil
}

func (r *TenantRepository) TenantMemberEmails(ctx context.Context, tenantID string) (map[string]string, *errors.Error) {
	rows := []struct {
		UserID     string
		Identifier string
	}{}
	// Local and Google identities both store the account email as the identifier; prefer the local one.
	err := r.db.WithContext(ctx).Table("identities AS i").
		Select("i.user_id, i.identifier").
		Joins("JOIN tenant_members AS m ON m.user_id = i.user_id AND m.tenant_id = ?", tenantID).
		Where("i.provider IN ?", []model.Provider{model.ProviderLocal, model.ProviderGoogle}).
		Order("CASE WHEN i.provider = 'local' THEN 0 ELSE 1 END, i.created_at").
		Scan(&rows).Error
	if err != nil {
		return nil, r.returnError(ctx, err)
	}
	emails := make(map[string]string, len(rows))
	for _, row := range rows {
		if _, seen := emails[row.UserID]; !seen {
			emails[row.UserID] = row.Identifier
		}
	}
	return emails, nil
}

// AddTenantMember adds the member and its human agent (in the default team) in one transaction.
func (r *TenantRepository) AddTenantMember(ctx context.Context, member *model.TenantMember) (*model.TenantMember, *errors.Error) {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(member).Error; err != nil {
			return err
		}
		return newAgentSync(ctx, tx).memberJoined(member.TenantID, member.UserID)
	})
	if err != nil {
		return nil, r.returnError(ctx, err)
	}
	return member, nil
}
