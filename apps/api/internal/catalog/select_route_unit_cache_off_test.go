package channel

import (
	"testing"

	"github.com/QuantumNous/new-api/internal/common"
	"github.com/QuantumNous/new-api/internal/constant"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSelectRouteUnitCacheOffResolvesChannelFromDB is the regression guard for
// the routing defect where a bare binary + SQLite deployment with
// MEMORY_CACHE_ENABLED unset (default false) returned 503 model_not_found for
// every request. InitChannelCache early-returns when the memory cache is off,
// so channelsIDM is never built; the request-path filter and the final channel
// resolution must then read the channel from the database instead of the
// missing index. This test pins that: with MemoryCacheEnabled=false and
// channelsIDM left nil, the granted channel is resolved from the DB while a
// group-isolated (non-granted) channel is never handed out.
func TestSelectRouteUnitCacheOffResolvesChannelFromDB(t *testing.T) {
	const alias = "cache-off-model"
	t.Setenv("ALIAS_VISIBILITY_MODE", "alias")
	db := withGroupIsolationRouteDB(t)

	// Two members under one alias visible only to "default": alias-owned
	// visibility grants both to that group, while "vip" sees nothing.
	seedGroupIsolationChannel(t, db, 9101, []string{"default"}, alias)
	seedGroupIsolationChannel(t, db, 9102, []string{"default"}, alias)

	prevMemoryCache := common.MemoryCacheEnabled
	prevGroups := group2model2channels
	prevIDM := channelsIDM
	prevAliasRoutes := alias2routes
	prevAliasLayers := aliasLayersByAlias
	prevAliasMembers := aliasMembersByLayer
	common.MemoryCacheEnabled = false
	// Leave the memory index unbuilt: this is the real cache-off state
	// InitChannelCache produces (it early-returns before assigning channelsIDM).
	channelSyncLock.Lock()
	channelsIDM = nil
	group2model2channels = nil
	alias2routes = nil
	aliasLayersByAlias = nil
	aliasMembersByLayer = nil
	channelSyncLock.Unlock()
	t.Cleanup(func() {
		channelSyncLock.Lock()
		group2model2channels = prevGroups
		channelsIDM = prevIDM
		alias2routes = prevAliasRoutes
		aliasLayersByAlias = prevAliasLayers
		aliasMembersByLayer = prevAliasMembers
		channelSyncLock.Unlock()
		common.MemoryCacheEnabled = prevMemoryCache
	})

	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	// The granted group must resolve a member despite the missing index.
	selected, err := SelectRouteUnit("default", alias, "", 0, nil, 0, nil)
	require.NoError(t, err)
	require.NotNil(t, selected, "cache-off path must resolve the granted channel from the DB")
	assert.Contains(t, []int{9101, 9102}, selected.ChannelId, "both alias members are visible to default")
	assert.Equal(t, alias, selected.UpstreamModel)

	// Excluding every member leaves nothing selectable.
	excluded := map[RouteKey]bool{
		{ChannelId: 9101, KeyIndex: 0, Model: alias}: true,
		{ChannelId: 9102, KeyIndex: 0, Model: alias}: true,
	}
	none, err := SelectRouteUnit("default", alias, "", 0, excluded, 0, nil)
	require.NoError(t, err)
	assert.Nil(t, none, "excluding every member must leave nothing selectable")

	unknown, err := SelectRouteUnit("no-such-group", alias, "", 0, nil, 0, nil)
	require.NoError(t, err)
	assert.Nil(t, unknown, "an ungranted group must select nothing")

	vip, err := SelectRouteUnit("vip", alias, "", 0, nil, 0, nil)
	require.NoError(t, err)
	assert.Nil(t, vip, "a group outside the alias's visible groups must select nothing")
}

func TestSelectRouteUnitCacheOffEnforcesChannelRestrictions(t *testing.T) {
	const alias = "restricted-cache-off-model"
	t.Setenv("ALIAS_VISIBILITY_MODE", "alias")
	tests := []struct {
		name        string
		channel     *Channel
		keyIndex    int
		requestPath string
	}{
		{
			name:    "disabled channel",
			channel: &Channel{Status: common.ChannelStatusManuallyDisabled},
		},
		{
			name: "disabled key",
			channel: &Channel{
				Status: common.ChannelStatusEnabled,
				Key:    "[\"sk-first\",\"sk-second\"]",
				ChannelInfo: ChannelInfo{
					IsMultiKey:         true,
					MultiKeyStatusList: map[int]int{0: common.ChannelStatusManuallyDisabled},
				},
			},
		},
		{
			name: "missing key",
			channel: &Channel{
				Status:      common.ChannelStatusEnabled,
				Key:         "[\"sk-first\"]",
				ChannelInfo: ChannelInfo{IsMultiKey: true},
			},
			keyIndex: 1,
		},
		{
			name: "unsupported request path",
			channel: &Channel{
				Status:        common.ChannelStatusEnabled,
				Type:          constant.ChannelTypeAdvancedCustom,
				OtherSettings: `{"advanced_custom":{"advanced_routes":[{"incoming_path":"/v1/chat/completions","models":["restricted-cache-off-model"]}]}}`,
			},
			requestPath: "/v1/embeddings",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := withGroupIsolationRouteDB(t)
			seedGroupIsolationChannel(t, db, 9201, []string{"default"}, alias)
			require.NoError(t, db.Model(&Channel{}).Where("id = ?", 9201).Updates(tt.channel).Error)
			// Selection reads the alias member's key index now, not the shadow
			// channel_model_routes row.
			require.NoError(t, db.Model(&ModelAliasRouteMember{}).
				Where("channel_id = ?", 9201).Update("key_index", tt.keyIndex).Error)
			prevMemoryCache := common.MemoryCacheEnabled
			prevGroups := group2model2channels
			prevIDM := channelsIDM
			prevAliasRoutes := alias2routes
			prevAliasLayers := aliasLayersByAlias
			prevAliasMembers := aliasMembersByLayer
			common.MemoryCacheEnabled = false
			channelSyncLock.Lock()
			channelsIDM = nil
			group2model2channels = nil
			alias2routes = nil
			aliasLayersByAlias = nil
			aliasMembersByLayer = nil
			channelSyncLock.Unlock()
			t.Cleanup(func() {
				channelSyncLock.Lock()
				group2model2channels = prevGroups
				channelsIDM = prevIDM
				alias2routes = prevAliasRoutes
				aliasLayersByAlias = prevAliasLayers
				aliasMembersByLayer = prevAliasMembers
				channelSyncLock.Unlock()
				common.MemoryCacheEnabled = prevMemoryCache
			})

			selected, err := SelectRouteUnit("default", alias, tt.requestPath, 0, nil, 0, nil)
			require.NoError(t, err)
			assert.Nil(t, selected, "an ineligible database channel must not be selected")
		})
	}
}
