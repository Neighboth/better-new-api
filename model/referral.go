package model

import (
	"context"
	"errors"

	"github.com/QuantumNous/new-api/common"
)

// ListReferralInvitees exposes only active, accessible usernames. Archived and
// restricted account identities remain administrator-only. The owner is always
// supplied by the authenticated caller, never by a query/body user ID.
func ListReferralInvitees(ctx context.Context, ownerID, page, pageSize int) ([]string, int64, error) {
	if ownerID <= 0 || page < 1 || page > 1000000 || pageSize < 1 || pageSize > 100 {
		return nil, 0, errors.New("invalid referral pagination")
	}
	query := DB.WithContext(ctx).Model(&User{}).Where("inviter_id = ? AND status = ?", ownerID, common.UserStatusEnabled)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	usernames := make([]string, 0, pageSize)
	err := query.Order("id ASC").Offset((page-1)*pageSize).Limit(pageSize).Pluck("username", &usernames).Error
	return usernames, total, err
}
