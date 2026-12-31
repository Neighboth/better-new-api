package model

import (
	"context"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"gorm.io/gorm"
)

// ManagedTunnelState contains only the persisted routing policy, never channel
// keys. A missing channel has a nil status after the LEFT JOIN.
type ManagedTunnelState struct {
	ChannelID     int
	Assigned      bool
	ChannelStatus *int
	ChannelType   int
}

func (s ManagedTunnelState) Runnable() bool {
	if !s.Assigned || s.ChannelStatus == nil || *s.ChannelStatus != common.ChannelStatusEnabled {
		return false
	}
	return s.ChannelType == constant.ChannelTypeOpenCode ||
		s.ChannelType == constant.ChannelTypeKiloCodeAnon ||
		s.ChannelType == constant.ChannelTypeOHVCloudAnon
}

const ManagedTunnelStateBatchSize = 128

func managedTunnelStateQuery(ctx context.Context) *gorm.DB {
	return DB.WithContext(ctx).Table("proxy_pool_channel_psiphons AS t").
		Select("t.channel_id, t.enabled AS assigned, c.status AS channel_status, c.type AS channel_type").
		Joins("LEFT JOIN channels AS c ON c.id = t.channel_id")
}

// ListManagedTunnelStates advances by channel ID so a bounded maintenance pass
// cannot repeatedly service only the first page of a large assignment table.
func ListManagedTunnelStates(ctx context.Context, afterChannelID, limit int) ([]ManagedTunnelState, error) {
	if limit <= 0 || limit > ManagedTunnelStateBatchSize {
		limit = ManagedTunnelStateBatchSize
	}
	var states []ManagedTunnelState
	err := managedTunnelStateQuery(ctx).Where("t.channel_id > ?", afterChannelID).
		Order("t.channel_id ASC").Limit(limit).Scan(&states).Error
	return states, err
}

// ManagedTunnelStatesForChannels rechecks running transports independently of
// the startup cursor. Missing assignment rows are deliberately absent.
func ManagedTunnelStatesForChannels(ctx context.Context, channelIDs []int) ([]ManagedTunnelState, error) {
	if len(channelIDs) == 0 {
		return nil, nil
	}
	if len(channelIDs) > ManagedTunnelStateBatchSize {
		channelIDs = channelIDs[:ManagedTunnelStateBatchSize]
	}
	var states []ManagedTunnelState
	err := managedTunnelStateQuery(ctx).Where("t.channel_id IN ?", channelIDs).Scan(&states).Error
	return states, err
}
