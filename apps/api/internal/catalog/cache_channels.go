package channel

import (
	"fmt"
	"github.com/QuantumNous/new-api/internal/common/dbx"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/internal/common"
	"github.com/QuantumNous/new-api/internal/constant"
	"github.com/QuantumNous/new-api/internal/logger"
	"github.com/QuantumNous/new-api/relaykit/dto"
)

var group2model2channels map[string]map[string][]int // enabled channel
var channelsIDM map[int]*Channel                     // all channels include disabled
// channel2advancedCustomConfig caches parsed Advanced Custom (type 58) configs so
// path-aware selection avoids re-parsing JSON per request. Refreshed on full sync.
var channel2advancedCustomConfig map[int]*dto.AdvancedCustomConfig
var channelSyncLock sync.RWMutex

func InitChannelCache() {
	if !common.MemoryCacheEnabled {
		InvalidatePricingCache()
		return
	}
	newChannelId2channel := make(map[int]*Channel)
	newChannel2advancedCustomConfig := make(map[int]*dto.AdvancedCustomConfig)
	var channels []*Channel
	dbx.DB.Find(&channels)
	for _, channel := range channels {
		newChannelId2channel[channel.Id] = channel
		if channel.Type == constant.ChannelTypeAdvancedCustom {
			if config := channel.GetOtherSettings().AdvancedCustom; config != nil {
				newChannel2advancedCustomConfig[channel.Id] = config
			}
		}
	}
	var abilities []*Ability
	dbx.DB.Find(&abilities)
	// group2model2channels is the group eligibility authority: route units are not
	// group-scoped, so this map is what decides which channels a group may reach for
	// a model. It is therefore built from the ability ROWS, never from a channel
	// column: groups are assigned on the public alias, and a channel has no group
	// dimension of its own.
	//
	// The difference is load-bearing in two ways. An ability row carries its own
	// enabled flag, which DisableChannelModel flips to retire a single dead model on
	// an otherwise healthy channel; deriving the map from the channel's columns
	// ignored that flag and kept the dead model in rotation. And a row pairs one
	// group with one model, whereas the cross product invents pairs that no ability
	// grants whenever the two lists disagree.
	newGroup2model2channels := make(map[string]map[string][]int)
	newAliasLayers, newAliasMembers, newAliasPricings := loadAliasRouteCacheSnapshot()
	enabledChannels := make(map[int]struct{}, len(channels))
	for _, channel := range channels {
		if channel.Status == common.ChannelStatusEnabled {
			enabledChannels[channel.Id] = struct{}{}
		}
	}
	for _, ability := range abilities {
		if _, ok := newGroup2model2channels[ability.Group]; !ok {
			newGroup2model2channels[ability.Group] = make(map[string][]int)
		}
		if !ability.Enabled {
			continue
		}
		if _, ok := enabledChannels[ability.ChannelId]; !ok {
			continue // a disabled channel serves nothing
		}
		newGroup2model2channels[ability.Group][ability.Model] = append(
			newGroup2model2channels[ability.Group][ability.Model], ability.ChannelId)
	}

	channelSyncLock.Lock()
	group2model2channels = newGroup2model2channels
	//channelsIDM = newChannelId2channel
	for i, channel := range newChannelId2channel {
		if channel.ChannelInfo.IsMultiKey {
			channel.Keys = channel.GetKeys()
			if channel.ChannelInfo.MultiKeyMode == constant.MultiKeyModePolling {
				if oldChannel, ok := channelsIDM[i]; ok {
					// 存在旧的渠道，如果是多key且轮询，保留轮询索引信息
					if oldChannel.ChannelInfo.IsMultiKey && oldChannel.ChannelInfo.MultiKeyMode == constant.MultiKeyModePolling {
						channel.ChannelInfo.MultiKeyPollingIndex = oldChannel.ChannelInfo.MultiKeyPollingIndex
					}
				}
			}
		}
	}
	channelsIDM = newChannelId2channel
	channel2advancedCustomConfig = newChannel2advancedCustomConfig
	publishAliasRouteCache(newAliasLayers, newAliasMembers, newAliasPricings)
	buildGroupAliasRoutesFromDB()
	buildDispatchCachesFromDB()
	channelSyncLock.Unlock()
	// Lock ordering: InvalidatePricingCache acquires updatePricingLock, and
	// GetPricing (holding updatePricingLock) nests channelSyncLock.RLock via
	// loadPricingAdvancedCustomConfigs. channelSyncLock MUST be released before
	// invalidating the pricing cache, otherwise the reversed order deadlocks.
	InvalidatePricingCache()
	common.SysLog("channels synced from database")
	// Concurrency gate: install the live per-upstream-key limit on every
	// key of this snapshot (no-op while the limit is 0, the unlimited
	// default). Runs outside channelSyncLock: the gate registry has its
	// own lock and takes no pricing-lock path, so it composes with the
	// invalidation ordering above.
	RegisterChannelConcurrencyLimits(channels)
}

func SyncChannelCache(frequency int) {
	for {
		time.Sleep(time.Duration(frequency) * time.Second)
		common.SysLog("syncing channels from database")
		InitChannelCache()
	}
}

// GetRandomSatisfiedChannel selects one independently retryable route unit.
// inputTokens feeds context-range dispatch; 0 means unknown and only matches
// intervals whose minimum is 0.
func GetRandomSatisfiedChannel(group, modelName string, retry int, requestPath string, excludeRoutes map[RouteKey]bool, inputTokens int) (*SelectedRoute, error) {
	return SelectRouteUnit(group, modelName, requestPath, retry, excludeRoutes, inputTokens, nil)
}

// filterChannelsByRequestPathAndModel restricts candidates by request path and
// modelName. Only Advanced Custom (type 58) channels are path-checked: they are kept
// only when one of their configured routes matches requestPath and modelName. All
// other channel types always pass. When requestPath is empty, filtering is skipped.
// Caller must hold channelSyncLock (read lock). The cached slice is never mutated.
func filterChannelsByRequestPathAndModel(channels []int, requestPath string, model string) []int {
	if requestPath == "" || len(channels) == 0 {
		return channels
	}
	filtered := make([]int, 0, len(channels))
	for _, channelId := range channels {
		channel, ok := channelsIDM[channelId]
		if !ok {
			// keep it so the downstream consistency error is raised as before
			filtered = append(filtered, channelId)
			continue
		}
		if channel.Type != constant.ChannelTypeAdvancedCustom {
			filtered = append(filtered, channelId)
			continue
		}
		if config := channel2advancedCustomConfig[channelId]; config != nil && config.SupportsPathForModel(requestPath, model) {
			filtered = append(filtered, channelId)
		}
	}
	return filtered
}

func CacheGetChannel(id int) (*Channel, error) {
	if !common.MemoryCacheEnabled {
		return GetChannelById(id, true)
	}
	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	c, ok := channelsIDM[id]
	if !ok {
		return nil, fmt.Errorf("渠道# %d，已不存在", id)
	}
	return c, nil
}

func CacheGetChannelInfo(id int) (*ChannelInfo, error) {
	if !common.MemoryCacheEnabled {
		channel, err := GetChannelById(id, true)
		if err != nil {
			return nil, err
		}
		return &channel.ChannelInfo, nil
	}
	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	c, ok := channelsIDM[id]
	if !ok {
		return nil, fmt.Errorf("渠道# %d，已不存在", id)
	}
	return &c.ChannelInfo, nil
}

func CacheUpdateChannelStatus(id int, status int) {
	if !common.MemoryCacheEnabled {
		return
	}
	channelSyncLock.Lock()
	defer channelSyncLock.Unlock()
	if channel, ok := channelsIDM[id]; ok {
		channel.Status = status
	}
	if status != common.ChannelStatusEnabled {
		// delete the channel from group2model2channels
		for group, model2channels := range group2model2channels {
			for model, channels := range model2channels {
				for i, channelId := range channels {
					if channelId == id {
						// remove the channel from the slice
						group2model2channels[group][model] = append(channels[:i], channels[i+1:]...)
						break
					}
				}
			}
		}
	}
}

func CacheUpdateChannel(channel *Channel) {
	if !common.MemoryCacheEnabled {
		return
	}
	channelSyncLock.Lock()
	if channel == nil {
		channelSyncLock.Unlock()
		return
	}

	if channelsIDM == nil {
		channelsIDM = make(map[int]*Channel)
	}
	if oldChannel, ok := channelsIDM[channel.Id]; ok {
		logger.LogDebug(nil, "CacheUpdateChannel before: id=%d, name=%s, status=%d, polling_index=%d", channel.Id, channel.Name, channel.Status, oldChannel.ChannelInfo.MultiKeyPollingIndex)
	}
	channelsIDM[channel.Id] = channel
	if channel2advancedCustomConfig == nil {
		channel2advancedCustomConfig = make(map[int]*dto.AdvancedCustomConfig)
	}
	delete(channel2advancedCustomConfig, channel.Id)
	if channel.Type == constant.ChannelTypeAdvancedCustom {
		if config := channel.GetOtherSettings().AdvancedCustom; config != nil {
			channel2advancedCustomConfig[channel.Id] = config
		}
	}
	logger.LogDebug(nil, "CacheUpdateChannel after: id=%d, name=%s, status=%d, polling_index=%d", channel.Id, channel.Name, channel.Status, channel.ChannelInfo.MultiKeyPollingIndex)
	// Lock ordering: do NOT hold channelSyncLock while calling
	// InvalidatePricingCache. GetPricing acquires updatePricingLock first and then
	// channelSyncLock.RLock (via loadPricingAdvancedCustomConfigs); acquiring
	// updatePricingLock while holding channelSyncLock would be an AB-BA deadlock.
	channelSyncLock.Unlock()
	InvalidatePricingCache()
}

// init registers the cache implementation with the model package bridges so
// model-internal consumers (pricing, logs, status writes) keep working without
// importing this package.
func init() {
	RegisterCacheBridge(CacheBridge{
		GetChannel:            CacheGetChannel,
		GetChannelInfo:        CacheGetChannelInfo,
		UpdateChannelStatus:   CacheUpdateChannelStatus,
		InitCache:             InitChannelCache,
		LookupAdvancedConfigs: lookupAdvancedCustomConfigs,
		UpdateChannel:         CacheUpdateChannel,
	})
}

// lookupAdvancedCustomConfigs snapshots parsed Advanced Custom configs for the
// given channel ids from the in-memory index.
func lookupAdvancedCustomConfigs(channelIDs []int) map[int]*dto.AdvancedCustomConfig {
	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()
	configs := make(map[int]*dto.AdvancedCustomConfig, len(channelIDs))
	for _, channelID := range channelIDs {
		if config := channel2advancedCustomConfig[channelID]; config != nil {
			configs[channelID] = config
		}
	}
	return configs
}
