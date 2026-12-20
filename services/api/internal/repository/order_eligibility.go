package repository

import (
	"context"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
)

// OrderEligibilityPort is everything work management needs from orders (DDD plan phase 2): whether an order exists in
// the tenant and may receive work. Work management depends on this narrow port, never on order repositories, models
// or items, so orders and work can later live behind different contracts. The lookup locks the order so identical
// concurrent creates serialize.
type OrderEligibilityPort interface {
	OrderForWork(ctx context.Context, tenant, orderID string) (*types.WorkEligibleOrder, *apperrors.Error)
}

// salesOrderEligibility adapts the sales repository to the port inside core-platform.
type salesOrderEligibility struct{ sales *SalesRepository }

func (a salesOrderEligibility) OrderForWork(ctx context.Context, tenant, orderID string) (*types.WorkEligibleOrder, *apperrors.Error) {
	order, err := a.sales.Order(ctx, tenant, orderID)
	if err != nil {
		return nil, err
	}
	return &types.WorkEligibleOrder{ID: order.ID, Confirmed: order.Status == model.OrderStatusConfirmed}, nil
}
