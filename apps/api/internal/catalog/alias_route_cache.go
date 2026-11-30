package channel

import (
	"sort"

	"github.com/QuantumNous/new-api/internal/common"
	"github.com/QuantumNous/new-api/internal/common/dbx"
)

var (
	aliasLayersByAlias    = make(map[string][]ModelAliasRouteLayer)
	aliasMembersByLayer   = make(map[int][]ModelAliasRouteMember)
	aliasRoutePricingByID = make(map[int]*ModelAliasRoutePricing)
)

func loadAliasRouteCacheSnapshot() (
	map[string][]ModelAliasRouteLayer,
	map[int][]ModelAliasRouteMember,
	map[int]*ModelAliasRoutePricing,
) {
	layers := make(map[string][]ModelAliasRouteLayer)
	members := make(map[int][]ModelAliasRouteMember)
	pricings := make(map[int]*ModelAliasRoutePricing)
	var layerRows []ModelAliasRouteLayer
	if err := dbx.DB.Order("sort_order ASC, id ASC").Find(&layerRows).Error; err != nil {
		return layers, members, pricings
	}
	for _, layer := range layerRows {
		layers[layer.Alias] = append(layers[layer.Alias], layer)
	}
	var memberRows []ModelAliasRouteMember
	if err := dbx.DB.Order("sort_order ASC, id ASC").Find(&memberRows).Error; err != nil {
		return layers, members, pricings
	}
	for _, member := range memberRows {
		members[member.LayerId] = append(members[member.LayerId], member)
	}
	var pricingRows []ModelAliasRoutePricing
	if err := dbx.DB.Find(&pricingRows).Error; err != nil {
		return layers, members, pricings
	}
	for i := range pricingRows {
		pricing := pricingRows[i]
		pricings[pricing.Id] = &pricing
	}
	return layers, members, pricings
}

func publishAliasRouteCache(
	layers map[string][]ModelAliasRouteLayer,
	members map[int][]ModelAliasRouteMember,
	pricings map[int]*ModelAliasRoutePricing,
) {
	aliasLayersByAlias = layers
	aliasMembersByLayer = members
	aliasRoutePricingByID = pricings
}

// cachedAliasLayers returns the alias's layers. Caller MUST hold
// channelSyncLock (read).
func cachedAliasLayers(alias string) []ModelAliasRouteLayer {
	return aliasLayersByAlias[alias]
}

// cachedAliasMembers returns one layer's members. Caller MUST hold
// channelSyncLock (read).
func cachedAliasMembers(layerID int) []ModelAliasRouteMember {
	return aliasMembersByLayer[layerID]
}

// GetAliasRoutePricing returns a copy of one route-level pricing contract. The
// cache snapshot is replaced under the write lock, so the read needs the read
// lock or it can observe a torn map.
func GetAliasRoutePricing(pricingID int) (*ModelAliasRoutePricing, bool) {
	if !common.MemoryCacheEnabled {
		var pricing ModelAliasRoutePricing
		if err := dbx.DB.Where("id = ?", pricingID).Take(&pricing).Error; err != nil {
			return nil, false
		}
		return &pricing, true
	}
	channelSyncLock.RLock()
	pricing, ok := aliasRoutePricingByID[pricingID]
	channelSyncLock.RUnlock()
	if !ok || pricing == nil {
		return nil, false
	}
	copy := *pricing
	return &copy, true
}

// AliasHasCompleteRoutePricing reports whether alias has at least one enabled
// member and every enabled member on an enabled layer carries a resolvable
// route pricing contract. A route-only alias has no alias-level price; when
// every routable member is priced, the first price lookup can defer to the
// contract the selector picks instead of failing before selection.
func AliasHasCompleteRoutePricing(alias string) bool {
	if alias == "" {
		return false
	}
	if common.MemoryCacheEnabled {
		channelSyncLock.RLock()
		defer channelSyncLock.RUnlock()
		return aliasRoutePricingCompleteLocked(alias)
	}
	var layers []ModelAliasRouteLayer
	if err := dbx.DB.Where("alias = ? AND enabled = ?", alias, true).Find(&layers).Error; err != nil {
		return false
	}
	if len(layers) == 0 {
		return false
	}
	layerIDs := make([]int, 0, len(layers))
	for _, layer := range layers {
		layerIDs = append(layerIDs, layer.Id)
	}
	var members []ModelAliasRouteMember
	if err := dbx.DB.Where("layer_id IN ? AND enabled = ?", layerIDs, true).Find(&members).Error; err != nil {
		return false
	}
	if len(members) == 0 {
		return false
	}
	pricingIDs := make([]int, 0, len(members))
	for _, member := range members {
		if member.PricingId == nil {
			return false
		}
		pricingIDs = append(pricingIDs, *member.PricingId)
	}
	var priced int64
	if err := dbx.DB.Model(&ModelAliasRoutePricing{}).Where("id IN ?", pricingIDs).Count(&priced).Error; err != nil {
		return false
	}
	return int(priced) == len(pricingIDs)
}

// aliasRoutePricingCompleteLocked is the cache-backed form of
// AliasHasCompleteRoutePricing. Caller MUST hold channelSyncLock (read).
func aliasRoutePricingCompleteLocked(alias string) bool {
	count := 0
	for _, layer := range aliasLayersByAlias[alias] {
		if !layer.Enabled {
			continue
		}
		for _, member := range aliasMembersByLayer[layer.Id] {
			if !member.Enabled {
				continue
			}
			if member.PricingId == nil {
				return false
			}
			if _, ok := aliasRoutePricingByID[*member.PricingId]; !ok {
				return false
			}
			count++
		}
	}
	return count > 0
}

func sortAliasRouteMembers(members []ModelAliasRouteMember) {
	sort.SliceStable(members, func(i, j int) bool {
		if members[i].SortOrder != members[j].SortOrder {
			return members[i].SortOrder < members[j].SortOrder
		}
		return members[i].Id < members[j].Id
	})
}
