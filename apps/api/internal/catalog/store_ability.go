package channel

import (
	"errors"
	"fmt"
	"github.com/QuantumNous/new-api/internal/common/dbx"
	"sync"

	"github.com/QuantumNous/new-api/internal/common"
	"github.com/QuantumNous/new-api/internal/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Ability struct {
	Group     string `json:"group" gorm:"type:varchar(64);primaryKey;autoIncrement:false"`
	Model     string `json:"model" gorm:"type:varchar(255);primaryKey;autoIncrement:false"`
	ChannelId int    `json:"channel_id" gorm:"primaryKey;autoIncrement:false;index"`
	Enabled   bool   `json:"enabled"`
	// AutoDisabled marks a row disabled by health/routing automation rather
	// than by an operator. Only marked rows are eligible for automatic
	// recovery; a manual disable is never silently revived.
	AutoDisabled bool    `json:"auto_disabled" gorm:"not null;default:false"`
	Tag          *string `json:"tag" gorm:"index"`
}

type AbilityWithChannel struct {
	Ability
	ChannelType int `json:"channel_type"`
}

// ChannelModelDisabled is the durable per-(channel, alias) disable switch.
// Ability rows are derived data: an alias save, a channel status flip or a
// visibility-mode change deletes and reinserts them, so a disable flag stored
// only on the ability row would be erased by the next rebuild. Every rebuild
// consults this table instead, which lets an operator disable (Auto=false) and
// an automatic one (Auto=true) survive arbitrary re-derivations; only Auto
// rows are eligible for automatic recovery. Model carries the alias, because
// ability rows are alias-scoped rather than upstream-model-scoped.
type ChannelModelDisabled struct {
	ChannelId int    `json:"channel_id" gorm:"primaryKey;autoIncrement:false"`
	Model     string `json:"model" gorm:"primaryKey;size:255;autoIncrement:false"`
	Auto      bool   `json:"auto" gorm:"not null;default:false"`
	UpdatedAt int64  `json:"updated_at" gorm:"bigint"`
}

func (ChannelModelDisabled) TableName() string { return "channel_model_disabled" }

func GetAllEnableAbilityWithChannels() ([]AbilityWithChannel, error) {
	var abilities []AbilityWithChannel
	err := dbx.DB.Table("abilities").
		Select("abilities.*, channels.type as channel_type").
		Joins("left join channels on abilities.channel_id = channels.id").
		Where("abilities.enabled = ?", true).
		Scan(&abilities).Error
	return abilities, err
}

func GetGroupEnabledModels(group string) []string {
	var models []string
	// Find distinct models
	dbx.DB.Table("abilities").Where(dbx.GroupCol()+" = ? and enabled = ?", group, true).Distinct("model").Pluck("model", &models)
	return models
}

func GetEnabledModels() []string {
	var models []string
	// Find distinct models
	dbx.DB.Table("abilities").Where("enabled = ?", true).Distinct("model").Pluck("model", &models)
	return models
}

// filterAbilitiesByRequestPathAndModel restricts candidates by request path and
// model for the DB (non-memory-cache) selection path. Only Advanced Custom
// (type 58) channels are path-checked: kept only when one of their routes matches
// requestPath and model; all other channel types always pass. When requestPath is
// empty, filtering is skipped.
func filterAbilitiesByRequestPathAndModel(abilities []Ability, requestPath string, model string) []Ability {
	if requestPath == "" || len(abilities) == 0 {
		return abilities
	}

	channelIds := make([]int, 0, len(abilities))
	seen := make(map[int]struct{}, len(abilities))
	for _, ability := range abilities {
		if _, ok := seen[ability.ChannelId]; ok {
			continue
		}
		seen[ability.ChannelId] = struct{}{}
		channelIds = append(channelIds, ability.ChannelId)
	}

	var channels []*Channel
	if err := dbx.DB.Where("id IN ?", channelIds).Find(&channels).Error; err != nil {
		// On error, fall back to unfiltered candidates to avoid blocking selection
		return abilities
	}

	advancedConfigs := make(map[int]*dto.AdvancedCustomConfig)
	for _, channel := range channels {
		if channel.Type == constant.ChannelTypeAdvancedCustom {
			advancedConfigs[channel.Id] = channel.GetOtherSettings().AdvancedCustom
		}
	}

	filtered := make([]Ability, 0, len(abilities))
	for _, ability := range abilities {
		config, isAdvancedCustom := advancedConfigs[ability.ChannelId]
		if !isAdvancedCustom {
			filtered = append(filtered, ability)
			continue
		}
		if config != nil && config.SupportsPathForModel(requestPath, model) {
			filtered = append(filtered, ability)
		}
	}
	return filtered
}

func (channel *Channel) AddAbilities(tx *gorm.DB) error {
	// Public aliases are owned by ModelAliasProfile/RouteMember. Channel model
	// inventory must not recreate plaza aliases or visibility rows.
	return nil
}

func deleteAbilitiesWithTx(tx *gorm.DB, channelID int) error {
	if tx == nil {
		return errors.New("ability deletion requires a transaction")
	}
	return tx.Where("channel_id = ?", channelID).Delete(&Ability{}).Error
}

// UpdateAbilities updates abilities of this channel.
// Make sure the channel is completed before calling this function.
func (channel *Channel) UpdateAbilities(tx *gorm.DB) error {
	// Alias visibility is rebuilt only by SaveAliasRouteConfig. Channel edits may
	// clean stale members, but they never expand channel.Models into aliases.
	return nil
}

// RebuildChannelRouting rewrites one channel's ability rows and resyncs its
// route rows under a single MutateGatewayRouting revision. Callers that changed
// a channel's model list outside the channel CRUD path — the upstream model
// sync is the one in tree — must use this instead of UpdateAbilities alone:
// abilities without a route resync leave newly added models unroutable and
// removed models still serving.
func (channel *Channel) RebuildChannelRouting() error {
	_, err := MutateGatewayRouting(func(tx *gorm.DB) error {
		if err := channel.UpdateAbilities(tx); err != nil {
			return err
		}
		return SyncChannelModelRoutesWithTx(tx, channel.Id)
	})
	return err
}

func UpdateAbilityStatus(channelId int, status bool) error {
	return updateAbilityStatusWithTx(dbx.DB, channelId, status)
}

// updateAbilityStatusWithTx is the tx-aware form of UpdateAbilityStatus. It
// writes the enabled column for every ability row of the channel through the
// given transaction so callers can commit it together with the channel status
// and the gateway routing revision bump.
func updateAbilityStatusWithTx(tx *gorm.DB, channelId int, status bool) error {
	// Channel-level changes own the whole row set, so any model-level auto
	// marker is stale here: the channel status (not the ability marker) is
	// what recovery follows.
	return tx.Model(&Ability{}).Where("channel_id = ?", channelId).
		Updates(map[string]any{"enabled": status, "auto_disabled": false}).Error
}

// updateAbilityStatusByTagWithTx is the tx-aware form of
// UpdateAbilityStatusByTag. It flips the enabled column for every ability
// row carrying the given tag inside the outer transaction so the channel
// status update and the routing revision bump commit together.
func updateAbilityStatusByTagWithTx(tx *gorm.DB, tag string, status bool) error {
	return tx.Model(&Ability{}).Where("tag = ?", tag).
		Updates(map[string]any{"enabled": status, "auto_disabled": false}).Error
}

// updateAbilityStatusByModelWithTx is the tx-aware form of
// DisableChannelModel. It flips the enabled column for every ability
// row matching both the given channel_id and model_name inside the outer
// transaction. It deliberately does NOT filter on group, so a single
// channel+model pair across all groups has its enabled status flipped —
// a single dead model on an otherwise healthy channel should not cost the
// channel its other models.
func updateAbilityStatusByModelWithTx(tx *gorm.DB, channelID int, modelName string, status bool, autoDisabled bool) error {
	return tx.Model(&Ability{}).
		Where("channel_id = ? AND model = ?", channelID, modelName).
		Updates(map[string]any{"enabled": status, "auto_disabled": autoDisabled}).Error
}

// DisableChannelModel isolates one model on one channel: every ability row
// matching the channel_id and model_name flips to enabled=false inside one
// MutateGatewayRouting revision, and SyncChannelModelRoutesWithTx derives the
// matching route rows to enabled=false in the same transaction, so the model
// disappears from the marketplace AND stops receiving traffic together.
// A single disabled model on an otherwise healthy channel should not cost the
// channel its other models; this helper spans ALL groups deliberately.
// The row is marked auto_disabled=false: this is an operator action and
// automatic recovery must not revive it.
// Returns an error if modelName is empty, as there is nothing specific to disable.
func DisableChannelModel(channelID int, modelName string) error {
	return setChannelModelEnabled(channelID, modelName, false, false)
}

// ChannelModelAbilityState 是某渠道下单个模型的 ability 状态快照。
type ChannelModelAbilityState struct {
	Model        string
	Enabled      bool
	AutoDisabled bool
}

// LoadChannelModelAbilityStates 一次查询返回该渠道所有模型的 ability 状态，
// 供探测策略判定"当前是否已自动禁用/是否可恢复"。
func LoadChannelModelAbilityStates(channelID int) (map[string]ChannelModelAbilityState, error) {
	var rows []Ability
	if err := dbx.DB.Select("model", "enabled", "auto_disabled").
		Where("channel_id = ?", channelID).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]ChannelModelAbilityState, len(rows))
	for _, row := range rows {
		// 同模型多分组会有多行；只要有一行 enabled 即视为该模型仍可路由。
		prev, seen := out[row.Model]
		state := ChannelModelAbilityState{
			Model:        row.Model,
			Enabled:      row.Enabled,
			AutoDisabled: row.AutoDisabled,
		}
		if seen {
			state.Enabled = prev.Enabled || row.Enabled
			state.AutoDisabled = prev.AutoDisabled && row.AutoDisabled
		}
		out[row.Model] = state
	}
	return out, nil
}

// AutoDisableChannelModel is the automatic counterpart of DisableChannelModel:
// it marks the rows auto_disabled=true so startup recovery can revive them
// after the health episode passes. No health path calls it today (health
// exclusion is the live cooldown only); it exists so any future automatic
// path has a recoverable, auditable shape.
func AutoDisableChannelModel(channelID int, modelName string) error {
	return setChannelModelEnabled(channelID, modelName, false, true)
}

func setChannelModelEnabled(channelID int, modelName string, enabled bool, autoDisabled bool) error {
	if modelName == "" {
		return fmt.Errorf("model name must not be empty")
	}
	_, err := MutateGatewayRouting(func(tx *gorm.DB) error {
		// The durable row is written first: the rebuild below reads it, and the
		// ability flip alone is not enough to keep the model disabled.
		if err := writeChannelModelDisabledWithTx(tx, channelID, modelName, enabled, autoDisabled); err != nil {
			return err
		}
		if err := updateAbilityStatusByModelWithTx(tx, channelID, modelName, enabled, autoDisabled); err != nil {
			return err
		}
		// The ability row alone no longer decides candidacy, so the channel's route
		// rows must be resynced or the disabled model keeps serving.
		return SyncChannelModelRoutesWithTx(tx, channelID)
	})
	return err
}

// channelModelDisabledKey identifies one durable disable row.
type channelModelDisabledKey struct {
	channelID int
	model     string
}

// loadChannelModelDisabledWithTx returns the disable state of every (channel,
// model) pair of channelIDs. The value is the Auto marker, which the alias
// ability rebuild copies onto the derived row so automatic recovery still knows
// which disables it may clear.
func loadChannelModelDisabledWithTx(tx *gorm.DB, channelIDs []int) (map[channelModelDisabledKey]bool, error) {
	if len(channelIDs) == 0 {
		return nil, nil
	}
	var rows []ChannelModelDisabled
	if err := tx.Where("channel_id IN ?", channelIDs).Find(&rows).Error; err != nil {
		return nil, err
	}
	disabled := make(map[channelModelDisabledKey]bool, len(rows))
	for _, row := range rows {
		disabled[channelModelDisabledKey{channelID: row.ChannelId, model: row.Model}] = row.Auto
	}
	return disabled, nil
}

// writeChannelModelDisabledWithTx records (enabled=false) or clears
// (enabled=true) the durable disable row of one (channel, model) pair.
func writeChannelModelDisabledWithTx(tx *gorm.DB, channelID int, modelName string, enabled bool, autoDisabled bool) error {
	if enabled {
		return clearChannelModelDisabledWithTx(tx, channelID, modelName, false)
	}
	row := ChannelModelDisabled{
		ChannelId: channelID, Model: modelName, Auto: autoDisabled, UpdatedAt: common.GetTimestamp(),
	}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "channel_id"}, {Name: "model"}},
		DoUpdates: clause.AssignmentColumns([]string{"auto", "updated_at"}),
	}).Create(&row).Error
}

// clearChannelModelDisabledWithTx drops the durable disable rows of one
// (channel, model) pair so the next rebuild re-enables it. autoOnly keeps
// operator disables in place: automatic recovery must not override a human
// decision.
func clearChannelModelDisabledWithTx(tx *gorm.DB, channelID int, modelName string, autoOnly bool) error {
	if tx == nil {
		return gorm.ErrInvalidTransaction
	}
	query := tx.Where("channel_id = ? AND model = ?", channelID, modelName)
	if autoOnly {
		query = query.Where("auto = ?", true)
	}
	return query.Delete(&ChannelModelDisabled{}).Error
}

// UpdateAbilityStatusByTag remains the public convenience wrapper. It
// delegates to the tx-aware form with the shared DB handle so callers that
// are not inside a MutateGatewayRouting transaction keep working.
func UpdateAbilityStatusByTag(tag string, status bool) error {
	return updateAbilityStatusByTagWithTx(dbx.DB, tag, status)
}

// updateAbilityByTagWithTx is the tx-aware form of UpdateAbilityByTag. It
// writes the tag column for every ability row carrying the given tag inside the
// outer transaction. Priority and weight are gone with the tier scheduler.
func updateAbilityByTagWithTx(tx *gorm.DB, tag string, newTag *string) error {
	ability := Ability{}
	if newTag != nil {
		ability.Tag = newTag
	}
	return tx.Model(&Ability{}).Where("tag = ?", tag).Updates(ability).Error
}

// UpdateAbilityByTag remains the public convenience wrapper. It delegates to
// the tx-aware form with the shared DB handle.
func UpdateAbilityByTag(tag string, newTag *string) error {
	return updateAbilityByTagWithTx(dbx.DB, tag, newTag)
}

// deleteAbilitiesByChannelIDsWithTx deletes every ability row whose
// channel_id is in ids inside the given transaction, so batch channel
// deletion and the routing revision bump commit atomically.
func deleteAbilitiesByChannelIDsWithTx(tx *gorm.DB, ids []int) error {
	if len(ids) == 0 {
		return nil
	}
	return tx.Where("channel_id in (?)", ids).Delete(&Ability{}).Error
}

// deleteAbilitiesByTagWithTx deletes every ability row carrying the given tag
// inside the given transaction. Used when channels sharing a tag are removed.
func deleteAbilitiesByTagWithTx(tx *gorm.DB, tag string) error {
	return tx.Where("tag = ?", tag).Delete(&Ability{}).Error
}

// deleteAbilitiesByStatusWithTx deletes every ability row whose channel has
// the given status, inside the given transaction.
func deleteAbilitiesByStatusWithTx(tx *gorm.DB, status int64) error {
	return tx.Where("channel_id IN (SELECT id FROM channels WHERE status = ?)", status).Delete(&Ability{}).Error
}

var fixLock = sync.Mutex{}

func FixAbility() (int, int, error) {
	lock := fixLock.TryLock()
	if !lock {
		return 0, 0, errors.New("已经有一个修复任务在运行中，请稍后再试")
	}
	defer fixLock.Unlock()

	// The rebuild is route-visible work, so it commits through
	// MutateGatewayRouting like every other mutation: one transaction, one
	// gateway routing revision bump. A failure rolls the whole repair back
	// instead of leaving a half-rebuilt ability set behind. MySQL TRUNCATE
	// would implicitly commit the transaction, so the clear is a plain DELETE
	// on every dialect.
	var successCount, failCount int
	_, err := MutateGatewayRouting(func(tx *gorm.DB) error {
		if err := tx.Exec("DELETE FROM abilities").Error; err != nil {
			common.SysLog(fmt.Sprintf("Delete abilities failed: %s", err.Error()))
			return err
		}
		var channels []*Channel
		if err := tx.Model(&Channel{}).Find(&channels).Error; err != nil {
			return err
		}
		for _, channel := range channels {
			if err := channel.AddAbilities(tx); err != nil {
				common.SysLog(fmt.Sprintf("Add abilities for channel %d failed: %s", channel.Id, err.Error()))
				failCount++
				continue
			}
			if err := SyncChannelModelRoutesWithTx(tx, channel.Id); err != nil {
				common.SysLog(fmt.Sprintf("Resync routes for channel %d failed: %s", channel.Id, err.Error()))
				failCount++
				continue
			}
			successCount++
		}
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	InitChannelCache()
	return successCount, failCount, nil
}
