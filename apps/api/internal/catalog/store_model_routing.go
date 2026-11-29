package channel

import (
	"errors"
	"fmt"

	"github.com/QuantumNous/new-api/internal/common/dbx"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// maxRouteWeight bounds an operator-configured weight. The selector accumulates
// weights in uint, so a value near the integer ceiling could overflow the total
// and bias the draw. Rejecting absurd input at the API boundary keeps that
// arithmetic honest.
const maxRouteWeight = 1_000_000

// MaxRouteWeight is the exported bound for the transport handlers.
const MaxRouteWeight = maxRouteWeight

func validateRouteWeight(weight int) error {
	if weight < 0 {
		return errors.New("weight must be >= 0")
	}
	if weight > maxRouteWeight {
		return fmt.Errorf("weight must be <= %d", maxRouteWeight)
	}
	return nil
}

// ChannelModelRouting is a per-(channel, model) scheduling override.
//
// Both fields are nullable: NULL means "inherit the channel default"
// (channels.priority / channels.weight). Only an explicit value overrides it.
// The model key is the channel's configured model name, not a public alias:
// one channel row can serve several aliases through model_mapping, and the
// override belongs to the configured model, shared by all of them.
type ChannelModelRouting struct {
	ChannelId int    `json:"channel_id" gorm:"primaryKey;autoIncrement:false"`
	Model     string `json:"model" gorm:"primaryKey;autoIncrement:false;type:varchar(255)"`
	Priority  *int64 `json:"priority"`
	Weight    *int   `json:"weight"`
}

// GetModelRoutingOverrides returns every override row for one channel.
func GetModelRoutingOverrides(channelID int) ([]ChannelModelRouting, error) {
	var rows []ChannelModelRouting
	if err := dbx.DB.Where("channel_id = ?", channelID).Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// SaveModelRoutingOverride inserts or updates one (channel, model) override.
// A nil field keeps the existing value, and the DELETE endpoint is the explicit
// way to reset a field to "inherit channel default". Merging rather than
// assigning both columns from the request is what keeps a priority-only edit
// from erasing a weight override.
//
// When the request carries a weight, it is written through to every route unit
// of that model in the same transaction: the selector reads static_weight, so an
// override must reach each key. A priority-only request deliberately skips that
// write, preserving per-unit weights already tuned in the route-unit table.
//
// The mutation runs inside MutateGatewayRouting so the gateway revision bumps
// and other replicas learn about the change.
func SaveModelRoutingOverride(channelID int, model string, priority *int64, weight *int) error {
	if channelID <= 0 || model == "" {
		return errors.New("channel_id and model are required")
	}
	if weight != nil {
		if err := validateRouteWeight(*weight); err != nil {
			return err
		}
	}
	_, err := MutateGatewayRouting(func(tx *gorm.DB) error {
		var existing ChannelModelRouting
		err := dbx.LockForUpdate(tx).Where("channel_id = ? AND model = ?", channelID, model).Take(&existing).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		merged := ChannelModelRouting{
			ChannelId: channelID,
			Model:     model,
			Priority:  existing.Priority,
			Weight:    existing.Weight,
		}
		if priority != nil {
			merged.Priority = priority
		}
		if weight != nil {
			merged.Weight = weight
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "channel_id"}, {Name: "model"}},
			DoUpdates: clause.AssignmentColumns([]string{"priority", "weight"}),
		}).Create(&merged).Error; err != nil {
			return err
		}
		if weight == nil {
			return nil
		}
		return tx.Model(&ChannelModelRoute{}).
			Where("channel_id = ? AND public_model_alias = ?", channelID, model).
			Update("static_weight", *weight).Error
	})
	return err
}

// ClearModelRoutingOverride removes one override and restores the inherited
// channel weight on every route unit of that model. The restore deliberately
// covers all of the model's rows: an override was authoritative for the whole
// model, so removing it returns every key to the channel default — unlike a
// channel-default change, which only touches rows still inheriting the old
// value. Runs inside MutateGatewayRouting so the gateway revision bumps.
func ClearModelRoutingOverride(channelID int, model string, inheritedWeight int) error {
	_, err := MutateGatewayRouting(func(tx *gorm.DB) error {
		if err := tx.Where("channel_id = ? AND model = ?", channelID, model).
			Delete(&ChannelModelRouting{}).Error; err != nil {
			return err
		}
		return tx.Model(&ChannelModelRoute{}).
			Where("channel_id = ? AND public_model_alias = ?", channelID, model).
			Update("static_weight", inheritedWeight).Error
	})
	return err
}

// EffectiveModelRouting resolves one model's (priority, weight) from the
// channel default and an optional override. nil means "use channel default".
func EffectiveModelRouting(channel *Channel, override *ChannelModelRouting, defaultWeight int) (int64, int) {
	priority := int64(0)
	if channel != nil {
		priority = channel.GetPriority()
	}
	weight := defaultWeight
	if channel != nil && channel.Weight != nil {
		weight = *channel.Weight
	}
	if override != nil {
		if override.Priority != nil {
			priority = *override.Priority
		}
		if override.Weight != nil {
			weight = *override.Weight
		}
	}
	return priority, weight
}
