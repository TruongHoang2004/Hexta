package repository

import (
	"context"
	stderrors "errors"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"gorm.io/gorm"
)

// Read-only lookups for the bot's live tools (plan 2026-12-04 ai-live-tools). Every query is tenant scoped and takes
// no locks; the tool service bounds sizes and decides what the model may see.

// VariantStock returns the available quantity of each listed variant that has an inventory row.
func (r *SalesRepository) VariantStock(ctx context.Context, tenant string, variantIDs []string) (map[string]int, *apperrors.Error) {
	result := map[string]int{}
	if len(variantIDs) == 0 {
		return result, nil
	}
	var rows []model.InventoryItem
	if err := r.db.WithContext(ctx).Select("variant_id", "available_qty").
		Where("tenant_id = ? AND variant_id IN ?", tenant, variantIDs).Find(&rows).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	for _, row := range rows {
		result[row.VariantID] = row.AvailableQty
	}
	return result, nil
}

// VariantBySKU returns the variant with this SKU and its active product; nil when none.
func (r *SalesRepository) VariantBySKU(ctx context.Context, tenant, sku string) (*model.ProductVariant, *model.Product, *apperrors.Error) {
	var variant model.ProductVariant
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND sku = ?", tenant, sku).First(&variant).Error
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, salesDBError(ctx, err)
	}
	var product model.Product
	err = r.db.WithContext(ctx).Where("tenant_id = ? AND id = ? AND status = ?", tenant, variant.ProductID, model.ProductStatusActive).First(&product).Error
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, salesDBError(ctx, err)
	}
	return &variant, &product, nil
}

// ThreadOrders returns the newest orders created from any session (turn) of this conversation thread, at most
// limit, without items or locks. The thread comes from the run's bot decision, so the AI can never choose whose
// orders it reads.
func (r *SalesRepository) ThreadOrders(ctx context.Context, tenant, thread string, limit int) ([]model.Order, *apperrors.Error) {
	rows := []model.Order{}
	turns := r.db.WithContext(ctx).Table("messaging_turns").Select("id").Where("tenant_id = ? AND thread_id = ?", tenant, thread)
	if err := r.db.WithContext(ctx).Where("tenant_id = ? AND messaging_turn_id IN (?)", tenant, turns).
		Order("created_at DESC, id").Limit(limit).Find(&rows).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	return rows, nil
}
