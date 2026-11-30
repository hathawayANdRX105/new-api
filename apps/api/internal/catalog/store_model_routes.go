package channel

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/internal/catalog/routestats"
	"github.com/QuantumNous/new-api/internal/common"
	"github.com/QuantumNous/new-api/internal/common/dbx"
	"github.com/samber/lo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// defaultRouteStaticWeight is the weight a freshly expanded route unit starts at.
// The legacy channel weight migration keys off it: a row still sitting at this
// value has never been tuned in the route unit UI, so the channel default was the
// only place that channel's intent was recorded.
const defaultRouteStaticWeight = 100

// DefaultRouteStaticWeight is the seed weight for route units that inherit
// the channel default. Exported for the admin API.
const DefaultRouteStaticWeight = defaultRouteStaticWeight

// ChannelModelRoute represents a static weight row for a route unit under a public model alias.
//
// The row is deliberately NOT scoped by user group. A group only decides which
// aliases a user may reach; it is an eligibility dimension, not a scheduling one.
// Scheduling compares the route units inside one alias, so one (alias, channel,
// key_index, upstream_model) tuple carries exactly one weight and one set of EWMA
// statistics regardless of how many groups can see it. Group eligibility is
// enforced at selection time from the channel's own group list.
type ChannelModelRoute struct {
	Id               int    `json:"id" gorm:"primaryKey;autoIncrement"`
	PublicModelAlias string `json:"public_model_alias" gorm:"type:varchar(255);uniqueIndex:idx_route_unit,priority:1"`
	ChannelId        int    `json:"channel_id" gorm:"uniqueIndex:idx_route_unit,priority:2;index:idx_route_channel"`
	KeyIndex         int    `json:"key_index" gorm:"uniqueIndex:idx_route_unit,priority:3"`
	UpstreamModel    string `json:"upstream_model" gorm:"type:varchar(255);uniqueIndex:idx_route_unit,priority:4"`
	StaticWeight     int    `json:"static_weight"`
	Enabled          bool   `json:"enabled"`
}

// ModelAliasDispatchPolicy controls how a public model alias resolves a channel
// (weighted pool vs context-range routing). Phase 1 only seeds weighted_pool.
type ModelAliasDispatchPolicy struct {
	Alias         string    `json:"alias" gorm:"primaryKey;type:varchar(255)"`
	Mode          string    `json:"mode" gorm:"type:varchar(64);not null;default:weighted_pool"`
	FallbackAlias *string   `json:"fallback_alias" gorm:"type:varchar(255)"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// ModelAliasContextRoute is a single context-window-based route override under
// an alias. Phase 1 only introduces the table; selection is unchanged.
type ModelAliasContextRoute struct {
	Id            int    `json:"id" gorm:"primaryKey;autoIncrement"`
	Alias         string `json:"alias" gorm:"type:varchar(255);index:idx_context_route_alias"`
	ContextMin    int    `json:"context_min"`
	ContextMax    int    `json:"context_max"`
	ChannelId     int    `json:"channel_id" gorm:"index:idx_context_route_channel"`
	KeyIndex      int    `json:"key_index"`
	UpstreamModel string `json:"upstream_model" gorm:"type:varchar(255)"`
	StaticWeight  int    `json:"static_weight"`
	Enabled       bool   `json:"enabled"`
	SortOrder     int    `json:"sort_order"`
}

// routeUnitKey is the identity of a route unit: the composite unique key of
// ChannelModelRoute. It is the diff key for reconciliation and the dedupe key for
// expansion.
type routeUnitKey struct {
	PublicModelAlias string
	ChannelId        int
	KeyIndex         int
	UpstreamModel    string
}

func routeUnitKeyOf(r ChannelModelRoute) routeUnitKey {
	return routeUnitKey{
		PublicModelAlias: r.PublicModelAlias,
		ChannelId:        r.ChannelId,
		KeyIndex:         r.KeyIndex,
		UpstreamModel:    r.UpstreamModel,
	}
}

// expandChannelModelRoutes expands a channel into its route unit rows. It is
// DB-free: the overrides map carries the model-level weights, so route
// reconciliation can read them through its own transaction handle instead of
// opening a second connection.
func expandChannelModelRoutes(channel *Channel, overrides map[string]int) []ChannelModelRoute {
	if channel == nil {
		return nil
	}
	models := channel.GetModels()
	// A channel with no models serves nobody, so it gets no route units. The
	// group list is not a route dimension: aliases own visibility now, so a
	// channel with an empty group list still produces route rows and the alias
	// that carries it decides who may reach them.
	if len(models) == 0 {
		return nil
	}

	// Parse model mapping: origin -> upstream
	var mapping map[string]string
	mappingStr := channel.GetModelMapping()
	if mappingStr != "" {
		if err := common.UnmarshalJsonStr(mappingStr, &mapping); err != nil {
			common.SysError(fmt.Sprintf("failed to unmarshal model_mapping: channel_id=%d, error=%v", channel.Id, err))
			mapping = nil
		}
	}

	// Determine key indices
	var keyIndices []int
	if channel.ChannelInfo.IsMultiKey {
		keys := channel.GetKeys()
		if len(keys) == 0 {
			return nil
		}
		keyIndices = make([]int, len(keys))
		for i := range keys {
			keyIndices[i] = i
		}
	} else {
		keyIndices = []int{0}
	}

	// A duplicated entry in channels.models (e.g. "gpt-4,gpt-4", which the channel
	// API accepts) would otherwise emit byte-identical rows and fail the unique
	// index on insert, rolling back the whole channel edit. The abilities path
	// dedupes the same way.
	seen := make(map[routeUnitKey]struct{})
	routes := make([]ChannelModelRoute, 0, len(models)*len(keyIndices))
	// Channel weight is the default for every route unit; a model-level override
	// wins where one exists. An explicit 0 is a real weight (lowest share), so
	// only a nil channel weight falls back to the seed default.
	defaultWeight := defaultRouteStaticWeight
	if channel.Weight != nil {
		defaultWeight = *channel.Weight
	}
	for _, model := range models {
		model = strings.TrimSpace(model)
		if model == "" {
			continue
		}
		routeWeight := defaultWeight
		if w, ok := overrides[model]; ok {
			routeWeight = w
		}
		upstream := model
		if mapping != nil {
			if v, ok := mapping[model]; ok && v != "" {
				upstream = v
			}
		}
		for _, keyIndex := range keyIndices {
			key := routeUnitKey{
				PublicModelAlias: model,
				ChannelId:        channel.Id,
				KeyIndex:         keyIndex,
				UpstreamModel:    upstream,
			}
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			routes = append(routes, ChannelModelRoute{
				PublicModelAlias: model,
				ChannelId:        channel.Id,
				KeyIndex:         keyIndex,
				UpstreamModel:    upstream,
				StaticWeight:     routeWeight,
				Enabled:          true,
			})
		}
	}
	return routes
}

// modelRoutingWeightOverrides loads a channel's per-model weight overrides as
// model -> weight. It takes the caller's DB handle so route reconciliation can
// read inside its own transaction instead of opening a second connection.
func modelRoutingWeightOverrides(db *gorm.DB, channelID int) map[string]int {
	overrides := make(map[string]int)
	if db == nil {
		return overrides
	}
	var rows []ChannelModelRouting
	if err := db.Where("channel_id = ? AND weight IS NOT NULL", channelID).Find(&rows).Error; err != nil {
		common.SysError("failed to load model routing overrides: " + err.Error())
		return overrides
	}
	for _, row := range rows {
		if row.Weight != nil {
			overrides[row.Model] = *row.Weight
		}
	}
	return overrides
}

// syncChannelWeightToRoutes projects a channel-default weight change onto the
// route units that were still inheriting it. A row whose static_weight no longer
// equals the previous inherited value was tuned individually, and a model with an
// explicit weight override is authoritative on its own, so both are left alone.
func syncChannelWeightToRoutes(tx *gorm.DB, channelID int, previous, current *int) error {
	oldWeight := defaultRouteStaticWeight
	if previous != nil {
		oldWeight = *previous
	}
	newWeight := defaultRouteStaticWeight
	if current != nil {
		newWeight = *current
	}
	if oldWeight == newWeight {
		return nil
	}
	var overridden []string
	var rows []ChannelModelRouting
	if err := tx.Where("channel_id = ? AND weight IS NOT NULL", channelID).Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		overridden = append(overridden, row.Model)
	}
	query := tx.Model(&ChannelModelRoute{}).
		Where("channel_id = ? AND static_weight = ?", channelID, oldWeight)
	if len(overridden) > 0 {
		query = query.Where("public_model_alias NOT IN ?", overridden)
	}
	return query.Update("static_weight", newWeight).Error
}

// SyncChannelModelRoutesWithTx synchronizes the route rows for a single channel inside a transaction.
// If the channel does not exist, all rows for that channelID are removed and nil is returned.
func SyncChannelModelRoutesWithTx(tx *gorm.DB, channelID int) error {
	if tx == nil {
		return gorm.ErrInvalidTransaction
	}

	var channel Channel
	err := tx.First(&channel, channelID).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if err := tx.Where("channel_id = ?", channelID).Delete(&ChannelModelRoute{}).Error; err != nil {
				return err
			}
			return RebuildAliasAbilitiesForChannel(tx, channelID)
		}
		return err
	}

	expected := expandChannelModelRoutes(&channel, modelRoutingWeightOverrides(tx, channel.Id))
	if len(expected) == 0 {
		// The channel serves no model now, so every alias member and unit-health
		// row pointing at it is unreachable. Resolve the aliases before deleting
		// the members: afterwards the rebuild can no longer find them from here.
		aliases, err := aliasNamesForChannelWithTx(tx, channelID)
		if err != nil {
			return err
		}
		if err := tx.Where("channel_id = ?", channelID).Delete(&ChannelModelRoute{}).Error; err != nil {
			return err
		}
		if tx.Migrator().HasTable(&ModelAliasRouteMember{}) {
			if err := deleteAliasRouteMembersByChannelIDsWithTx(tx, []int{channelID}); err != nil {
				return err
			}
		}
		for _, alias := range aliases {
			if err := rebuildAliasAbilitiesForAliasWithTx(tx, alias); err != nil {
				return err
			}
		}
		if err := deleteUnitHealthNotInModelsWithTx(tx, channelID, nil); err != nil {
			return err
		}
		pressureRecomputeTotals(tx)
		return nil
	}

	// Fetch existing rows for this channel
	var existing []ChannelModelRoute
	if err := tx.Where("channel_id = ?", channelID).Find(&existing).Error; err != nil {
		return err
	}

	existingSet := make(map[routeUnitKey]struct{}, len(existing))
	for _, r := range existing {
		existingSet[routeUnitKeyOf(r)] = struct{}{}
	}

	// Build expected set and collect missing. Route expansion already
	// deduped, so expectedSet doubles as the guard against inserting a row twice.
	expectedSet := make(map[routeUnitKey]struct{}, len(expected))
	missing := make([]ChannelModelRoute, 0, len(expected))
	for _, r := range expected {
		key := routeUnitKeyOf(r)
		if _, dup := expectedSet[key]; dup {
			continue
		}
		expectedSet[key] = struct{}{}
		if _, ok := existingSet[key]; !ok {
			missing = append(missing, r)
		}
	}

	// A removed route unit leaves its alias member behind: the member is what
	// the selector reads, so a model dropped from the channel (or renamed by
	// model_mapping) would keep serving through the stale row. Capture the
	// removed keys before the delete below so the matching members go with them.
	removedKeys := make([]routeUnitKey, 0, len(existing))
	removedAliases := make(map[string]struct{})
	removedSeen := make(map[routeUnitKey]struct{}, len(existing))
	for _, r := range existing {
		key := routeUnitKeyOf(r)
		if _, ok := expectedSet[key]; ok {
			continue
		}
		if key.PublicModelAlias != "" {
			removedAliases[key.PublicModelAlias] = struct{}{}
		}
		if _, seen := removedSeen[key]; seen {
			continue
		}
		removedSeen[key] = struct{}{}
		removedKeys = append(removedKeys, key)
	}

	// Delete stale rows (in existing but not in expected) — batch by primary key.
	// A pre-existing duplicate (from the group-scoped schema, collapsed by the
	// migration) also lands here: the second row's key is already accounted for,
	// so keeping the first and dropping the rest converges on one row per unit.
	staleIDs := make([]int, 0, len(existing))
	keptKeys := make(map[routeUnitKey]struct{}, len(existing))
	for _, r := range existing {
		key := routeUnitKeyOf(r)
		if _, ok := expectedSet[key]; !ok {
			staleIDs = append(staleIDs, r.Id)
			continue
		}
		if _, dup := keptKeys[key]; dup {
			staleIDs = append(staleIDs, r.Id)
			continue
		}
		keptKeys[key] = struct{}{}
	}
	if len(staleIDs) > 0 {
		if err := tx.Where("id IN ?", staleIDs).Delete(&ChannelModelRoute{}).Error; err != nil {
			return err
		}
	}
	if len(removedKeys) > 0 && tx.Migrator().HasTable(&ModelAliasRouteMember{}) {
		if err := deleteAliasRouteMembersForRemovedKeysWithTx(tx, removedKeys); err != nil {
			return err
		}
	}

	// Insert missing rows. MutateGatewayRouting serializes all route mutations in a single
	// transaction, so the missing set is computed inside the same tx and conflicts cannot occur.
	if len(missing) > 0 {
		for _, chunk := range lo.Chunk(missing, 50) {
			if err := tx.Create(&chunk).Error; err != nil {
				return err
			}
		}
	}
	// A channel edit can add models, and every channel model must be routable
	// through an alias without an administrator opening the alias tree first.
	// The rows are provisioned before the rebuild so the aliases they create are
	// part of the same re-derivation, and the rebuild below covers them because
	// it resolves the aliases from the members this channel just gained.
	if _, err := ensureAliasRoutesForChannelRows(tx, channelID); err != nil {
		return err
	}
	// Alias ability rows encode the alias's visible groups, the member flags,
	// the channel status and the durable per-model disable table, so every one
	// of those edits must refresh them here: all channel mutations funnel
	// through this sync. Rebuilding before the derive below matters — the derive
	// compares route rows against the ability table, so it must read rows that
	// already reflect the edit.
	if err := RebuildAliasAbilitiesForChannel(tx, channelID); err != nil {
		return err
	}
	// RebuildAliasAbilitiesForChannel resolves the aliases from the members the
	// channel still has; an alias whose last member on this channel was just
	// removed is absent from that set, so replay it explicitly to drop the
	// channel's stale ability rows.
	for alias := range removedAliases {
		if err := rebuildAliasAbilitiesForAliasWithTx(tx, alias); err != nil {
			return err
		}
	}
	// Route candidacy must agree with the ability table: a model disabled at
	// ability level (e.g. DisableChannelModel after repeated cooldowns) must not
	// keep serving through a route row that still says enabled. Deriving here
	// covers every sync caller — channel save, tag edit, upstream model sync,
	// status flips — without each having to remember the rule.
	if err := deriveRouteEnabledFromAbilities(tx, channelID); err != nil {
		return err
	}
	// Channel edits can drop models, and the old UpdateAbilities path pruned the
	// unit-health rows of models a channel no longer serves. Abilities are no
	// longer rebuilt there, so the sync path owns that cleanup. It runs after
	// route reconciliation so the models that survived keep their state.
	if len(staleIDs) > 0 || len(missing) > 0 {
		if err := deleteUnitHealthNotInModelsWithTx(tx, channelID, channel.GetModels()); err != nil {
			return err
		}
		pressureRecomputeTotals(tx)
	}
	return nil
}

// SyncChannelModelRoutes re-expands one channel's route units inside the shared
// gateway-routing transaction, preserving existing per-unit weights for rows
// that already exist.
func SyncChannelModelRoutes(channelID int) error {
	_, err := MutateGatewayRouting(func(tx *gorm.DB) error {
		return SyncChannelModelRoutesWithTx(tx, channelID)
	})
	return err
}

// deriveRouteEnabledFromAbilities sets channel_model_routes.enabled to match
// the ability rows of the same (channel, model) pair, across all groups: any
// enabled ability row makes the model routable, an all-disabled model stops
// serving, and an alias with no ability row at all stops serving too — it has
// no source that could sell it. A channel with NO ability rows whatsoever is
// the startup route seed on a database whose abilities have not been rebuilt
// yet: there is nothing to derive from, so the seeded rows stand.
//
// Ability rows keep the raw model spelling from the channel's comma-separated
// list while route rows carry the trimmed alias (see expandChannelModelRoutes),
// so the model names are trimmed here before they are compared.
func deriveRouteEnabledFromAbilities(tx *gorm.DB, channelID int) error {
	var rows []Ability
	if err := tx.Where("channel_id = ?", channelID).Find(&rows).Error; err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	modelEnabled := make(map[string]bool, len(rows))
	for _, row := range rows {
		model := strings.TrimSpace(row.Model)
		if row.Enabled {
			modelEnabled[model] = true
		} else if _, seen := modelEnabled[model]; !seen {
			modelEnabled[model] = false
		}
	}
	// Two statements instead of one per model: the alias sets are disjoint, so a
	// channel carrying a hundred models still costs a constant number of writes.
	enabledModels := make([]string, 0, len(modelEnabled))
	for model, enabled := range modelEnabled {
		if enabled {
			enabledModels = append(enabledModels, model)
		}
	}
	if len(enabledModels) == 0 {
		// Nothing on this channel may serve: no enabled ability row exists.
		return tx.Model(&ChannelModelRoute{}).
			Where("channel_id = ?", channelID).
			Update("enabled", false).Error
	}
	if err := tx.Model(&ChannelModelRoute{}).
		Where("channel_id = ? AND public_model_alias IN ?", channelID, enabledModels).
		Update("enabled", true).Error; err != nil {
		return err
	}
	// Everything else on this channel — models whose abilities are all disabled
	// plus aliases with no ability row left behind by an ability-only rebuild —
	// must stop serving.
	return tx.Model(&ChannelModelRoute{}).
		Where("channel_id = ? AND public_model_alias NOT IN ?", channelID, enabledModels).
		Update("enabled", false).Error
}

// DeleteChannelModelRoutesByChannelIDsWithTx deletes all route rows for the given channel IDs in a transaction.
func DeleteChannelModelRoutesByChannelIDsWithTx(tx *gorm.DB, ids []int) error {
	if len(ids) == 0 {
		return nil
	}
	if tx == nil {
		return gorm.ErrInvalidTransaction
	}
	return tx.Where("channel_id IN ?", ids).Delete(&ChannelModelRoute{}).Error
}

// SeedChannelModelRoutes seeds route rows for all existing channels.
// Used at startup to migrate existing channel/ability data into route units.
// Runs atomically inside a transaction so a mid-seed failure rolls back fully
// and the next startup reseeds cleanly.
func SeedChannelModelRoutes() error {
	return dbx.DB.Transaction(func(tx *gorm.DB) error {
		var channels []Channel
		if err := tx.Find(&channels).Error; err != nil {
			return err
		}
		for _, ch := range channels {
			if err := SyncChannelModelRoutesWithTx(tx, ch.Id); err != nil {
				return err
			}
		}
		return nil
	})
}

// SeedModelAliasDispatchPolicies seeds a weighted_pool dispatch policy for every
// public model alias that already has route rows. Idempotent: existing rows are
// preserved untouched (mode is not overwritten).
func SeedModelAliasDispatchPolicies() error {
	return dbx.DB.Transaction(func(tx *gorm.DB) error {
		if !tx.Migrator().HasTable(&ModelAliasDispatchPolicy{}) {
			return nil
		}
		if !tx.Migrator().HasTable(&ChannelModelRoute{}) {
			return nil
		}
		var aliases []string
		if err := tx.Model(&ChannelModelRoute{}).Distinct("public_model_alias").Pluck("public_model_alias", &aliases).Error; err != nil {
			return err
		}
		// One bulk insert for the aliases missing a policy row; rows that already
		// exist keep their operator-tuned mode. ON CONFLICT DO NOTHING keeps the
		// pass idempotent without a per-alias round trip.
		var missing []ModelAliasDispatchPolicy
		for _, alias := range aliases {
			if alias == "" {
				continue
			}
			missing = append(missing, ModelAliasDispatchPolicy{
				Alias:     alias,
				Mode:      "weighted_pool",
				UpdatedAt: time.Now(),
			})
		}
		if len(missing) == 0 {
			return nil
		}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&missing).Error
	})
}

// channelpkgDefaultWeight resolves a channel's default weight for its models.
func channelpkgDefaultWeight(ch *Channel) int {
	if ch.Weight != nil {
		return *ch.Weight
	}
	return defaultRouteStaticWeight
}

// RouteUnitView is a flattened view of a route unit joined with channel info.
type RouteUnitView struct {
	Id               int     `json:"id"`
	PublicModelAlias string  `json:"public_model_alias"`
	ChannelId        int     `json:"channel_id"`
	ChannelName      string  `json:"channel_name"`
	ChannelStatus    int     `json:"channel_status"`
	BaseURL          string  `json:"base_url"`
	KeyIndex         int     `json:"key_index"`
	UpstreamModel    string  `json:"upstream_model"`
	StaticWeight     int     `json:"static_weight"`
	Enabled          bool    `json:"enabled"`
	ExpectedShare    float64 `json:"expected_share"`
	HealthScore      float64 `json:"health_score"`
	// ChannelPriority is the serving channel's scheduling tier: higher tiers
	// are tried first, and the static weight splits traffic inside a tier.
	ChannelPriority int64 `json:"channel_priority"`
	// ChannelWeight is the channel-level default weight for its models.
	ChannelWeight int `json:"channel_weight"`
	// ModelPriority is the effective scheduling tier for this route's model:
	// the channel default unless a (channel, model) override exists.
	ModelPriority    int64 `json:"model_priority"`
	PriorityOverride bool  `json:"priority_override"`

	// Runtime EWMA observation, read straight from the in-memory store. These are
	// read-only diagnostics: they make it possible to confirm that the route unit
	// that served a request is the one whose stats moved.
	EwmaQuality float64 `json:"ewma_quality"`
	SuccessEwma float64 `json:"success_ewma"`
	TtftEwmaMs  float64 `json:"ttft_ewma_ms"`
	TpsEwma     float64 `json:"tps_ewma"`
	SampleCount int     `json:"sample_count"`

	// W5.1: six-factor score breakdown for operator verification.
	// final_score ≈ base_weight * ewma_quality * health_multiplier * share_correction
	// expected_share is static-weight ratio (operator's configured intent).
	// RouteScore.ExpectedShare (not exposed here) is base-score share (correction's target).
	BaseWeight         float64 `json:"base_weight"`         // routingBaseWeight(static_weight) as float
	HealthMultiplier   float64 `json:"health_multiplier"`   // state machine multiplier (same as health_score, renamed for clarity)
	ShareCorrection    float64 `json:"share_correction"`    // clamped share-deficit multiplier
	ActualShare        float64 `json:"actual_share"`        // recent measured share (selections/opportunities)
	FinalScore         float64 `json:"final_score"`         // product of all four factors
	ShareOpportunities int     `json:"share_opportunities"` // sample size behind actual_share
	ShareSelections    int     `json:"share_selections"`    // selections within the window
}

// RouteUnitAliasSummary aggregates route units by public model alias.
type RouteUnitAliasSummary struct {
	Alias       string `json:"alias"`
	RouteCount  int    `json:"route_count"`
	TotalWeight int    `json:"total_weight"`
}

// GetRouteUnitViewsByAlias returns all route units for a given public model alias,
// joined with channel information. ExpectedShare is the static-weight ratio
// within the route's own group (F1: selection draws from a single (group, alias)
// pool, so the denominator must be per-group, not across all groups).
func GetRouteUnitViewsByAlias(alias string) ([]RouteUnitView, error) {
	if alias == "" {
		return nil, errors.New("alias is required")
	}
	var routes []ChannelModelRoute
	if err := dbx.DB.Where("public_model_alias = ?", alias).Find(&routes).Error; err != nil {
		return nil, err
	}
	if len(routes) == 0 {
		return []RouteUnitView{}, nil
	}
	// Collect channel IDs
	channelIDs := make([]int, 0, len(routes))
	for _, r := range routes {
		channelIDs = append(channelIDs, r.ChannelId)
	}
	// Fetch channel info
	var channels []Channel
	if err := dbx.DB.Where("id IN ?", channelIDs).Find(&channels).Error; err != nil {
		return nil, err
	}
	channelMap := make(map[int]Channel, len(channels))
	// Model-level priority overrides, keyed by channel + configured model.
	modelOverrides := make(map[modelPriorityKey]int64)
	var overrideRows []ChannelModelRouting
	if err := dbx.DB.Where("channel_id IN ? AND priority IS NOT NULL", channelIDs).Find(&overrideRows).Error; err == nil {
		for _, row := range overrideRows {
			if row.Priority != nil {
				modelOverrides[modelPriorityKey{channelId: row.ChannelId, model: row.Model}] = *row.Priority
			}
		}
	}
	for _, ch := range channels {
		channelMap[ch.Id] = ch
	}
	// One alias is one pool, so the expected-share denominator is the total static
	// weight of the alias. There is no per-group split to reconcile any more.
	totalWeight := 0
	for _, r := range routes {
		totalWeight += r.StaticWeight
	}
	// Build views
	views := make([]RouteUnitView, 0, len(routes))
	for _, r := range routes {
		ch, ok := channelMap[r.ChannelId]
		var baseURL string
		if ok && ch.BaseURL != nil {
			baseURL = *ch.BaseURL
		}
		share := 0.0
		if totalWeight > 0 {
			share = float64(r.StaticWeight) / float64(totalWeight)
			// Round to 4 decimal places (preserving existing behaviour)
			share = float64(int64(share*10000+0.5)) / 10000
		}
		view := RouteUnitView{
			Id:               r.Id,
			PublicModelAlias: r.PublicModelAlias,
			ChannelId:        r.ChannelId,
			ChannelName:      ch.Name,
			ChannelStatus:    ch.Status,
			BaseURL:          baseURL,
			KeyIndex:         r.KeyIndex,
			UpstreamModel:    r.UpstreamModel,
			StaticWeight:     r.StaticWeight,
			Enabled:          r.Enabled,
			ExpectedShare:    share,
			HealthScore:      UnitHealthScore(RouteKey{ChannelId: r.ChannelId, KeyIndex: r.KeyIndex, Model: r.PublicModelAlias}, ChannelHealthNow()),
			EwmaQuality:      1.0,
		}
		if ok {
			view.ChannelPriority = ch.GetPriority()
			view.ChannelWeight = channelpkgDefaultWeight(&ch)
		}
		if p, overridden := lookupRoutePriority(modelOverrides, r.ChannelId, r.PublicModelAlias, r.UpstreamModel); overridden {
			view.ModelPriority = p
			view.PriorityOverride = true
		} else {
			view.ModelPriority = view.ChannelPriority
		}
		// GetHandle deliberately does not create state: listing route units must
		// not materialise entries for routes that have never served a request.
		if h := routestats.GetHandle(routestats.RouteKey{
			PublicModelAlias: r.PublicModelAlias,
			ChannelID:        r.ChannelId,
			KeyIndex:         r.KeyIndex,
			UpstreamModel:    r.UpstreamModel,
		}); h != nil {
			snap := h.Snapshot()
			view.EwmaQuality = h.Quality().Quality
			view.SuccessEwma = snap.SuccessRate
			view.TtftEwmaMs = snap.TTFTMs
			view.TpsEwma = snap.TPS
			view.SampleCount = snap.SampleCount
		}
		views = append(views, view)
	}
	// W5.1: populate the six-factor score breakdown via scoreCandidates.
	// scoreCandidates calls routestats.Corrections which is a pure read (it takes
	// the pool window's lock but never calls RecordSelection), so this read path
	// cannot move any counter. One alias is one pool, so every view of this alias
	// belongs to the same pool and RouteIDs are unique within it.
	poolToViews := make(map[routestats.PoolKey][]*RouteUnitView)
	for i := range views {
		v := &views[i]
		v.BaseWeight = float64(routingBaseWeight(v.StaticWeight))
		v.HealthMultiplier = v.HealthScore
		v.ShareCorrection = 1.0
		v.FinalScore = v.BaseWeight * v.EwmaQuality * v.HealthMultiplier
		pool := routestats.PoolKey{PublicModelAlias: v.PublicModelAlias}
		poolToViews[pool] = append(poolToViews[pool], v)
	}
	for pool, poolViews := range poolToViews {
		candidates := make([]routeCandidate, 0, len(poolViews))
		byRouteID := make(map[routestats.RouteID]*RouteUnitView, len(poolViews))
		for _, v := range poolViews {
			candidates = append(candidates, routeCandidate{
				channelId:     v.ChannelId,
				keyIndex:      v.KeyIndex,
				upstreamModel: v.UpstreamModel,
				staticWeight:  v.StaticWeight,
				priority:      v.ModelPriority,
			})
			byRouteID[routestats.RouteID{
				ChannelID:     v.ChannelId,
				KeyIndex:      v.KeyIndex,
				UpstreamModel: v.UpstreamModel,
			}] = v
		}
		scores, _ := scoreCandidates(pool, candidates, alias)
		for id, s := range scores {
			v, ok := byRouteID[id]
			if !ok {
				continue
			}
			v.BaseWeight = s.BaseWeight
			v.EwmaQuality = s.Quality
			v.HealthMultiplier = s.Health
			v.ShareCorrection = s.Correction
			v.ActualShare = s.ActualShare
			v.FinalScore = s.Final
			v.ShareOpportunities = s.Opportunities
			v.ShareSelections = s.Selections
		}
	}
	return views, nil
}

// ListRouteUnitAliases returns all distinct public model aliases with their
// route count and total static weight.
func ListRouteUnitAliases() ([]RouteUnitAliasSummary, error) {
	type agg struct {
		Alias       string
		RouteCount  int
		TotalWeight int
	}
	var results []agg
	if err := dbx.DB.Model(&ChannelModelRoute{}).
		Select("public_model_alias as alias, count(*) as route_count, coalesce(sum(static_weight),0) as total_weight").
		Group("public_model_alias").
		Scan(&results).Error; err != nil {
		return nil, err
	}
	summaries := make([]RouteUnitAliasSummary, 0, len(results))
	for _, r := range results {
		summaries = append(summaries, RouteUnitAliasSummary{
			Alias:       r.Alias,
			RouteCount:  r.RouteCount,
			TotalWeight: r.TotalWeight,
		})
	}
	return summaries, nil
}

// GetModelAliasDispatchPolicy loads the dispatch policy row for alias.
// Returns gorm.ErrRecordNotFound when no policy exists for the alias.
func GetModelAliasDispatchPolicy(alias string) (*ModelAliasDispatchPolicy, error) {
	if alias == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var policy ModelAliasDispatchPolicy
	if err := dbx.DB.Where("alias = ?", alias).First(&policy).Error; err != nil {
		return nil, err
	}
	return &policy, nil
}

// ListModelAliasContextRoutes returns all context-window routes configured under alias.
func ListModelAliasContextRoutes(alias string) ([]ModelAliasContextRoute, error) {
	var routes []ModelAliasContextRoute
	if err := dbx.DB.Where("alias = ?", alias).Order("sort_order ASC, id ASC").Find(&routes).Error; err != nil {
		return nil, err
	}
	return routes, nil
}

// UpsertModelAliasDispatchPolicy creates or updates the dispatch policy row for alias.
func UpsertModelAliasDispatchPolicy(alias string, mode string, fallbackAlias *string) error {
	return dbx.DB.Transaction(func(tx *gorm.DB) error {
		return upsertModelAliasDispatchPolicyWithTx(tx, alias, mode, fallbackAlias)
	})
}

// SaveModelAliasDispatch atomically persists the policy and (for context_range)
// the interval rows in one transaction: either both land or neither does, so a
// failed save can never leave an alias in context_range mode with zero routes.
func SaveModelAliasDispatch(alias string, mode string, fallbackAlias *string, routes []ModelAliasContextRoute) error {
	if alias == "" {
		return errors.New("alias is required")
	}
	switch mode {
	case "weighted_pool", "context_range", "delegate":
	default:
		return errors.New("mode must be weighted_pool, context_range or delegate")
	}
	return dbx.DB.Transaction(func(tx *gorm.DB) error {
		if err := upsertModelAliasDispatchPolicyWithTx(tx, alias, mode, fallbackAlias); err != nil {
			return err
		}
		if err := tx.Where("alias = ?", alias).Delete(&ModelAliasContextRoute{}).Error; err != nil {
			return err
		}
		if len(routes) == 0 {
			return nil
		}
		prepared := make([]ModelAliasContextRoute, len(routes))
		copy(prepared, routes)
		for i := range prepared {
			prepared[i].Alias = alias
			prepared[i].Id = 0
		}
		return tx.Create(&prepared).Error
	})
}

// upsertModelAliasDispatchPolicyWithTx is the transaction-scoped variant of
// UpsertModelAliasDispatchPolicy, shared by the standalone and combined saves.
func upsertModelAliasDispatchPolicyWithTx(tx *gorm.DB, alias string, mode string, fallbackAlias *string) error {
	now := time.Now()
	var existing ModelAliasDispatchPolicy
	err := dbx.LockForUpdate(tx.Where("alias = ?", alias)).First(&existing).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return tx.Create(&ModelAliasDispatchPolicy{
			Alias:         alias,
			Mode:          mode,
			FallbackAlias: fallbackAlias,
			UpdatedAt:     now,
		}).Error
	}
	return tx.Model(&ModelAliasDispatchPolicy{}).
		Where("alias = ?", alias).
		Updates(map[string]any{
			"mode":           mode,
			"fallback_alias": fallbackAlias,
			"updated_at":     now,
		}).Error
}

// ReplaceModelAliasContextRoutes atomically replaces all context-window routes for alias.
func ReplaceModelAliasContextRoutes(alias string, routes []ModelAliasContextRoute) error {
	if alias == "" {
		return errors.New("alias is required")
	}
	return dbx.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("alias = ?", alias).Delete(&ModelAliasContextRoute{}).Error; err != nil {
			return err
		}
		if len(routes) == 0 {
			return nil
		}
		prepared := make([]ModelAliasContextRoute, len(routes))
		copy(prepared, routes)
		for i := range prepared {
			prepared[i].Alias = alias
			prepared[i].Id = 0
		}
		return tx.Create(&prepared).Error
	})
}

// weight and enabled are optional (nil = no change). Returns gorm.ErrRecordNotFound if row does not exist.
func UpdateRouteUnitConfig(id int, weight *int, enabled *bool) error {
	if weight == nil && enabled == nil {
		return errors.New("no fields to update")
	}
	updates := make(map[string]any)
	if weight != nil {
		if *weight < 0 || *weight > maxRouteWeight {
			return fmt.Errorf("static_weight must be between 0 and %d", maxRouteWeight)
		}
		updates["static_weight"] = *weight
	}
	if enabled != nil {
		updates["enabled"] = *enabled
	}
	result := dbx.DB.Model(&ChannelModelRoute{}).Where("id = ?", id).Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	// Selection reads the in-memory route index, and only InitChannelCache
	// rebuilds it. Without this the endpoint returns 200 while traffic keeps
	// following the old weight — and a route disabled here keeps serving until
	// the next SyncChannelCache tick. Every sibling routing mutation invalidates
	// explicitly for the same reason.
	InitChannelCache()
	return nil
}
