package channel

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	ratio_setting "github.com/QuantumNous/new-api/internal/catalog/configure_ratio"
	"github.com/QuantumNous/new-api/internal/common"
	"github.com/QuantumNous/new-api/internal/common/dbx"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Alias status is the plaza visibility switch. Only the explicit disabled
// value hides an alias: the zero value keeps every pre-existing row and every
// fixture that omits the field visible, so the column can be added without a
// data migration.
const (
	AliasStatusEnabled  = 1
	AliasStatusDisabled = 2
)

func aliasStatusEnabled(status int) bool {
	return status != AliasStatusDisabled
}

// ModelAliasProfile stores alias-level configuration that does not belong to a
// channel. Model metadata and base pricing keep their existing storage for now;
// this profile owns visibility and the route tree root.
//
// Groups belong to the alias alone: VisibleGroups is the only group dimension
// that grants ability rows. A channel's own group list no longer contributes.
type ModelAliasProfile struct {
	Alias         string `json:"alias" gorm:"size:255;primaryKey;autoIncrement:false"`
	VisibleGroups string `json:"visible_groups" gorm:"type:text"`
	// Status hides the alias from the plaza and revokes its ability rows when
	// set to AliasStatusDisabled.
	Status    int   `json:"status" gorm:"not null;default:1"`
	UpdatedAt int64 `json:"updated_at" gorm:"bigint"`
}

func (ModelAliasProfile) TableName() string { return "model_alias_profiles" }

// ModelAliasRouteLayer is one context pool under an alias. Kind=all is the
// catch-all fallback; Kind=range uses half-open [ContextMin, ContextMax)
// intervals. A nil upper bound means unbounded.
type ModelAliasRouteLayer struct {
	Id         int    `json:"id" gorm:"primaryKey;autoIncrement"`
	Alias      string `json:"alias" gorm:"size:255;index:idx_alias_layer_alias,priority:1"`
	Kind       string `json:"kind" gorm:"size:16"`
	ContextMin *int64 `json:"context_min"`
	ContextMax *int64 `json:"context_max"`
	Enabled    bool   `json:"enabled"`
	SortOrder  int    `json:"sort_order" gorm:"index:idx_alias_layer_alias,priority:2"`
}

func (ModelAliasRouteLayer) TableName() string { return "model_alias_route_layers" }

// ModelAliasRouteMember is a schedulable upstream model under one layer. Null
// priority/weight means inherit the channel/model default; explicit zero is a
// real value. PricingId points at a complete route-level pricing contract.
type ModelAliasRouteMember struct {
	Id            int    `json:"id" gorm:"primaryKey;autoIncrement"`
	LayerId       int    `json:"layer_id" gorm:"uniqueIndex:idx_alias_member,priority:1;index:idx_alias_member_layer"`
	ChannelId     int    `json:"channel_id" gorm:"uniqueIndex:idx_alias_member,priority:2;index:idx_alias_member_channel"`
	KeyIndex      int    `json:"key_index" gorm:"uniqueIndex:idx_alias_member,priority:3"`
	UpstreamModel string `json:"upstream_model" gorm:"size:255;uniqueIndex:idx_alias_member,priority:4"`
	Priority      *int64 `json:"priority"`
	Weight        *int   `json:"weight"`
	Enabled       bool   `json:"enabled"`
	SortOrder     int    `json:"sort_order" gorm:"index:idx_alias_member_layer,priority:2"`
	PricingId     *int   `json:"pricing_id" gorm:"index"`
}

func (ModelAliasRouteMember) TableName() string { return "model_alias_route_members" }

// ModelAliasRoutePricing is a complete billing contract. Route pricing never
// merges individual fields with alias pricing: a member either inherits the
// alias contract or uses this whole contract.
type ModelAliasRoutePricing struct {
	Id                        int      `json:"id" gorm:"primaryKey;autoIncrement"`
	MemberId                  int      `json:"member_id" gorm:"uniqueIndex:idx_alias_route_pricing_member"`
	Mode                      string   `json:"billing_mode" gorm:"size:32"`
	ModelPrice                float64  `json:"price"`
	ModelRatio                float64  `json:"ratio"`
	CompletionRatio           float64  `json:"completion_ratio"`
	CacheRatio                *float64 `json:"cache_ratio,omitempty"`
	CreateCacheRatio          *float64 `json:"create_cache_ratio,omitempty"`
	ImageRatio                *float64 `json:"image_ratio,omitempty"`
	AudioRatio                *float64 `json:"audio_ratio,omitempty"`
	AudioCompletionRatio      *float64 `json:"audio_completion_ratio,omitempty"`
	BillingExpr               string   `json:"billing_expr,omitempty" gorm:"type:text"`
	BillingContextTier        string   `json:"billing_context_tier,omitempty" gorm:"type:text"`
	BillingContextTierPerCall string   `json:"billing_context_tier_per_call,omitempty" gorm:"type:text"`
}

func (ModelAliasRoutePricing) TableName() string { return "model_alias_route_pricing" }

type ModelAliasRouteMigrationMarker struct {
	Id        int   `json:"id" gorm:"primaryKey;autoIncrement:false"`
	AppliedAt int64 `json:"applied_at" gorm:"bigint"`
}

func (ModelAliasRouteMigrationMarker) TableName() string {
	return "model_alias_route_migration_markers"
}

type AliasRouteLayerInput struct {
	Id         int                     `json:"id,omitempty"`
	Kind       string                  `json:"kind"`
	ContextMin *int64                  `json:"context_min"`
	ContextMax *int64                  `json:"context_max"`
	Enabled    bool                    `json:"enabled"`
	SortOrder  int                     `json:"sort_order"`
	Members    []AliasRouteMemberInput `json:"members"`
}

type AliasRouteMemberInput struct {
	Id            int                     `json:"id,omitempty"`
	ChannelId     int                     `json:"channel_id"`
	KeyIndex      int                     `json:"key_index"`
	UpstreamModel string                  `json:"upstream_model"`
	Priority      *int64                  `json:"priority"`
	Weight        *int                    `json:"weight"`
	Enabled       bool                    `json:"enabled"`
	SortOrder     int                     `json:"sort_order"`
	Pricing       *AliasRoutePricingInput `json:"pricing"`
}

type AliasRoutePricingInput struct {
	Mode                      string   `json:"billing_mode"`
	ModelPrice                float64  `json:"price"`
	ModelRatio                float64  `json:"ratio"`
	CompletionRatio           float64  `json:"completion_ratio"`
	CacheRatio                *float64 `json:"cache_ratio"`
	CreateCacheRatio          *float64 `json:"create_cache_ratio"`
	ImageRatio                *float64 `json:"image_ratio"`
	AudioRatio                *float64 `json:"audio_ratio"`
	AudioCompletionRatio      *float64 `json:"audio_completion_ratio"`
	BillingExpr               string   `json:"billing_expr"`
	BillingContextTier        string   `json:"billing_context_tier"`
	BillingContextTierPerCall string   `json:"billing_context_tier_per_call"`
}

type AliasRouteConfigInput struct {
	Alias         string   `json:"alias"`
	VisibleGroups []string `json:"visible_groups"`
	// Status omits as "leave the stored status alone" so the routing editor can
	// save a route tree without restating visibility.
	Status *int                   `json:"status,omitempty"`
	Layers []AliasRouteLayerInput `json:"layers"`
}

type AliasRouteChannelSummary struct {
	ChannelId   int    `json:"channel_id"`
	ChannelName string `json:"channel_name"`
}

type AliasRouteSummary struct {
	Alias              string                     `json:"alias"`
	Description        string                     `json:"description,omitempty"`
	Icon               string                     `json:"icon,omitempty"`
	Tags               string                     `json:"tags,omitempty"`
	Status             int                        `json:"status"`
	LayerCount         int                        `json:"layer_count"`
	MemberCount        int                        `json:"member_count"`
	EnabledMemberCount int                        `json:"enabled_member_count"`
	RouteModelCount    int                        `json:"route_model_count"`
	ContextLayerCount  int                        `json:"context_layer_count"`
	TotalWeight        int                        `json:"total_weight"`
	VisibleGroups      []string                   `json:"visible_groups"`
	Channels           []AliasRouteChannelSummary `json:"channels"`
	RouteModels        []AliasRouteRouteSummary   `json:"route_models"`
	BasePricing        *Pricing                   `json:"base_pricing,omitempty"`
}

type AliasRouteRouteSummary struct {
	ChannelId     int    `json:"channel_id"`
	ChannelName   string `json:"channel_name"`
	UpstreamModel string `json:"upstream_model"`
}

type AliasRouteMemberDetail struct {
	ModelAliasRouteMember
	ChannelName       string                  `json:"channel_name"`
	ChannelStatus     int                     `json:"channel_status"`
	ChannelPriority   int64                   `json:"channel_priority"`
	ChannelWeight     int                     `json:"channel_weight"`
	EffectivePriority int64                   `json:"effective_priority"`
	EffectiveWeight   int                     `json:"effective_weight"`
	Pricing           *ModelAliasRoutePricing `json:"pricing,omitempty"`
}

type AliasRouteLayerDetail struct {
	ModelAliasRouteLayer
	Members []AliasRouteMemberDetail `json:"members"`
}

type AliasRouteDetail struct {
	Alias         string                  `json:"alias"`
	VisibleGroups []string                `json:"visible_groups"`
	Status        int                     `json:"status"`
	BasePricing   *Pricing                `json:"base_pricing,omitempty"`
	Layers        []AliasRouteLayerDetail `json:"layers"`
}

func splitAliasGroups(raw string) []string {
	seen := make(map[string]struct{})
	for _, item := range strings.Split(raw, ",") {
		group := strings.TrimSpace(item)
		if group == "" {
			continue
		}
		seen[group] = struct{}{}
	}
	groups := make([]string, 0, len(seen))
	for group := range seen {
		groups = append(groups, group)
	}
	sort.Strings(groups)
	return groups
}

// unionAliasGroups merges group lists into one sorted, duplicate-free list.
// Storing the normalized form keeps "a,b" and "b,a,a" equal, so the add-only
// unions below stay idempotent.
func unionAliasGroups(lists ...[]string) []string {
	seen := make(map[string]struct{})
	for _, list := range lists {
		for _, group := range list {
			group = strings.TrimSpace(group)
			if group == "" {
				continue
			}
			seen[group] = struct{}{}
		}
	}
	groups := make([]string, 0, len(seen))
	for group := range seen {
		groups = append(groups, group)
	}
	sort.Strings(groups)
	return groups
}

// unknownVisibleGroups returns the groups GroupRatio does not define. A group
// missing from GroupRatio silently bills at ratio 1, so an alias that declared
// it would serve traffic at the wrong price; the caller rejects the save.
func unknownVisibleGroups(groups []string) []string {
	unknown := make([]string, 0)
	for _, group := range groups {
		group = strings.TrimSpace(group)
		if group == "" || ratio_setting.ContainsGroupRatio(group) {
			continue
		}
		unknown = append(unknown, group)
	}
	return unknown
}

func validateAliasRouteConfig(input AliasRouteConfigInput) error {
	alias := strings.TrimSpace(input.Alias)
	if alias == "" {
		return errors.New("alias is required")
	}
	// Zero means "leave the stored status alone", matching CreateAliasRoute and
	// SaveAliasRouteConfig's write path; only a non-zero value is validated.
	if input.Status != nil && *input.Status != 0 &&
		*input.Status != AliasStatusEnabled && *input.Status != AliasStatusDisabled {
		return fmt.Errorf("invalid alias status %d", *input.Status)
	}
	if unknown := unknownVisibleGroups(input.VisibleGroups); len(unknown) > 0 {
		return fmt.Errorf("unknown visible groups: %s", strings.Join(unknown, ","))
	}
	allCount := 0
	type interval struct{ min, max int64 }
	ranges := make([]interval, 0, len(input.Layers))
	type memberKey struct {
		channelID int
		keyIndex  int
		upstream  string
	}
	for _, layer := range input.Layers {
		if layer.Kind != "all" && layer.Kind != "range" {
			return fmt.Errorf("invalid layer kind %q", layer.Kind)
		}
		// Members are validated for every layer, including the catch-all one:
		// the all layer is the fallback that actually serves most traffic, so a
		// bad channel_id or a duplicated upstream there must fail the save too.
		seen := make(map[memberKey]struct{}, len(layer.Members))
		for _, member := range layer.Members {
			if member.ChannelId <= 0 || strings.TrimSpace(member.UpstreamModel) == "" {
				return errors.New("channel_id and upstream_model are required")
			}
			if member.KeyIndex < 0 {
				return errors.New("key_index must be >= 0")
			}
			if member.Weight != nil && (*member.Weight < 0 || *member.Weight > MaxRouteWeight) {
				return fmt.Errorf("weight must be between 0 and %d", MaxRouteWeight)
			}
			if member.Priority != nil && *member.Priority < 0 {
				return errors.New("priority must be >= 0")
			}
			key := memberKey{
				channelID: member.ChannelId,
				keyIndex:  member.KeyIndex,
				upstream:  strings.TrimSpace(member.UpstreamModel),
			}
			if _, dup := seen[key]; dup {
				return fmt.Errorf(
					"duplicate member (channel_id=%d, key_index=%d, upstream_model=%s) in %s layer",
					member.ChannelId, member.KeyIndex, key.upstream, layer.Kind)
			}
			seen[key] = struct{}{}
		}
		if layer.Kind == "all" {
			allCount++
			if layer.ContextMin != nil || layer.ContextMax != nil {
				return errors.New("all layer must not have context bounds")
			}
			continue
		}
		if layer.ContextMin == nil {
			return errors.New("range layer requires context_min")
		}
		if *layer.ContextMin < 0 {
			return errors.New("invalid context range")
		}
		if layer.ContextMax != nil && *layer.ContextMax <= *layer.ContextMin {
			return errors.New("invalid context range")
		}
		var max int64
		if layer.ContextMax != nil {
			max = *layer.ContextMax
		} else {
			max = 1<<63 - 1
		}
		ranges = append(ranges, interval{*layer.ContextMin, max})
	}
	if allCount != 1 {
		return errors.New("exactly one all layer is required")
	}
	sort.Slice(ranges, func(i, j int) bool { return ranges[i].min < ranges[j].min })
	for i := 1; i < len(ranges); i++ {
		if ranges[i].min < ranges[i-1].max {
			return errors.New("context ranges must not overlap")
		}
	}
	return nil
}

func aliasRoutePricingFromInput(memberId int, input *AliasRoutePricingInput) *ModelAliasRoutePricing {
	if input == nil {
		return nil
	}
	mode := strings.TrimSpace(input.Mode)
	if mode == "" {
		mode = "per-token"
	}
	return &ModelAliasRoutePricing{
		MemberId: memberId, Mode: mode, ModelPrice: input.ModelPrice,
		ModelRatio: input.ModelRatio, CompletionRatio: input.CompletionRatio,
		CacheRatio: input.CacheRatio, CreateCacheRatio: input.CreateCacheRatio,
		ImageRatio: input.ImageRatio, AudioRatio: input.AudioRatio,
		AudioCompletionRatio: input.AudioCompletionRatio,
		BillingExpr:          input.BillingExpr, BillingContextTier: input.BillingContextTier,
		BillingContextTierPerCall: input.BillingContextTierPerCall,
	}
}

// abilityKey is the identity of one ability row: one channel's eligibility for
// one group under one alias.
type abilityKey struct {
	group     string
	channelID int
}

// rebuildAliasAbilitiesWithTx replaces the ability rows of alias from its
// visibility, status and route members. Groups are granted by the alias's own
// visible_groups only: a channel's group list is not part of this decision, so
// there is exactly one place an operator assigns groups. A member contributes a
// row for every visible group; the row is enabled only when the alias is
// enabled, the member is enabled, the channel is enabled, and the durable
// per-(channel, alias) disable table does not veto it.
func rebuildAliasAbilitiesWithTx(tx *gorm.DB, alias string, visibleGroups []string, members []ModelAliasRouteMember, enabledAlias bool) error {
	if err := tx.Where("model = ?", alias).Delete(&Ability{}).Error; err != nil {
		return err
	}
	if !enabledAlias || len(members) == 0 || len(visibleGroups) == 0 {
		return nil
	}
	channelIDs := make([]int, 0, len(members))
	seenChannels := make(map[int]struct{})
	for _, member := range members {
		if _, ok := seenChannels[member.ChannelId]; ok {
			continue
		}
		seenChannels[member.ChannelId] = struct{}{}
		channelIDs = append(channelIDs, member.ChannelId)
	}
	var channels []Channel
	if err := tx.Where("id IN ?", channelIDs).Find(&channels).Error; err != nil {
		return err
	}
	channelByID := make(map[int]*Channel, len(channels))
	for i := range channels {
		channelByID[channels[i].Id] = &channels[i]
	}
	disabled, err := loadChannelModelDisabledWithTx(tx, channelIDs)
	if err != nil {
		return err
	}
	abilities := make(map[abilityKey]Ability, len(members))
	for _, member := range members {
		channel := channelByID[member.ChannelId]
		if channel == nil {
			continue
		}
		enabled := member.Enabled && channel.Status == common.ChannelStatusEnabled
		// Abilities are alias-scoped, so the durable disable key is the alias
		// itself. Migration 4 rewrites legacy upstream-model keys to that shape.
		autoDisabled := false
		if auto, ok := disabled[channelModelDisabledKey{channelID: member.ChannelId, model: alias}]; ok {
			enabled = false
			autoDisabled = auto
		}
		for _, group := range visibleGroups {
			key := abilityKey{group: group, channelID: member.ChannelId}
			current, exists := abilities[key]
			if !exists {
				abilities[key] = Ability{
					Group: group, Model: alias, ChannelId: member.ChannelId,
					Enabled: enabled, AutoDisabled: autoDisabled, Tag: channel.Tag,
				}
				continue
			}
			// Several members can share one (group, channel) pair across layers.
			// The pair is group eligibility, so one enabled member keeps it
			// enabled; which layer serves is the member's own flag.
			next := current
			if enabled {
				next.Enabled = true
				next.AutoDisabled = false
			} else if !current.Enabled {
				next.AutoDisabled = current.AutoDisabled || autoDisabled
			}
			abilities[key] = next
		}
	}
	rows := make([]Ability, 0, len(abilities))
	for _, ability := range abilities {
		rows = append(rows, ability)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Group != rows[j].Group {
			return rows[i].Group < rows[j].Group
		}
		return rows[i].ChannelId < rows[j].ChannelId
	})
	for start := 0; start < len(rows); start += 50 {
		end := start + 50
		if end > len(rows) {
			end = len(rows)
		}
		chunk := rows[start:end]
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&chunk).Error; err != nil {
			return err
		}
	}
	return nil
}

// RebuildAliasAbilitiesForChannel refreshes the ability rows of every alias
// that routes through channelID. A channel edit changes the channel status and
// the durable per-(channel, alias) disable table, but the channel write path
// has no alias knowledge; this resolves the affected aliases from their route
// members and replays the same delete-and-reinsert SaveAliasRouteConfig uses.
// It never resyncs channel routes, so it cannot recurse into
// SyncChannelModelRoutesWithTx. No-op when the channel belongs to no alias or
// the alias tables are absent from the database.
func RebuildAliasAbilitiesForChannel(tx *gorm.DB, channelID int) error {
	if tx == nil {
		return gorm.ErrInvalidTransaction
	}
	aliases, err := aliasNamesForChannelWithTx(tx, channelID)
	if err != nil {
		return err
	}
	for _, alias := range aliases {
		if err := rebuildAliasAbilitiesForAliasWithTx(tx, alias); err != nil {
			return err
		}
	}
	return nil
}

// aliasNamesForChannelWithTx returns the aliases whose layers hold a member
// routed through channelID, sorted for a stable replay order. It is the resolve
// step shared by the ability rebuild and the route-shrink cleanup, and it is a
// no-op on databases that predate the alias tables.
func aliasNamesForChannelWithTx(tx *gorm.DB, channelID int) ([]string, error) {
	if !tx.Migrator().HasTable(&ModelAliasRouteMember{}) {
		return nil, nil
	}
	var layerIDs []int
	if err := tx.Model(&ModelAliasRouteMember{}).
		Where("channel_id = ?", channelID).
		Distinct("layer_id").
		Pluck("layer_id", &layerIDs).Error; err != nil {
		return nil, err
	}
	if len(layerIDs) == 0 {
		return nil, nil
	}
	var aliases []string
	if err := tx.Model(&ModelAliasRouteLayer{}).
		Where("id IN ?", layerIDs).
		Distinct("alias").
		Pluck("alias", &aliases).Error; err != nil {
		return nil, err
	}
	sort.Strings(aliases)
	return aliases, nil
}

// rebuildAliasAbilitiesForAliasWithTx replays one alias's ability rows from its
// stored profile and route tree. It is the single entry point for every
// re-derivation path: channel sync, alias save, the repair endpoints and the
// data migrations. Only enabled layers contribute: a disabled layer is not
// selectable, so it must not grant an ability row either.
func rebuildAliasAbilitiesForAliasWithTx(tx *gorm.DB, alias string) error {
	var profile ModelAliasProfile
	err := tx.Where("alias = ?", alias).Take(&profile).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	var layerIDs []int
	if err := tx.Model(&ModelAliasRouteLayer{}).
		Where("alias = ? AND enabled = ?", alias, true).
		Pluck("id", &layerIDs).Error; err != nil {
		return err
	}
	var members []ModelAliasRouteMember
	if len(layerIDs) > 0 {
		if err := tx.Where("layer_id IN ?", layerIDs).Find(&members).Error; err != nil {
			return err
		}
	}
	return rebuildAliasAbilitiesWithTx(tx, alias, splitAliasGroups(profile.VisibleGroups), members, aliasStatusEnabled(profile.Status))
}

// SaveAliasRouteConfig replaces one alias route tree and its visibility in a
// single gateway mutation. The caller refreshes the cache after commit.
func SaveAliasRouteConfig(input AliasRouteConfigInput) error {
	input.Alias = strings.TrimSpace(input.Alias)
	input.VisibleGroups = unionAliasGroups(input.VisibleGroups)
	if err := validateAliasRouteConfig(input); err != nil {
		return err
	}
	_, err := MutateGatewayRouting(func(tx *gorm.DB) error {
		var profile ModelAliasProfile
		err := dbx.LockForUpdate(tx).Where("alias = ?", input.Alias).Take(&profile).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var layerIDs []int
		if err := tx.Model(&ModelAliasRouteLayer{}).Where("alias = ?", input.Alias).Pluck("id", &layerIDs).Error; err != nil {
			return err
		}
		if len(layerIDs) > 0 {
			var memberIDs []int
			if err := tx.Model(&ModelAliasRouteMember{}).Where("layer_id IN ?", layerIDs).Pluck("id", &memberIDs).Error; err != nil {
				return err
			}
			if len(memberIDs) > 0 {
				if err := tx.Where("member_id IN ?", memberIDs).Delete(&ModelAliasRoutePricing{}).Error; err != nil {
					return err
				}
			}
			if err := tx.Where("layer_id IN ?", layerIDs).Delete(&ModelAliasRouteMember{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("alias = ?", input.Alias).Delete(&ModelAliasRouteLayer{}).Error; err != nil {
			return err
		}

		profile.Alias = input.Alias
		profile.VisibleGroups = strings.Join(input.VisibleGroups, ",")
		if input.Status != nil && *input.Status != 0 {
			profile.Status = *input.Status
		}
		if profile.Status == 0 {
			profile.Status = AliasStatusEnabled
		}
		profile.UpdatedAt = common.GetTimestamp()
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "alias"}},
			DoUpdates: clause.AssignmentColumns([]string{"visible_groups", "status", "updated_at"}),
		}).Create(&profile).Error; err != nil {
			return err
		}

		allMembers := make([]ModelAliasRouteMember, 0)
		for _, layerInput := range input.Layers {
			layer := ModelAliasRouteLayer{
				Alias: input.Alias, Kind: layerInput.Kind, ContextMin: layerInput.ContextMin,
				ContextMax: layerInput.ContextMax, Enabled: layerInput.Enabled, SortOrder: layerInput.SortOrder,
			}
			if err := tx.Create(&layer).Error; err != nil {
				return err
			}
			for _, memberInput := range layerInput.Members {
				member := ModelAliasRouteMember{
					LayerId: layer.Id, ChannelId: memberInput.ChannelId, KeyIndex: memberInput.KeyIndex,
					UpstreamModel: strings.TrimSpace(memberInput.UpstreamModel), Priority: memberInput.Priority,
					Weight: memberInput.Weight, Enabled: memberInput.Enabled, SortOrder: memberInput.SortOrder,
				}
				if err := tx.Create(&member).Error; err != nil {
					return err
				}
				if pricing := aliasRoutePricingFromInput(member.Id, memberInput.Pricing); pricing != nil {
					if err := tx.Create(pricing).Error; err != nil {
						return err
					}
					member.PricingId = &pricing.Id
					if err := tx.Model(&member).Update("pricing_id", pricing.Id).Error; err != nil {
						return err
					}
				}
				allMembers = append(allMembers, member)
			}
		}
		if err := rebuildAliasAbilitiesWithTx(tx, input.Alias, input.VisibleGroups, allMembers, aliasStatusEnabled(profile.Status)); err != nil {
			return err
		}
		// The alias save just changed this alias's ability rows, and route rows
		// mirror the ability table. Re-derive them for every member channel so a
		// channel whose alias became visible (or hidden) is reflected in the route
		// rows immediately instead of waiting for an unrelated channel edit.
		seenChannels := make(map[int]struct{}, len(allMembers))
		for _, member := range allMembers {
			if _, ok := seenChannels[member.ChannelId]; ok {
				continue
			}
			seenChannels[member.ChannelId] = struct{}{}
			if err := deriveRouteEnabledFromAbilities(tx, member.ChannelId); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	InitChannelCache()
	return nil
}

// ErrAliasRouteNotFound reports an alias with no profile row. The delete handler
// maps it to 404 so removing an alias that is already gone is not a server error.
var ErrAliasRouteNotFound = errors.New("alias not found")

// DeleteAliasRoute removes one alias route tree and its visibility in a single
// gateway mutation. The route pricing contracts, members, layers and profile go
// together with the alias's ability rows, so a half-deleted alias can never be
// listed or serve traffic. The caller refreshes the cache after commit.
func DeleteAliasRoute(alias string) error {
	alias = strings.TrimSpace(alias)
	if alias == "" {
		return errors.New("alias is required")
	}
	_, err := MutateGatewayRouting(func(tx *gorm.DB) error {
		var profile ModelAliasProfile
		err := dbx.LockForUpdate(tx).Where("alias = ?", alias).Take(&profile).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrAliasRouteNotFound
		}
		if err != nil {
			return err
		}
		var layerIDs []int
		if err := tx.Model(&ModelAliasRouteLayer{}).Where("alias = ?", alias).Pluck("id", &layerIDs).Error; err != nil {
			return err
		}
		if len(layerIDs) > 0 {
			var memberIDs []int
			if err := tx.Model(&ModelAliasRouteMember{}).Where("layer_id IN ?", layerIDs).Pluck("id", &memberIDs).Error; err != nil {
				return err
			}
			if len(memberIDs) > 0 {
				if err := tx.Where("member_id IN ?", memberIDs).Delete(&ModelAliasRoutePricing{}).Error; err != nil {
					return err
				}
			}
			if err := tx.Where("layer_id IN ?", layerIDs).Delete(&ModelAliasRouteMember{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("alias = ?", alias).Delete(&ModelAliasRouteLayer{}).Error; err != nil {
			return err
		}
		if err := tx.Where("alias = ?", alias).Delete(&ModelAliasProfile{}).Error; err != nil {
			return err
		}
		// An alias without members has no ability rows left to grant; the save
		// path's helper drops them and returns before it would re-insert any.
		return rebuildAliasAbilitiesWithTx(tx, alias, nil, nil, false)
	})
	if err != nil {
		return err
	}
	InitChannelCache()
	return nil
}

func ListAliasRouteSummaries() ([]AliasRouteSummary, error) {
	var profiles []ModelAliasProfile
	if err := dbx.DB.Find(&profiles).Error; err != nil {
		return nil, err
	}
	var layers []ModelAliasRouteLayer
	if err := dbx.DB.Find(&layers).Error; err != nil {
		return nil, err
	}
	var members []ModelAliasRouteMember
	if err := dbx.DB.Find(&members).Error; err != nil {
		return nil, err
	}
	var channels []Channel
	if err := dbx.DB.Select("id", "name").Find(&channels).Error; err != nil {
		return nil, err
	}
	var models []Model
	if err := dbx.DB.Find(&models).Error; err != nil {
		return nil, err
	}
	profileByAlias := make(map[string]ModelAliasProfile, len(profiles))
	for _, profile := range profiles {
		profileByAlias[profile.Alias] = profile
	}
	channelByID := make(map[int]string, len(channels))
	for _, channel := range channels {
		channelByID[channel.Id] = channel.Name
	}
	modelByAlias := make(map[string]Model, len(models))
	for _, model := range models {
		modelByAlias[model.ModelName] = model
	}
	pricingByAlias := make(map[string]Pricing)
	for _, pricing := range GetPricing() {
		pricingByAlias[pricing.ModelName] = pricing
	}
	layerCount := make(map[string]int)
	for _, layer := range layers {
		layerCount[layer.Alias]++
	}
	memberByLayer := make(map[int][]ModelAliasRouteMember)
	for _, member := range members {
		memberByLayer[member.LayerId] = append(memberByLayer[member.LayerId], member)
	}
	aliases := make([]string, 0, len(profileByAlias))
	for alias := range profileByAlias {
		aliases = append(aliases, alias)
	}
	sort.Strings(aliases)
	result := make([]AliasRouteSummary, 0, len(aliases))
	for _, alias := range aliases {
		profile := profileByAlias[alias]
		summary := AliasRouteSummary{Alias: alias, VisibleGroups: splitAliasGroups(profile.VisibleGroups), LayerCount: layerCount[alias], Status: profile.Status}
		if summary.Status == 0 {
			summary.Status = AliasStatusEnabled
		}
		// The alias profile owns plaza visibility; the models row only supplies
		// descriptive metadata. Overwriting Status from the model row would let a
		// stale metadata flag contradict the alias's own switch.
		if model, ok := modelByAlias[alias]; ok {
			summary.Description, summary.Icon, summary.Tags = model.Description, model.Icon, model.Tags
		}
		if pricing, ok := pricingByAlias[alias]; ok {
			pricingCopy := pricing
			summary.BasePricing = &pricingCopy
		}
		routeModels := make(map[string]struct{})
		routesSeen := make(map[string]struct{})
		channelsSeen := make(map[int]struct{})
		for _, layer := range layers {
			if layer.Alias != alias {
				continue
			}
			if layer.Kind == "range" {
				summary.ContextLayerCount++
			}
			for _, member := range memberByLayer[layer.Id] {
				summary.MemberCount++
				if member.Enabled {
					summary.EnabledMemberCount++
					if member.Weight != nil {
						summary.TotalWeight += *member.Weight
					}
				}
				routeModels[member.UpstreamModel] = struct{}{}
				routeKey := fmt.Sprintf("%d|%s", member.ChannelId, member.UpstreamModel)
				if _, ok := routesSeen[routeKey]; !ok {
					routesSeen[routeKey] = struct{}{}
					summary.RouteModels = append(summary.RouteModels, AliasRouteRouteSummary{
						ChannelId:     member.ChannelId,
						ChannelName:   channelByID[member.ChannelId],
						UpstreamModel: member.UpstreamModel,
					})
				}
				if _, ok := channelsSeen[member.ChannelId]; !ok {
					channelsSeen[member.ChannelId] = struct{}{}
					summary.Channels = append(summary.Channels, AliasRouteChannelSummary{ChannelId: member.ChannelId, ChannelName: channelByID[member.ChannelId]})
				}
			}
		}
		summary.RouteModelCount = len(routeModels)
		sort.Slice(summary.Channels, func(i, j int) bool { return summary.Channels[i].ChannelId < summary.Channels[j].ChannelId })
		sort.Slice(summary.RouteModels, func(i, j int) bool {
			if summary.RouteModels[i].ChannelId != summary.RouteModels[j].ChannelId {
				return summary.RouteModels[i].ChannelId < summary.RouteModels[j].ChannelId
			}
			return summary.RouteModels[i].UpstreamModel < summary.RouteModels[j].UpstreamModel
		})
		result = append(result, summary)
	}
	return result, nil
}

func GetAliasRouteDetail(alias string) (*AliasRouteDetail, error) {
	alias = strings.TrimSpace(alias)
	var profile ModelAliasProfile
	if err := dbx.DB.Where("alias = ?", alias).Take(&profile).Error; err != nil {
		return nil, err
	}
	var layers []ModelAliasRouteLayer
	if err := dbx.DB.Where("alias = ?", alias).Order("sort_order ASC, id ASC").Find(&layers).Error; err != nil {
		return nil, err
	}
	layerIDs := make([]int, 0, len(layers))
	for _, layer := range layers {
		layerIDs = append(layerIDs, layer.Id)
	}
	var members []ModelAliasRouteMember
	if len(layerIDs) > 0 {
		if err := dbx.DB.Where("layer_id IN ?", layerIDs).Order("sort_order ASC, id ASC").Find(&members).Error; err != nil {
			return nil, err
		}
	}
	var channels []Channel
	channelIDs := make([]int, 0, len(members))
	for _, member := range members {
		channelIDs = append(channelIDs, member.ChannelId)
	}
	if len(channelIDs) > 0 {
		if err := dbx.DB.Where("id IN ?", channelIDs).Find(&channels).Error; err != nil {
			return nil, err
		}
	}
	channelByID := make(map[int]Channel, len(channels))
	for _, channel := range channels {
		channelByID[channel.Id] = channel
	}
	pricingIDs := make([]int, 0, len(members))
	for _, member := range members {
		if member.PricingId != nil {
			pricingIDs = append(pricingIDs, *member.PricingId)
		}
	}
	var pricings []ModelAliasRoutePricing
	if len(pricingIDs) > 0 {
		if err := dbx.DB.Where("id IN ?", pricingIDs).Find(&pricings).Error; err != nil {
			return nil, err
		}
	}
	pricingByID := make(map[int]ModelAliasRoutePricing, len(pricings))
	for _, pricing := range pricings {
		pricingByID[pricing.Id] = pricing
	}
	membersByLayer := make(map[int][]AliasRouteMemberDetail)
	for _, member := range members {
		channel := channelByID[member.ChannelId]
		priority := channel.GetPriority()
		weight := channelpkgDefaultWeight(&channel)
		if member.Priority != nil {
			priority = *member.Priority
		}
		if member.Weight != nil {
			weight = *member.Weight
		}
		detail := AliasRouteMemberDetail{
			ModelAliasRouteMember: member, ChannelName: channel.Name, ChannelStatus: channel.Status,
			ChannelPriority: channel.GetPriority(), ChannelWeight: channelpkgDefaultWeight(&channel),
			EffectivePriority: priority, EffectiveWeight: weight,
		}
		if member.PricingId != nil {
			if pricing, ok := pricingByID[*member.PricingId]; ok {
				copy := pricing
				detail.Pricing = &copy
			}
		}
		membersByLayer[member.LayerId] = append(membersByLayer[member.LayerId], detail)
	}
	detail := &AliasRouteDetail{Alias: alias, VisibleGroups: splitAliasGroups(profile.VisibleGroups), Status: profile.Status}
	if detail.Status == 0 {
		detail.Status = AliasStatusEnabled
	}
	for _, pricing := range GetPricing() {
		if pricing.ModelName == alias {
			copy := pricing
			detail.BasePricing = &copy
			break
		}
	}
	for _, layer := range layers {
		members := membersByLayer[layer.Id]
		if members == nil {
			// The admin UI treats an empty layer as "no members"; a null array
			// would force every client to special-case it.
			members = []AliasRouteMemberDetail{}
		}
		detail.Layers = append(detail.Layers, AliasRouteLayerDetail{ModelAliasRouteLayer: layer, Members: members})
	}
	return detail, nil
}

func deleteAliasRouteMembersByChannelIDsWithTx(tx *gorm.DB, channelIDs []int) error {
	if len(channelIDs) == 0 {
		return nil
	}
	var memberIDs []int
	if err := tx.Model(&ModelAliasRouteMember{}).Where("channel_id IN ?", channelIDs).Pluck("id", &memberIDs).Error; err != nil {
		return err
	}
	if len(memberIDs) == 0 {
		return nil
	}
	if err := tx.Where("member_id IN ?", memberIDs).Delete(&ModelAliasRoutePricing{}).Error; err != nil {
		return err
	}
	return tx.Where("id IN ?", memberIDs).Delete(&ModelAliasRouteMember{}).Error
}

// deleteAliasRouteMembersForRemovedKeysWithTx drops the members (and their
// route pricing contracts) provisioned by channel route units that no longer
// exist. Only members under the removed key's own alias are touched, so a
// manually added member of another alias survives a channel model rename.
func deleteAliasRouteMembersForRemovedKeysWithTx(tx *gorm.DB, keys []routeUnitKey) error {
	for _, key := range keys {
		var memberIDs []int
		if err := tx.Model(&ModelAliasRouteMember{}).
			Where("channel_id = ? AND key_index = ? AND upstream_model = ? AND layer_id IN (SELECT id FROM model_alias_route_layers WHERE alias = ?)",
				key.ChannelId, key.KeyIndex, key.UpstreamModel, key.PublicModelAlias).
			Pluck("id", &memberIDs).Error; err != nil {
			return err
		}
		if len(memberIDs) == 0 {
			continue
		}
		if err := tx.Where("member_id IN ?", memberIDs).Delete(&ModelAliasRoutePricing{}).Error; err != nil {
			return err
		}
		if err := tx.Where("id IN ?", memberIDs).Delete(&ModelAliasRouteMember{}).Error; err != nil {
			return err
		}
	}
	return nil
}

func deleteAliasRouteMembersOutsideKeyRangeWithTx(tx *gorm.DB, channelID, keySize int) error {
	var memberIDs []int
	if err := tx.Model(&ModelAliasRouteMember{}).Where("channel_id = ? AND key_index >= ?", channelID, keySize).Pluck("id", &memberIDs).Error; err != nil {
		return err
	}
	if len(memberIDs) == 0 {
		return nil
	}
	if err := tx.Where("member_id IN ?", memberIDs).Delete(&ModelAliasRoutePricing{}).Error; err != nil {
		return err
	}
	return tx.Where("id IN ?", memberIDs).Delete(&ModelAliasRouteMember{}).Error
}

// MigrateLegacyAliasRoutes backfills the new alias-owned route tree exactly
// once. The marker commits in the same transaction as the copied rows, so a
// restart can never resurrect members an administrator deleted later.
func MigrateLegacyAliasRoutes() error {
	return dbx.DB.Transaction(func(tx *gorm.DB) error {
		var marker ModelAliasRouteMigrationMarker
		err := tx.Where("id = ?", 1).Take(&marker).Error
		if err == nil {
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var policies []ModelAliasDispatchPolicy
		if err := tx.Find(&policies).Error; err != nil {
			return err
		}
		policyByAlias := make(map[string]ModelAliasDispatchPolicy, len(policies))
		for _, policy := range policies {
			policyByAlias[policy.Alias] = policy
		}
		var abilities []Ability
		if err := tx.Find(&abilities).Error; err != nil {
			return err
		}
		groupsByAlias := make(map[string]map[string]struct{})
		for _, ability := range abilities {
			if groupsByAlias[ability.Model] == nil {
				groupsByAlias[ability.Model] = make(map[string]struct{})
			}
			groupsByAlias[ability.Model][ability.Group] = struct{}{}
		}
		var legacyRoutes []ChannelModelRoute
		if err := tx.Find(&legacyRoutes).Error; err != nil {
			return err
		}
		var contextRoutes []ModelAliasContextRoute
		if err := tx.Find(&contextRoutes).Error; err != nil {
			return err
		}
		aliases := make(map[string]struct{})
		for _, route := range legacyRoutes {
			aliases[route.PublicModelAlias] = struct{}{}
		}
		for _, route := range contextRoutes {
			aliases[route.Alias] = struct{}{}
		}
		for alias := range aliases {
			alias = strings.TrimSpace(alias)
			if alias == "" {
				continue
			}
			groups := make([]string, 0, len(groupsByAlias[alias]))
			for group := range groupsByAlias[alias] {
				groups = append(groups, group)
			}
			sort.Strings(groups)
			profile := ModelAliasProfile{Alias: alias, VisibleGroups: strings.Join(groups, ","), Status: AliasStatusEnabled, UpdatedAt: common.GetTimestamp()}
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&profile).Error; err != nil {
				return err
			}
			if policy, ok := policyByAlias[alias]; ok && policy.Mode == "context_range" {
				type layerKey struct{ min, max int64 }
				layerKeys := make(map[layerKey]int)
				seenByLayer := make(map[int]map[string]struct{})
				hasAll := false
				for _, route := range contextRoutes {
					if route.Alias != alias {
						continue
					}
					key := layerKey{int64(route.ContextMin), int64(route.ContextMax)}
					layerID, ok := layerKeys[key]
					if !ok {
						// The startup channel seed may have provisioned the catch-all
						// layer already; reuse it instead of adding a second one.
						var layer ModelAliasRouteLayer
						if route.ContextMin == 0 && route.ContextMax == 0 {
							hasAll = true
							layer, err = ensureAliasAllLayerWithTx(tx, alias)
							if err != nil {
								return err
							}
						} else {
							min := int64(route.ContextMin)
							layer = ModelAliasRouteLayer{
								Alias: alias, Kind: "range", Enabled: true,
								ContextMin: &min, SortOrder: route.SortOrder,
							}
							if route.ContextMax > 0 {
								max := int64(route.ContextMax)
								layer.ContextMax = &max
							}
							if err := tx.Create(&layer).Error; err != nil {
								return err
							}
						}
						layerID, layerKeys[key] = layer.Id, layer.Id
					}
					memberKey := fmt.Sprintf("%d|%d|%s", route.ChannelId, route.KeyIndex, route.UpstreamModel)
					if seenByLayer[layerID] == nil {
						seenByLayer[layerID] = make(map[string]struct{})
					}
					if _, duplicate := seenByLayer[layerID][memberKey]; duplicate {
						continue
					}
					seenByLayer[layerID][memberKey] = struct{}{}
					weight := route.StaticWeight
					member := ModelAliasRouteMember{LayerId: layerID, ChannelId: route.ChannelId, KeyIndex: route.KeyIndex, UpstreamModel: route.UpstreamModel, Weight: &weight, Enabled: route.Enabled, SortOrder: route.SortOrder}
					if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&member).Error; err != nil {
						return err
					}
				}
				if !hasAll {
					if _, err := ensureAliasAllLayerWithTx(tx, alias); err != nil {
						return err
					}
				}
				continue
			}
			layer, err := ensureAliasAllLayerWithTx(tx, alias)
			if err != nil {
				return err
			}
			seenMembers := make(map[string]struct{})
			for _, route := range legacyRoutes {
				if route.PublicModelAlias != alias {
					continue
				}
				memberKey := fmt.Sprintf("%d|%d|%s", route.ChannelId, route.KeyIndex, route.UpstreamModel)
				if _, duplicate := seenMembers[memberKey]; duplicate {
					continue
				}
				seenMembers[memberKey] = struct{}{}
				weight := route.StaticWeight
				member := ModelAliasRouteMember{LayerId: layer.Id, ChannelId: route.ChannelId, KeyIndex: route.KeyIndex, UpstreamModel: route.UpstreamModel, Weight: &weight, Enabled: route.Enabled, SortOrder: route.Id}
				if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&member).Error; err != nil {
					return err
				}
			}
		}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).
			Create(&ModelAliasRouteMigrationMarker{Id: 1, AppliedAt: time.Now().Unix()}).Error
	})
}

// ensureAliasProfileWithTx creates the profile of alias when it does not exist
// yet. An existing profile is left untouched: channel sync must never resurrect
// a visible group or a status an administrator changed. existing is the
// prefetched profile, or nil.
//
// Groups are not inherited from the channel. The alias is the public model
// entity and the only place a group is assigned, so a provisioned alias starts
// with no visible groups: an operator opens it, picks groups and enables it.
func ensureAliasProfileWithTx(tx *gorm.DB, alias string, existing *ModelAliasProfile) error {
	if existing != nil {
		return nil
	}
	profile := ModelAliasProfile{
		Alias:     alias,
		Status:    AliasStatusEnabled,
		UpdatedAt: common.GetTimestamp(),
	}
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&profile).Error
}

// ensureAliasAllLayerWithTx returns the alias's catch-all layer, creating it
// when the alias has none.
func ensureAliasAllLayerWithTx(tx *gorm.DB, alias string) (ModelAliasRouteLayer, error) {
	var layer ModelAliasRouteLayer
	err := tx.Where("alias = ? AND kind = ?", alias, "all").Order("sort_order ASC, id ASC").Take(&layer).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		layer = ModelAliasRouteLayer{Alias: alias, Kind: "all", Enabled: true}
		err = tx.Create(&layer).Error
	}
	return layer, err
}

// ensureAliasRoutesForChannelRows provisions the alias side of one channel's
// route rows: every channel_model_routes row of the channel gets a profile, the
// alias's all layer and a route member. Existing rows are extended, never
// overwritten — an administrator's layer tree, member flags and pricing survive
// a channel edit. It returns the aliases it touched so the caller decides when
// to replay their abilities.
func ensureAliasRoutesForChannelRows(tx *gorm.DB, channelID int) ([]string, error) {
	if tx == nil {
		return nil, gorm.ErrInvalidTransaction
	}
	if !tx.Migrator().HasTable(&ModelAliasRouteMember{}) || !tx.Migrator().HasTable(&ChannelModelRoute{}) {
		return nil, nil
	}
	var routes []ChannelModelRoute
	if err := tx.Where("channel_id = ?", channelID).Find(&routes).Error; err != nil {
		return nil, err
	}
	if len(routes) == 0 {
		return nil, nil
	}
	aliases := make([]string, 0, len(routes))
	seen := make(map[string]struct{}, len(routes))
	for _, route := range routes {
		alias := strings.TrimSpace(route.PublicModelAlias)
		if alias == "" {
			continue
		}
		if _, ok := seen[alias]; ok {
			continue
		}
		seen[alias] = struct{}{}
		aliases = append(aliases, alias)
	}
	if len(aliases) == 0 {
		return nil, nil
	}

	// One select per table for the whole channel instead of two selects per
	// route row: the common channel save touches dozens of aliases.
	var profiles []ModelAliasProfile
	if err := tx.Where("alias IN ?", aliases).Find(&profiles).Error; err != nil {
		return nil, err
	}
	profileByAlias := make(map[string]*ModelAliasProfile, len(profiles))
	for i := range profiles {
		profileByAlias[profiles[i].Alias] = &profiles[i]
	}
	var layers []ModelAliasRouteLayer
	if err := tx.Where("alias IN ? AND kind = ?", aliases, "all").
		Order("sort_order ASC, id ASC").Find(&layers).Error; err != nil {
		return nil, err
	}
	layerByAlias := make(map[string]ModelAliasRouteLayer, len(aliases))
	for _, layer := range layers {
		if _, ok := layerByAlias[layer.Alias]; !ok {
			layerByAlias[layer.Alias] = layer
		}
	}
	for _, alias := range aliases {
		if err := ensureAliasProfileWithTx(tx, alias, profileByAlias[alias]); err != nil {
			return nil, err
		}
		if _, ok := layerByAlias[alias]; ok {
			continue
		}
		layer := ModelAliasRouteLayer{Alias: alias, Kind: "all", Enabled: true}
		if err := tx.Create(&layer).Error; err != nil {
			return nil, err
		}
		layerByAlias[alias] = layer
	}
	defaultPriority := int64(100)
	defaultWeight := 100
	for _, route := range routes {
		alias := strings.TrimSpace(route.PublicModelAlias)
		if alias == "" {
			continue
		}
		member := ModelAliasRouteMember{
			LayerId: layerByAlias[alias].Id, ChannelId: route.ChannelId, KeyIndex: route.KeyIndex,
			UpstreamModel: route.UpstreamModel, Priority: &defaultPriority, Weight: &defaultWeight,
			Enabled: route.Enabled, SortOrder: route.Id,
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&member).Error; err != nil {
			return nil, err
		}
	}
	return aliases, nil
}

// EnsureAliasRoutesForChannel makes every model of one channel routable as a
// public alias, then replays the abilities of the aliases it touched. Channel
// create/edit funnels through it, so a new channel or a new model on an
// existing channel gets an alias and a route member automatically. The alias is
// provisioned with no visible groups, so it stays hidden until an operator
// assigns groups and enables it.
func EnsureAliasRoutesForChannel(tx *gorm.DB, channelID int) error {
	aliases, err := ensureAliasRoutesForChannelRows(tx, channelID)
	if err != nil {
		return err
	}
	for _, alias := range aliases {
		if err := rebuildAliasAbilitiesForAliasWithTx(tx, alias); err != nil {
			return err
		}
	}
	return nil
}

// SyncAliasRoutesFromChannels reprovisions the alias side of every channel and
// replays every alias's ability rows. It is the repair entry point for
// databases that predate auto-provisioning: channels, aliases and their derived
// abilities end up consistent without an administrator opening each alias. It
// returns the number of aliases replayed and the total member row count.
func SyncAliasRoutesFromChannels() (int, int, error) {
	aliases := 0
	members := int64(0)
	_, err := MutateGatewayRouting(func(tx *gorm.DB) error {
		var channelIDs []int
		if err := tx.Model(&Channel{}).Pluck("id", &channelIDs).Error; err != nil {
			return err
		}
		for _, channelID := range channelIDs {
			if _, err := ensureAliasRoutesForChannelRows(tx, channelID); err != nil {
				return err
			}
		}
		var profileAliases []string
		if err := tx.Model(&ModelAliasProfile{}).Order("alias ASC").Pluck("alias", &profileAliases).Error; err != nil {
			return err
		}
		for _, alias := range profileAliases {
			if err := rebuildAliasAbilitiesForAliasWithTx(tx, alias); err != nil {
				return err
			}
		}
		if err := tx.Model(&ModelAliasRouteMember{}).Count(&members).Error; err != nil {
			return err
		}
		aliases = len(profileAliases)
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	InitChannelCache()
	return aliases, int(members), nil
}

// AliasRouteMeta is the plaza-facing metadata of one alias. It lives on the
// models row keyed by the alias name, because the plaza renders model metadata
// from there; the alias profile owns visibility only.
type AliasRouteMeta struct {
	Alias        string `json:"alias"`
	Description  string `json:"description"`
	Icon         string `json:"icon"`
	Tags         string `json:"tags"`
	VendorID     int    `json:"vendor_id"`
	Endpoints    string `json:"endpoints"`
	Status       int    `json:"status"`
	NameRule     int    `json:"name_rule"`
	SyncOfficial int    `json:"sync_official"`
}

// AliasRouteMetaInput is the editable half of AliasRouteMeta. Alias comes from
// the request path on save.
type AliasRouteMetaInput struct {
	Alias        string `json:"alias,omitempty"`
	Description  string `json:"description"`
	Icon         string `json:"icon"`
	Tags         string `json:"tags"`
	VendorID     int    `json:"vendor_id"`
	Endpoints    string `json:"endpoints"`
	Status       int    `json:"status"`
	NameRule     int    `json:"name_rule"`
	SyncOfficial int    `json:"sync_official"`
}

// GetAliasRouteMeta returns the metadata of alias. A missing models row reads as
// an enabled alias with empty metadata: the alias exists as soon as its profile
// does, and the plaza default is enabled.
func GetAliasRouteMeta(alias string) (*AliasRouteMeta, error) {
	alias = strings.TrimSpace(alias)
	if alias == "" {
		return nil, errors.New("alias is required")
	}
	meta := AliasRouteMeta{Alias: alias, Status: 1, SyncOfficial: 1, NameRule: NameRuleExact}
	var model Model
	err := dbx.DB.Where("model_name = ?", alias).Take(&model).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &meta, nil
	}
	if err != nil {
		return nil, err
	}
	meta.Description, meta.Icon, meta.Tags = model.Description, model.Icon, model.Tags
	meta.VendorID, meta.Endpoints, meta.Status = model.VendorID, model.Endpoints, model.Status
	meta.NameRule, meta.SyncOfficial = model.NameRule, model.SyncOfficial
	return &meta, nil
}

// SaveAliasRouteMeta upserts the models row that carries alias metadata. A new
// row is created with an exact name rule so the alias resolves as a model name;
// an existing row keeps its creation time and only the editable fields change.
func SaveAliasRouteMeta(input AliasRouteMetaInput) error {
	alias := strings.TrimSpace(input.Alias)
	if alias == "" {
		return errors.New("alias is required")
	}
	_, err := MutateGatewayRouting(func(tx *gorm.DB) error {
		var model Model
		err := tx.Where("model_name = ?", alias).Take(&model).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			model = Model{
				ModelName: alias, Description: input.Description, Icon: input.Icon,
				Tags: input.Tags, VendorID: input.VendorID, Endpoints: input.Endpoints,
				Status: input.Status, SyncOfficial: input.SyncOfficial,
				NameRule: input.NameRule,
			}
			return model.insertWithTx(tx)
		}
		if err != nil {
			return err
		}
		model.Description, model.Icon, model.Tags = input.Description, input.Icon, input.Tags
		model.VendorID, model.Endpoints, model.Status = input.VendorID, input.Endpoints, input.Status
		model.NameRule, model.SyncOfficial = input.NameRule, input.SyncOfficial
		return model.updateWithTx(tx)
	})
	if err != nil {
		return err
	}
	RefreshPricing()
	return nil
}

// AliasRouteCreateInput creates an alias shell: visibility plus the all layer a
// route tree needs. Members are added through SaveAliasRouteConfig or by the
// channel sync.
type AliasRouteCreateInput struct {
	Alias         string   `json:"alias"`
	VisibleGroups []string `json:"visible_groups"`
	Status        *int     `json:"status,omitempty"`
}

// CreateAliasRoute provisions an alias from the admin UI. It replaces the
// profile's visibility (this is the create/edit entry point) and never touches
// an existing layer tree, so re-creating an alias cannot delete its members.
func CreateAliasRoute(input AliasRouteCreateInput) error {
	alias := strings.TrimSpace(input.Alias)
	if alias == "" {
		return errors.New("alias is required")
	}
	groups := unionAliasGroups(input.VisibleGroups)
	if unknown := unknownVisibleGroups(groups); len(unknown) > 0 {
		return fmt.Errorf("unknown visible groups: %s", strings.Join(unknown, ","))
	}
	if input.Status != nil && *input.Status != 0 &&
		*input.Status != AliasStatusEnabled && *input.Status != AliasStatusDisabled {
		return fmt.Errorf("invalid alias status %d", *input.Status)
	}
	_, err := MutateGatewayRouting(func(tx *gorm.DB) error {
		// Re-posting an existing alias is an additive edit: an omitted status
		// keeps the stored switch instead of silently re-enabling a disabled
		// alias.
		var existing ModelAliasProfile
		found := true
		if err := dbx.LockForUpdate(tx).Where("alias = ?", alias).Take(&existing).Error; err != nil {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			found = false
		}
		status := AliasStatusEnabled
		if found && existing.Status != 0 {
			status = existing.Status
		}
		if input.Status != nil && *input.Status != 0 {
			status = *input.Status
		}
		profile := ModelAliasProfile{
			Alias: alias, VisibleGroups: strings.Join(groups, ","), Status: status, UpdatedAt: common.GetTimestamp(),
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "alias"}},
			DoUpdates: clause.AssignmentColumns([]string{"visible_groups", "status", "updated_at"}),
		}).Create(&profile).Error; err != nil {
			return err
		}
		if _, err := ensureAliasAllLayerWithTx(tx, alias); err != nil {
			return err
		}
		return rebuildAliasAbilitiesForAliasWithTx(tx, alias)
	})
	if err != nil {
		return err
	}
	InitChannelCache()
	return nil
}
