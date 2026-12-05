package channel

import (
	"errors"
	"math"
	"math/rand/v2"
	"time"

	ratio_setting "github.com/QuantumNous/new-api/internal/catalog/configure_ratio"
	"github.com/QuantumNous/new-api/internal/catalog/routestats"
	"github.com/QuantumNous/new-api/internal/common"
	"github.com/QuantumNous/new-api/internal/common/dbx"
	"github.com/QuantumNous/new-api/internal/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
)

type SelectedRoute struct {
	RouteId       int // model_alias_route_members.id
	LayerId       int
	MemberId      int
	PricingId     int
	Group         string
	Alias         string   // public model alias (== requested model name)
	Channel       *Channel // full channel object
	ChannelId     int
	KeyIndex      int
	Key           string                  // selected API key plaintext (multi-key: by key_index; single key: channel.Key)
	UpstreamModel string                  // mapped upstream model name
	StatsHandle   *routestats.RouteHandle // EWMA stats handle for this route unit
}

// routeCandidate is a normalized candidate for selection.
// Both memory-cache and DB paths produce the same slice of these.
type routeCandidate struct {
	routeId       int
	layerId       int
	memberId      int
	pricingId     int
	channelId     int
	keyIndex      int
	upstreamModel string
	staticWeight  int
	// priority is the effective scheduling tier after route-member override.
	priority int64
}

// alias2routes maps alias -> route units (enabled only). Route units are NOT
// group-scoped: a group decides which channels a user may reach, not how traffic
// is split inside an alias. Group eligibility is applied per request by
// filterCandidatesByGroup, which reads the abilities table.
// Built and refreshed under channelSyncLock alongside channelsIDM.
var alias2routes map[string][]routeCandidate

// dispatchPolicies maps alias -> its dispatch policy row. Built and refreshed
// under channelSyncLock alongside alias2routes so context_range/delegate
// selection never touches the database on the hot path.
var dispatchPolicies map[string]*ModelAliasDispatchPolicy

// contextRoutesByAlias maps alias -> enabled context-route rows, sorted by
// (sort_order, id). Built and refreshed under channelSyncLock.
var contextRoutesByAlias map[string][]ModelAliasContextRoute

// buildDispatchCachesFromDB loads dispatch policies and enabled context routes.
// Caller MUST hold channelSyncLock (write).
func buildDispatchCachesFromDB() {
	dispatchPolicies = make(map[string]*ModelAliasDispatchPolicy)
	var policies []ModelAliasDispatchPolicy
	if err := dbx.DB.Find(&policies).Error; err != nil {
		common.SysError("failed to load model_alias_dispatch_policy: " + err.Error())
		dispatchPolicies = nil
	} else {
		for i := range policies {
			dispatchPolicies[policies[i].Alias] = &policies[i]
		}
	}

	contextRoutesByAlias = make(map[string][]ModelAliasContextRoute)
	var ctxRoutes []ModelAliasContextRoute
	if err := dbx.DB.Where("enabled = ?", true).Order("sort_order ASC, id ASC").Find(&ctxRoutes).Error; err != nil {
		common.SysError("failed to load model_alias_context_routes: " + err.Error())
		contextRoutesByAlias = nil
	} else {
		for _, r := range ctxRoutes {
			contextRoutesByAlias[r.Alias] = append(contextRoutesByAlias[r.Alias], r)
		}
	}
}

// getCachedDispatchPolicy returns the policy for alias from the in-memory
// snapshot. Caller MUST hold channelSyncLock (read). Missing alias -> nil.
func getCachedDispatchPolicy(alias string) *ModelAliasDispatchPolicy {
	if dispatchPolicies == nil {
		return nil
	}
	return dispatchPolicies[alias]
}

// getCachedContextRoutes returns the enabled context routes for alias from the
// in-memory snapshot. Caller MUST hold channelSyncLock (read).
func getCachedContextRoutes(alias string) []ModelAliasContextRoute {
	if contextRoutesByAlias == nil {
		return nil
	}
	return contextRoutesByAlias[alias]
}

// buildGroupAliasRoutesFromDB publishes a compatibility index from the new
// alias-owned members. The layered selector uses the layer/member caches
// directly; affinity helpers can still inspect every candidate by alias.
// Caller MUST hold channelSyncLock (write).
func buildGroupAliasRoutesFromDB() {
	alias2routes = make(map[string][]routeCandidate)
	var overrides []ChannelModelRouting
	if err := dbx.DB.Find(&overrides).Error; err != nil {
		common.SysError("failed to load channel model routing overrides: " + err.Error())
	}
	priorityOverrides := make(map[modelPriorityKey]int64)
	weightOverrides := make(map[modelPriorityKey]int)
	for _, override := range overrides {
		key := modelPriorityKey{channelId: override.ChannelId, model: override.Model}
		if override.Priority != nil {
			priorityOverrides[key] = *override.Priority
		}
		if override.Weight != nil {
			weightOverrides[key] = *override.Weight
		}
	}
	for alias, layers := range aliasLayersByAlias {
		for _, layer := range layers {
			if !layer.Enabled {
				continue
			}
			for _, member := range aliasMembersByLayer[layer.Id] {
				if !member.Enabled {
					continue
				}
				channel := channelsIDM[member.ChannelId]
				if channel == nil {
					continue
				}
				priority := channel.GetPriority()
				weight := channelpkgDefaultWeight(channel)
				aliasKey := modelPriorityKey{channelId: member.ChannelId, model: alias}
				upstreamKey := modelPriorityKey{channelId: member.ChannelId, model: member.UpstreamModel}
				if value, ok := priorityOverrides[aliasKey]; ok {
					priority = value
				} else if value, ok := priorityOverrides[upstreamKey]; ok {
					priority = value
				}
				if value, ok := weightOverrides[aliasKey]; ok {
					weight = value
				} else if value, ok := weightOverrides[upstreamKey]; ok {
					weight = value
				}
				if member.Priority != nil {
					priority = *member.Priority
				}
				if member.Weight != nil {
					weight = *member.Weight
				}
				pricingID := 0
				if member.PricingId != nil {
					pricingID = *member.PricingId
				}
				alias2routes[alias] = append(alias2routes[alias], routeCandidate{
					routeId: member.Id, layerId: layer.Id, memberId: member.Id, pricingId: pricingID,
					channelId: member.ChannelId, keyIndex: member.KeyIndex,
					upstreamModel: member.UpstreamModel, staticWeight: weight, priority: priority,
				})
			}
		}
	}
}

// modelPriorityOverridesFromDB loads all (channel, model) priority overrides.
// Keyed by channel id + both the public alias and the upstream model so a
// mapped model (alias -> upstream) is covered whichever spelling the caller has.
func modelPriorityOverridesFromDB() map[modelPriorityKey]int64 {
	out := make(map[modelPriorityKey]int64)
	var rows []ChannelModelRouting
	if err := dbx.DB.Where("priority IS NOT NULL").Find(&rows).Error; err != nil {
		common.SysError("failed to load model priority overrides: " + err.Error())
		return out
	}
	for _, r := range rows {
		if r.Priority != nil {
			out[modelPriorityKey{channelId: r.ChannelId, model: r.Model}] = *r.Priority
		}
	}
	return out
}

type modelPriorityKey struct {
	channelId int
	model     string
}

// resolveRoutePriority applies a (channel, model) override over the channel
// default. Nil override = inherit; the upstream model spelling is checked too
// so a model_mapping alias still picks up its override.
func resolveRoutePriority(channelID int, alias, upstream string, channelDefault int64, overrides map[modelPriorityKey]int64) int64 {
	if p, ok := lookupRoutePriority(overrides, channelID, alias, upstream); ok {
		return p
	}
	return channelDefault
}

// lookupRoutePriority reports the explicit (channel, model) priority override,
// checking the public alias first and the upstream model spelling second.
func lookupRoutePriority(overrides map[modelPriorityKey]int64, channelID int, alias, upstream string) (int64, bool) {
	if p, ok := overrides[modelPriorityKey{channelId: channelID, model: alias}]; ok {
		return p, true
	}
	if upstream != "" && upstream != alias {
		if p, ok := overrides[modelPriorityKey{channelId: channelID, model: upstream}]; ok {
			return p, true
		}
	}
	return 0, false
}

// channelPriorityFromSnapshot reads one channel's scheduling tier from the
// in-memory channel map. Caller MUST hold channelSyncLock; a channel missing
// from the map (route row outliving its channel mid-rebuild) reads as the
// neutral tier 0.
func channelPriorityFromSnapshot(channelId int) int64 {
	if ch, ok := channelsIDM[channelId]; ok && ch != nil {
		return ch.GetPriority()
	}
	return 0
}

// channelPrioritiesFor resolves scheduling tiers for the request paths:
// cache-on reads the channel snapshot under the read lock, cache-off queries
// the channels table. Missing rows and NULL priorities read as the neutral
// tier 0.
func channelPrioritiesFor(channelIds []int) map[int]int64 {
	out := make(map[int]int64, len(channelIds))
	if len(channelIds) == 0 {
		return out
	}
	if common.MemoryCacheEnabled {
		channelSyncLock.RLock()
		for _, id := range channelIds {
			if ch, ok := channelsIDM[id]; ok && ch != nil {
				out[id] = ch.GetPriority()
			}
		}
		channelSyncLock.RUnlock()
		return out
	}
	return channelPrioritiesFromDB(channelIds)
}

// channelPrioritiesFromDB resolves scheduling tiers straight from the
// channels table for the cache-off request path, where no memory snapshot
// exists. Missing rows and NULL priorities read as the neutral tier 0.
func channelPrioritiesFromDB(channelIds []int) map[int]int64 {
	out := make(map[int]int64, len(channelIds))
	if len(channelIds) == 0 {
		return out
	}
	var rows []struct {
		Id       int
		Priority *int64
	}
	if err := dbx.DB.Table("channels").
		Select("id", "priority").
		Where("id IN ?", channelIds).
		Find(&rows).Error; err != nil {
		common.SysError("failed to load channel priorities: " + err.Error())
		return out
	}
	for _, r := range rows {
		if r.Priority != nil {
			out[r.Id] = *r.Priority
		}
	}
	return out
}

// getCandidatesFromCache returns candidates for the given alias from the memory
// index, restricted to the channels this group may use.
// Caller MUST hold channelSyncLock (read).
func getCandidatesFromCache(group, alias string) []routeCandidate {
	if alias2routes == nil {
		return nil
	}
	return filterCandidatesByGroup(alias2routes[alias], group, alias)
}

// getCandidatesFromDB returns candidates for the given alias from the new
// alias-owned layers/members, restricted to the channels this group may use.
func getCandidatesFromDB(group, alias string) []routeCandidate {
	var layers []ModelAliasRouteLayer
	if err := dbx.DB.Where("alias = ? AND enabled = ?", alias, true).Find(&layers).Error; err != nil {
		return nil
	}
	layerIDs := make([]int, 0, len(layers))
	for _, layer := range layers {
		layerIDs = append(layerIDs, layer.Id)
	}
	if len(layerIDs) == 0 {
		return nil
	}
	var members []ModelAliasRouteMember
	if err := dbx.DB.Where("layer_id IN ? AND enabled = ?", layerIDs, true).Find(&members).Error; err != nil {
		return nil
	}
	channelIDs := make([]int, 0, len(members))
	for _, member := range members {
		channelIDs = append(channelIDs, member.ChannelId)
	}
	var channels []Channel
	if err := dbx.DB.Where("id IN ?", channelIDs).Find(&channels).Error; err != nil {
		return nil
	}
	channelByID := make(map[int]Channel, len(channels))
	for _, channel := range channels {
		channelByID[channel.Id] = channel
	}
	var overrides []ChannelModelRouting
	if err := dbx.DB.Where("channel_id IN ?", channelIDs).Find(&overrides).Error; err != nil {
		return nil
	}
	priorityOverrides := make(map[modelPriorityKey]int64)
	weightOverrides := make(map[modelPriorityKey]int)
	for _, override := range overrides {
		key := modelPriorityKey{channelId: override.ChannelId, model: override.Model}
		if override.Priority != nil {
			priorityOverrides[key] = *override.Priority
		}
		if override.Weight != nil {
			weightOverrides[key] = *override.Weight
		}
	}
	candidates := make([]routeCandidate, 0, len(members))
	for _, member := range members {
		channel, ok := channelByID[member.ChannelId]
		if !ok {
			continue
		}
		priority := channel.GetPriority()
		weight := channelpkgDefaultWeight(&channel)
		aliasKey := modelPriorityKey{channelId: member.ChannelId, model: alias}
		upstreamKey := modelPriorityKey{channelId: member.ChannelId, model: member.UpstreamModel}
		if value, ok := priorityOverrides[aliasKey]; ok {
			priority = value
		} else if value, ok := priorityOverrides[upstreamKey]; ok {
			priority = value
		}
		if value, ok := weightOverrides[aliasKey]; ok {
			weight = value
		} else if value, ok := weightOverrides[upstreamKey]; ok {
			weight = value
		}
		if member.Priority != nil {
			priority = *member.Priority
		}
		if member.Weight != nil {
			weight = *member.Weight
		}
		pricingID := 0
		if member.PricingId != nil {
			pricingID = *member.PricingId
		}
		candidates = append(candidates, routeCandidate{
			routeId: member.Id, layerId: member.LayerId, memberId: member.Id, pricingId: pricingID,
			channelId: member.ChannelId, keyIndex: member.KeyIndex,
			upstreamModel: member.UpstreamModel, staticWeight: weight, priority: priority,
		})
	}
	return filterCandidatesByGroup(candidates, group, alias)
}

// filterCandidatesByGroup drops every candidate whose channel does not serve
// (group, alias). This is the group isolation boundary: route units carry no
// group of their own, so a request must never reach a channel its group does not
// grant. It fails CLOSED — an unknown group, an unknown alias, or a missing
// eligibility set yields no candidates rather than all of them.
func filterCandidatesByGroup(candidates []routeCandidate, group, alias string) []routeCandidate {
	if len(candidates) == 0 {
		return nil
	}
	allowed := allowedChannelsForGroupAlias(group, alias)
	if len(allowed) == 0 {
		return nil
	}
	kept := make([]routeCandidate, 0, len(candidates))
	for _, c := range candidates {
		if _, ok := allowed[c.channelId]; ok {
			kept = append(kept, c)
		}
	}
	return kept
}

// allowedChannelsForGroupAlias returns the channel ids that may serve alias for
// group. The abilities table is the authority: rebuildAliasAbilitiesWithTx
// writes it from the alias profile's visible_groups, the member flags, the
// channel status and the durable per-(channel, alias) disable table. It is what
// the pre-route-unit selector used for exactly this decision, and it carries the
// per-model enabled flag that DisableChannelModel flips.
func allowedChannelsForGroupAlias(group, alias string) map[int]struct{} {
	allowed := make(map[int]struct{})
	if group == "" || alias == "" {
		return allowed
	}
	if common.MemoryCacheEnabled {
		// group2model2channels is built from abilities + enabled channels by
		// InitChannelCache. Caller holds channelSyncLock (read) on this path.
		for _, id := range group2model2channels[group][alias] {
			allowed[id] = struct{}{}
		}
		return allowed
	}
	var abilities []Ability
	if err := dbx.DB.Where(dbx.GroupCol()+" = ? AND model = ? AND enabled = ?", group, alias, true).
		Find(&abilities).Error; err != nil {
		common.SysError("failed to load abilities for group eligibility: " + err.Error())
		return allowed
	}
	for _, a := range abilities {
		allowed[a.ChannelId] = struct{}{}
	}
	return allowed
}

// filterCandidatesByChannelStatusAndKey filters candidates by channel status (enabled),
// key availability (multi-key status), and Advanced Custom path filtering.
// Health selectability is NOT applied here: the priority-weight selector owns
// the eligible set — cooling / hard-disabled units drop out of the pool, and a
// fully down pool returns no candidate so the relay loop waits out the
// cooldown (selector_priority.go).
// Modifies the slice in place and returns the filtered result.
func filterCandidatesByChannelStatusAndKey(candidates []routeCandidate, requestPath, alias string, excludeRoutes map[RouteKey]bool) []routeCandidate {
	if len(candidates) == 0 {
		return candidates
	}

	filtered := make([]routeCandidate, 0, len(candidates))

	if common.MemoryCacheEnabled {
		// Cache-on path is unchanged: read the in-memory index under one read
		// lock. channelsIDM is built by InitChannelCache, and the Advanced Custom
		// config comes from channel2advancedCustomConfig, which caches the parsed
		// JSON built during sync — so no per-request parsing happens here.
		channelSyncLock.RLock()
		defer channelSyncLock.RUnlock()
		for _, c := range candidates {
			channel, ok := channelsIDM[c.channelId]
			if !ok {
				continue // channel not in cache
			}
			if !candidatePassesChannelChecks(channel, c, requestPath, alias, excludeRoutes, channel2advancedCustomConfig[c.channelId]) {
				continue
			}
			filtered = append(filtered, c)
		}
		return filtered
	}

	// Cache disabled: InitChannelCache early-returns, so channelsIDM is never
	// built (and channel2advancedCustomConfig stays empty). Resolve every
	// candidate channel in one bulk query (by unique id) instead of probing the
	// database per candidate, mirroring the cache-off DB reads already used by
	// allowedChannelsForGroupAlias and CacheGetChannel/CacheGetChannelInfo.
	channelIDs := make([]int, 0, len(candidates))
	seenIDs := make(map[int]struct{}, len(candidates))
	for _, c := range candidates {
		if _, dup := seenIDs[c.channelId]; !dup {
			seenIDs[c.channelId] = struct{}{}
			channelIDs = append(channelIDs, c.channelId)
		}
	}
	channels, err := GetChannelsByIds(channelIDs)
	if err != nil {
		common.SysError("failed to load channels for route selection: " + err.Error())
		return filtered
	}
	// Parse each channel's Advanced Custom config exactly once; this is the
	// cache-off equivalent of channel2advancedCustomConfig (built during sync
	// on the cache-on path) and is scoped to this single request only.
	advancedConfig := make(map[int]*dto.AdvancedCustomConfig, len(channels))
	for _, ch := range channels {
		if ch.Type == constant.ChannelTypeAdvancedCustom {
			if config := ch.GetOtherSettings().AdvancedCustom; config != nil {
				advancedConfig[ch.Id] = config
			}
		}
	}
	for _, c := range candidates {
		var channel *Channel
		for _, ch := range channels {
			if ch.Id == c.channelId {
				channel = ch
				break
			}
		}
		if channel == nil {
			continue // channel gone from DB
		}
		if !candidatePassesChannelChecks(channel, c, requestPath, alias, excludeRoutes, advancedConfig[c.channelId]) {
			continue
		}
		filtered = append(filtered, c)
	}
	return filtered
}

// candidatePassesChannelChecks applies the request-path filter for one channel:
// enabled status, multi-key availability, excludeRoutes, and Advanced Custom
// path support. advancedConfig is the pre-parsed Advanced Custom config for the
// channel: on the cache-on path it is the shared channel2advancedCustomConfig
// entry (built during sync, zero per-request parsing); on the cache-off path it
// is parsed once for this request. When nil and the channel is Advanced Custom,
// path filtering is skipped (matches the cache-on missing-entry behavior). The
// caller owns all locking and channel acquisition.
func candidatePassesChannelChecks(channel *Channel, c routeCandidate, requestPath, alias string, excludeRoutes map[RouteKey]bool, advancedConfig *dto.AdvancedCustomConfig) bool {
	if channel.Status != common.ChannelStatusEnabled {
		return false
	}
	// Check key availability
	if !isKeyEnabled(channel, c.keyIndex) {
		return false
	}
	// Exclude routes by RouteKey
	if excludeRoutes != nil {
		if excludeRoutes[RouteKey{ChannelId: c.channelId, KeyIndex: c.keyIndex, Model: alias}] {
			return false
		}
	}
	// Advanced Custom path filtering
	if requestPath != "" && channel.Type == constant.ChannelTypeAdvancedCustom && advancedConfig != nil {
		if !advancedConfig.SupportsPathForModel(requestPath, alias) {
			return false
		}
	}
	return true
}

// isKeyEnabled checks if a specific key index is enabled for the channel.
func isKeyEnabled(channel *Channel, keyIndex int) bool {
	if !channel.ChannelInfo.IsMultiKey {
		return keyIndex == 0
	}
	keys := channel.GetKeys()
	if keyIndex < 0 || keyIndex >= len(keys) {
		return false
	}
	statusList := channel.ChannelInfo.MultiKeyStatusList
	if statusList == nil {
		return true
	}
	if status, ok := statusList[keyIndex]; ok {
		return status == common.ChannelStatusEnabled
	}
	return true // default to enabled if not specified
}

// RouteScore is the full breakdown of one candidate's scheduling score, so an
// admin query can be recomputed by hand: final == base * correction, where
// base == routingBaseWeight(static) * quality * health. Selection does not
// consume this: the struct and scoreCandidates back the admin route-unit
// views only.
type RouteScore struct {
	StaticWeight int
	BaseWeight   float64
	Quality      float64
	Health       float64
	Correction   float64
	Final        float64

	ExpectedShare float64
	ActualShare   float64
	Opportunities int
	Selections    int
}

// scoreCandidates computes the final score of every candidate for one pool.
//
// The score is a product of four bounded terms:
//
//	base_weight  routingBaseWeight(static_weight), so weight 0 stays selectable
//	quality      EWMA synthesis, clamped to [QualityFloor, QualityCeil]; neutral
//	             1.0 until MinSamples observations exist
//	health       unit score: EWMA x slow-start factor, 0 while the unit is
//	             cooling or hard-disabled — the only term that reaches zero
//
// The division of labour matters: quality expresses a continuous preference and
// is floored well above zero, so a badly performing route loses share but never
// leaves the pool. Only the state machine ejects, and it does so by returning a
// zero health multiplier.
//
// The returned targets map is the base-score share of each candidate.
// Selection does not consume these values: the map and the correction term
// back the admin route-unit views, where the share window is fed by direct
// RecordSelection calls, not by selections.
func scoreCandidates(pool routestats.PoolKey, candidates []routeCandidate, alias string) (map[routestats.RouteID]RouteScore, map[routestats.RouteID]float64) {
	cfg := routestats.GetRouteStatsSetting()
	scores := make(map[routestats.RouteID]RouteScore, len(candidates))
	targets := make(map[routestats.RouteID]float64, len(candidates))

	var baseTotal float64
	for _, c := range candidates {
		id := routestats.RouteID{ChannelID: c.channelId, KeyIndex: c.keyIndex, UpstreamModel: c.upstreamModel}
		health := UnitHealthScore(RouteKey{ChannelId: c.channelId, KeyIndex: c.keyIndex, Model: alias}, ChannelHealthNow())
		quality := 1.0
		if cfg != nil && cfg.Enabled {
			if h := routestats.GetHandle(routestats.RouteKey{PublicModelAlias: pool.PublicModelAlias,
				ChannelID:     c.channelId,
				KeyIndex:      c.keyIndex,
				UpstreamModel: c.upstreamModel,
			}); h != nil {
				quality = h.Quality().Quality
			}
		}
		baseWeight := float64(routingBaseWeight(c.staticWeight))
		base := baseWeight * quality * health
		// A NaN or negative product would poison the cumulative pick below, where
		// it silently biases every later candidate. Degrade the single bad route to
		// zero instead of failing the whole selection.
		if math.IsNaN(base) || math.IsInf(base, 0) || base < 0 {
			base = 0
		}
		scores[id] = RouteScore{
			StaticWeight: c.staticWeight,
			BaseWeight:   baseWeight,
			Quality:      quality,
			Health:       health,
			Correction:   1.0,
			Final:        base,
		}
		if base > 0 {
			targets[id] = base
			baseTotal += base
		}
	}

	if baseTotal <= 0 {
		return scores, map[routestats.RouteID]float64{}
	}
	for id, base := range targets {
		targets[id] = base / baseTotal
	}

	for id, corr := range routestats.Corrections(pool, targets, cfg) {
		s := scores[id]
		s.Correction = corr.Correction
		s.ExpectedShare = corr.ExpectedShare
		s.ActualShare = corr.ActualShare
		s.Opportunities = corr.Opportunities
		s.Selections = corr.Selections
		final := s.Final * corr.Correction
		if math.IsNaN(final) || math.IsInf(final, 0) || final < 0 {
			final = 0
		}
		s.Final = final
		scores[id] = s
	}
	return scores, targets
}

// SelectRouteUnit is the unified entry point for route unit selection.
// It simultaneously determines channel, key, and upstream model.
// rnd is a deterministic random source; nil uses the goroutine-safe math/rand/v2 global source.
func SelectRouteUnit(group string, alias string, requestPath string, retry int, excludeRoutes map[RouteKey]bool, inputTokens int, rnd *rand.Rand) (*SelectedRoute, error) {
	return selectRouteUnitWithPolicy(group, alias, requestPath, retry, excludeRoutes, inputTokens, rnd, make(map[string]struct{}))
}

// rewriteExcludeRoutesForAlias retargets retry exclusions to a fallback alias:
// RouteKey.Model carries the alias the row was excluded under, so keys built
// for the original alias would never match the fallback alias's rows and a
// retry could immediately re-pick the channel/key that just failed.
func rewriteExcludeRoutesForAlias(excludeRoutes map[RouteKey]bool, alias string) map[RouteKey]bool {
	if len(excludeRoutes) == 0 {
		return excludeRoutes
	}
	rewritten := make(map[RouteKey]bool, len(excludeRoutes))
	for k, v := range excludeRoutes {
		if k.Model != alias {
			k.Model = alias
		}
		rewritten[k] = v
	}
	return rewritten
}

// loadAliasRouteLayers returns the enabled layers for one alias in display order.
func loadAliasRouteLayers(alias string) []ModelAliasRouteLayer {
	if common.MemoryCacheEnabled {
		channelSyncLock.RLock()
		all := cachedAliasLayers(alias)
		layers := make([]ModelAliasRouteLayer, 0, len(all))
		for _, layer := range all {
			if layer.Enabled {
				layers = append(layers, layer)
			}
		}
		channelSyncLock.RUnlock()
		return layers
	}
	var layers []ModelAliasRouteLayer
	if err := dbx.DB.Where("alias = ? AND enabled = ?", alias, true).Order("sort_order ASC, id ASC").Find(&layers).Error; err != nil {
		return nil
	}
	return layers
}

func aliasLayerMatches(layer ModelAliasRouteLayer, inputTokens int) bool {
	if layer.Kind == "all" {
		return true
	}
	if layer.Kind != "range" || inputTokens <= 0 {
		return false
	}
	min := int64(0)
	if layer.ContextMin != nil {
		min = *layer.ContextMin
	}
	if int64(inputTokens) < min {
		return false
	}
	if layer.ContextMax != nil && int64(inputTokens) >= *layer.ContextMax {
		return false
	}
	return true
}

func candidatesForAliasLayer(candidates []routeCandidate, layerID int, requestPath, alias string, excludeRoutes map[RouteKey]bool) []routeCandidate {
	filtered := make([]routeCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if candidate.layerId == layerID {
			filtered = append(filtered, candidate)
		}
	}
	if len(filtered) > 0 {
		filtered = filterCandidatesByChannelStatusAndKey(filtered, requestPath, alias, excludeRoutes)
	}
	return filtered
}

// selectRouteUnitWithPolicy resolves an alias through its context layers. A
// matching range is tried first, then the all-context fallback. Each layer uses
// priority tiers plus weighted-random selection. Delegate aliases retain their
// explicit fallback edge.
func selectRouteUnitWithPolicy(group string, alias string, requestPath string, retry int, excludeRoutes map[RouteKey]bool, inputTokens int, rnd *rand.Rand, visited map[string]struct{}) (*SelectedRoute, error) {
	if _, ok := visited[alias]; ok {
		return nil, nil
	}
	visited[alias] = struct{}{}

	var policy *ModelAliasDispatchPolicy
	if common.MemoryCacheEnabled {
		channelSyncLock.RLock()
		policy = getCachedDispatchPolicy(alias)
		channelSyncLock.RUnlock()
	} else {
		policy, _ = GetModelAliasDispatchPolicy(alias)
	}
	if policy != nil && policy.Mode == "delegate" && policy.FallbackAlias != nil && *policy.FallbackAlias != "" {
		if _, ok := visited[*policy.FallbackAlias]; !ok {
			return selectRouteUnitWithPolicy(group, *policy.FallbackAlias, requestPath, retry, rewriteExcludeRoutesForAlias(excludeRoutes, *policy.FallbackAlias), inputTokens, rnd, visited)
		}
	}

	var candidates []routeCandidate
	if common.MemoryCacheEnabled {
		channelSyncLock.RLock()
		candidates = getCandidatesFromCache(group, alias)
		channelSyncLock.RUnlock()
	} else {
		candidates = getCandidatesFromDB(group, alias)
	}
	layers := loadAliasRouteLayers(alias)
	// Normalize alias: try the exact name first, then the wildcard form the
	// operator configured. Only the lookup moves to the normalized alias — the
	// requested name stays the public identity, so health rows, exclusion keys
	// and SelectedRoute.Alias keep keying on it (see MinCooldownRemainingForModel).
	if len(candidates) == 0 {
		normalizedAlias := ratio_setting.FormatMatchingModelName(alias)
		if normalizedAlias != alias {
			if common.MemoryCacheEnabled {
				channelSyncLock.RLock()
				candidates = getCandidatesFromCache(group, normalizedAlias)
				channelSyncLock.RUnlock()
			} else {
				candidates = getCandidatesFromDB(group, normalizedAlias)
			}
			layers = loadAliasRouteLayers(normalizedAlias)
		}
	}
	if len(candidates) == 0 {
		// Nothing under this alias can serve this group, so a configured
		// fallback still takes the request instead of failing the model.
		if policy != nil && policy.FallbackAlias != nil && *policy.FallbackAlias != "" {
			if _, ok := visited[*policy.FallbackAlias]; !ok {
				return selectRouteUnitWithPolicy(group, *policy.FallbackAlias, requestPath, retry, rewriteExcludeRoutesForAlias(excludeRoutes, *policy.FallbackAlias), inputTokens, rnd, visited)
			}
		}
		return nil, nil
	}

	var specificLayerID, allLayerID int
	for _, layer := range layers {
		if layer.Kind == "all" {
			allLayerID = layer.Id
			continue
		}
		if specificLayerID == 0 && aliasLayerMatches(layer, inputTokens) {
			specificLayerID = layer.Id
		}
	}
	layerOrder := make([]int, 0, 2)
	if specificLayerID != 0 {
		layerOrder = append(layerOrder, specificLayerID)
	}
	if allLayerID != 0 && allLayerID != specificLayerID {
		layerOrder = append(layerOrder, allLayerID)
	}
	for _, layerID := range layerOrder {
		layerCandidates := candidatesForAliasLayer(candidates, layerID, requestPath, alias, excludeRoutes)
		if len(layerCandidates) == 0 {
			continue
		}
		selected := selectByPriorityWeight(layerCandidates, alias, retry, ChannelHealthNow(), rnd)
		if selected != nil {
			return resolveSelectedRouteUnit(group, alias, selected)
		}
	}

	if policy != nil && policy.FallbackAlias != nil && *policy.FallbackAlias != "" {
		if _, ok := visited[*policy.FallbackAlias]; !ok {
			return selectRouteUnitWithPolicy(group, *policy.FallbackAlias, requestPath, retry, rewriteExcludeRoutesForAlias(excludeRoutes, *policy.FallbackAlias), inputTokens, rnd, visited)
		}
	}
	return nil, nil
}

// resolveSelectedRouteUnit resolves the final SelectedRoute from a selector
// winner.
func resolveSelectedRouteUnit(group, alias string, selected *routeCandidate) (*SelectedRoute, error) {
	var channel *Channel
	if common.MemoryCacheEnabled {
		channelSyncLock.RLock()
		channel = channelsIDM[selected.channelId]
		channelSyncLock.RUnlock()
	} else {
		resolved, err := GetChannelById(selected.channelId, true)
		if err == nil {
			channel = resolved
		}
	}

	if channel == nil {
		return nil, nil
	}

	key, _, err := channel.GetNextEnabledKeyForIndex(selected.keyIndex)
	if err != nil {
		// If the specific key index is not available, fall back to any enabled key
		key, _, _ = channel.GetNextEnabledKey(alias)
	}

	// Create routestats handle for this route unit (per-attempt attribution)
	routeKey := routestats.RouteKey{PublicModelAlias: alias,
		ChannelID:     selected.channelId,
		KeyIndex:      selected.keyIndex,
		UpstreamModel: selected.upstreamModel,
	}
	statsHandle := routestats.GetOrCreateHandle(routeKey)

	return &SelectedRoute{
		RouteId:       selected.routeId,
		LayerId:       selected.layerId,
		MemberId:      selected.memberId,
		PricingId:     selected.pricingId,
		Group:         group,
		Alias:         alias,
		Channel:       channel,
		ChannelId:     selected.channelId,
		KeyIndex:      selected.keyIndex,
		Key:           key,
		UpstreamModel: selected.upstreamModel,
		StatsHandle:   statsHandle,
	}, nil
}

// MinCooldownRemainingForModel reports the shortest live cooldown window
// (ms) among the eligible, non-excluded route units of (group, alias) —
// mono's failover-budget "probe the shortest recovery cooldown": the value
// decides whether the relay loop may sleep out a full cooling pool and what
// its 504 Retry-After carries. 0 = nothing cooling (or no units at all,
// e.g. a misconfigured model): the caller must not wait.
//
// The candidate pipeline mirrors SelectRouteUnit exactly — same group
// scoping, same status/key/exclusion filter, same alias normalization — so
// the probe measures the very pool selection will next consult.
func MinCooldownRemainingForModel(group, alias string, exclude map[RouteKey]bool, now time.Time) int64 {
	var candidates []routeCandidate
	if common.MemoryCacheEnabled {
		channelSyncLock.RLock()
		candidates = getCandidatesFromCache(group, alias)
		channelSyncLock.RUnlock()
	} else {
		candidates = getCandidatesFromDB(group, alias)
	}
	if len(candidates) == 0 {
		normalizedAlias := ratio_setting.FormatMatchingModelName(alias)
		if normalizedAlias == alias {
			return 0
		}
		if common.MemoryCacheEnabled {
			channelSyncLock.RLock()
			candidates = getCandidatesFromCache(group, normalizedAlias)
			channelSyncLock.RUnlock()
		} else {
			candidates = getCandidatesFromDB(group, normalizedAlias)
		}
	}
	if len(candidates) == 0 {
		return 0
	}
	candidates = filterCandidatesByChannelStatusAndKey(candidates, "", alias, exclude)

	minRemaining := int64(0)
	for i := range candidates {
		// Health rows are keyed by the requested alias (route.Alias) even
		// when the candidates came from the normalized index — mirror
		// SelectRouteUnit's keying, not the lookup key.
		remaining := CoolingRemainingMs(RouteKey{ChannelId: candidates[i].channelId, KeyIndex: candidates[i].keyIndex, Model: alias}, now)
		if remaining > 0 && (minRemaining == 0 || remaining < minRemaining) {
			minRemaining = remaining
		}
	}
	return minRemaining
}

// GetNextEnabledKeyForIndex returns the key at the specific index if enabled.
// Added to support route-unit selection where key_index is pre-determined.
func (channel *Channel) GetNextEnabledKeyForIndex(keyIndex int) (string, int, *types.NewAPIError) {
	if !channel.ChannelInfo.IsMultiKey {
		if keyIndex == 0 {
			return channel.Key, 0, nil
		}
		return "", 0, types.NewError(errors.New("invalid key index for single-key channel"), types.ErrorCodeChannelNoAvailableKey)
	}
	keys := channel.GetKeys()
	if keyIndex < 0 || keyIndex >= len(keys) {
		return "", 0, types.NewError(errors.New("key index out of range"), types.ErrorCodeChannelNoAvailableKey)
	}
	statusList := channel.ChannelInfo.MultiKeyStatusList
	getStatus := func(idx int) int {
		if statusList == nil {
			return common.ChannelStatusEnabled
		}
		if status, ok := statusList[idx]; ok {
			return status
		}
		return common.ChannelStatusEnabled
	}
	if getStatus(keyIndex) != common.ChannelStatusEnabled {
		return "", 0, types.NewError(errors.New("key at index is disabled"), types.ErrorCodeChannelNoAvailableKey)
	}
	return keys[keyIndex], keyIndex, nil
}

// SelectedRouteFromChannel constructs a SelectedRoute from a specific channel
// for paths that serve real traffic without a selector draw: channel affinity,
// specific-channel requests and locked replay. Each such request is
// attributed to the route unit's EWMA handle (its outcomes move the unit's
// health/latency scores like any served request), but no share-window
// bookkeeping happens: the share-deficit correction was retired with the
// old scorer, so there is nothing to keep informed.
//
// It picks one enabled key via GetNextEnabledKey(). group is the requesting
// group; it does not scope the route unit (route units are group-free).
func SelectedRouteFromChannel(channel *Channel, alias string, group string) (*SelectedRoute, error) {
	return selectedRouteFromChannel(channel, alias, group)
}

// SelectedRouteForChannelProbe builds the route a channel test dials. The test
// must reach the upstream model the channel actually serves, so the model is
// resolved through the alias route member for this (channel, key) when one
// exists: legacy installs keep mapping sources in channel.Models, and the
// upstream model sync preserves them as virtual aliases. Billing and
// attribution stay out of the probe — no route pricing is read and no stats
// handle is created, because a test neither charges nor reports traffic.
func SelectedRouteForChannelProbe(channel *Channel, model string, group string) (*SelectedRoute, error) {
	if channel == nil {
		return nil, errors.New("channel is nil")
	}
	key, keyIndex, err := channel.GetNextEnabledKey(model)
	if err != nil {
		return nil, err
	}
	match := lookupChannelRouteMember(channel.Id, keyIndex, model)
	return &SelectedRoute{
		Group:         group,
		Channel:       channel,
		ChannelId:     channel.Id,
		KeyIndex:      keyIndex,
		Key:           key,
		UpstreamModel: match.upstreamModel,
	}, nil
}

// channelRouteMember is the alias route member a (channel, key, alias) triple
// resolves to. A zero match means no explicit member exists and the name is
// served as-is.
type channelRouteMember struct {
	upstreamModel string
	routeId       int
	layerId       int
	memberId      int
	pricingId     int
}

// lookupChannelRouteMember resolves the route member for one alias on one
// channel key. Relay bypass paths need the mapped upstream plus attribution
// identity; channel probes need only the mapped upstream.
func lookupChannelRouteMember(channelID, keyIndex int, alias string) channelRouteMember {
	match := channelRouteMember{upstreamModel: alias}
	if common.MemoryCacheEnabled {
		channelSyncLock.RLock()
		defer channelSyncLock.RUnlock()
		for _, rc := range alias2routes[alias] {
			if rc.channelId == channelID && rc.keyIndex == keyIndex {
				match.upstreamModel = rc.upstreamModel
				match.routeId, match.layerId, match.memberId, match.pricingId = rc.routeId, rc.layerId, rc.memberId, rc.pricingId
				return match
			}
		}
		return match
	}

	var layers []ModelAliasRouteLayer
	if err := dbx.DB.Where("alias = ? AND enabled = ?", alias, true).Find(&layers).Error; err != nil || len(layers) == 0 {
		return match
	}
	layerIDs := make([]int, 0, len(layers))
	for _, layer := range layers {
		layerIDs = append(layerIDs, layer.Id)
	}
	var members []ModelAliasRouteMember
	if err := dbx.DB.Where("layer_id IN ? AND channel_id = ? AND key_index = ? AND enabled = ?", layerIDs, channelID, keyIndex, true).Find(&members).Error; err != nil || len(members) == 0 {
		return match
	}
	member := members[0]
	match.upstreamModel = member.UpstreamModel
	match.routeId, match.layerId, match.memberId = member.Id, member.LayerId, member.Id
	if member.PricingId != nil {
		match.pricingId = *member.PricingId
	}
	return match
}

func selectedRouteFromChannel(channel *Channel, alias string, group string) (*SelectedRoute, error) {
	if channel == nil {
		return nil, errors.New("channel is nil")
	}
	key, keyIndex, err := channel.GetNextEnabledKey(alias)
	if err != nil {
		return nil, err
	}
	// Locate the route row this (channel, alias) pair corresponds to. Affinity and
	// specific-channel requests bypass weighted random selection, but they still
	// serve a real route unit, so their samples must be attributed to it. Without
	// this lookup the request would either go unattributed or, worse, be charged
	// against a key derived from the alias instead of the route's own upstream
	// model, which is a different route unit entirely.
	match := lookupChannelRouteMember(channel.Id, keyIndex, alias)
	upstreamModel := match.upstreamModel

	var statsHandle *routestats.RouteHandle
	if match.routeId != 0 {
		statsHandle = routestats.GetOrCreateHandle(routestats.RouteKey{PublicModelAlias: alias,
			ChannelID:     channel.Id,
			KeyIndex:      keyIndex,
			UpstreamModel: upstreamModel,
		})
	}

	return &SelectedRoute{
		RouteId:       match.routeId,
		LayerId:       match.layerId,
		MemberId:      match.memberId,
		PricingId:     match.pricingId,
		Group:         group,
		Alias:         alias,
		Channel:       channel,
		ChannelId:     channel.Id,
		KeyIndex:      keyIndex,
		Key:           key,
		UpstreamModel: upstreamModel,
		StatsHandle:   statsHandle,
	}, nil
}
