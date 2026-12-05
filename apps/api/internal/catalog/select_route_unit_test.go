package channel

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/QuantumNous/new-api/internal/catalog/routestats"
	"github.com/QuantumNous/new-api/internal/common"
	"github.com/QuantumNous/new-api/internal/common/dbx"
	"github.com/QuantumNous/new-api/internal/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
)

func withRouteUnitFixture(t *testing.T, channels []*Channel, group, alias string, routes []ChannelModelRoute) func() {
	t.Helper()

	prevGroups := group2model2channels
	prevIDM := channelsIDM
	prevAliasRoutes := alias2routes
	prevAliasLayers := aliasLayersByAlias
	prevAliasMembers := aliasMembersByLayer
	prevAliasPricings := aliasRoutePricingByID
	prevMemoryCache := common.MemoryCacheEnabled
	t.Cleanup(func() {
		channelSyncLock.Lock()
		group2model2channels = prevGroups
		channelsIDM = prevIDM
		alias2routes = prevAliasRoutes
		aliasLayersByAlias = prevAliasLayers
		aliasMembersByLayer = prevAliasMembers
		aliasRoutePricingByID = prevAliasPricings
		channelSyncLock.Unlock()
		common.MemoryCacheEnabled = prevMemoryCache
	})
	ids := make([]int, 0, len(channels))
	idm := make(map[int]*Channel, len(channels))
	advancedCustomConfig := make(map[int]*dto.AdvancedCustomConfig)
	for _, ch := range channels {
		ids = append(ids, ch.Id)
		idm[ch.Id] = ch
		if ch.Type == constant.ChannelTypeAdvancedCustom {
			if config := ch.GetOtherSettings().AdvancedCustom; config != nil {
				advancedCustomConfig[ch.Id] = config
			}
		}
	}

	channelSyncLock.Lock()
	group2model2channels = map[string]map[string][]int{group: {alias: ids}}
	channelsIDM = idm
	channel2advancedCustomConfig = advancedCustomConfig

	// The selector reads a candidate together with the context layer that owns
	// it, so every route fixture lives under one catch-all layer per alias —
	// exactly the layer channel sync provisions.
	alias2routes = make(map[string][]routeCandidate)
	aliasLayersByAlias = make(map[string][]ModelAliasRouteLayer)
	aliasMembersByLayer = make(map[int][]ModelAliasRouteMember)
	aliasRoutePricingByID = make(map[int]*ModelAliasRoutePricing)
	allLayerByAlias := make(map[string]ModelAliasRouteLayer)
	nextLayerID, nextMemberID := 1, 1
	for _, r := range routes {
		layer, ok := allLayerByAlias[r.PublicModelAlias]
		if !ok {
			layer = ModelAliasRouteLayer{Id: nextLayerID, Alias: r.PublicModelAlias, Kind: "all", Enabled: true}
			nextLayerID++
			allLayerByAlias[r.PublicModelAlias] = layer
			aliasLayersByAlias[r.PublicModelAlias] = append(aliasLayersByAlias[r.PublicModelAlias], layer)
		}
		member := ModelAliasRouteMember{
			Id: nextMemberID, LayerId: layer.Id, ChannelId: r.ChannelId,
			KeyIndex: r.KeyIndex, UpstreamModel: r.UpstreamModel, Enabled: r.Enabled,
		}
		nextMemberID++
		aliasMembersByLayer[layer.Id] = append(aliasMembersByLayer[layer.Id], member)
		alias2routes[r.PublicModelAlias] = append(
			alias2routes[r.PublicModelAlias],
			routeCandidate{
				routeId:       r.Id,
				layerId:       layer.Id,
				memberId:      member.Id,
				channelId:     r.ChannelId,
				keyIndex:      r.KeyIndex,
				upstreamModel: r.UpstreamModel,
				staticWeight:  r.StaticWeight,
				priority:      channelPriorityFromSnapshot(r.ChannelId),
			},
		)
	}
	channelSyncLock.Unlock()
	common.MemoryCacheEnabled = true
	return func() {
		channelSyncLock.Lock()
		group2model2channels = prevGroups
		channelsIDM = prevIDM
		alias2routes = prevAliasRoutes
		aliasLayersByAlias = prevAliasLayers
		aliasMembersByLayer = prevAliasMembers
		aliasRoutePricingByID = prevAliasPricings
		channelSyncLock.Unlock()
		common.MemoryCacheEnabled = prevMemoryCache
	}
}

// testRouteChannel builds a channel for selector tests. Scheduling weight lives on
// the route unit (see testRoute), not on the channel; priority is the channel's
// scheduling tier.
func testRouteChannel(id int, isMultiKey bool, keys []string, keyStatus map[int]int) *Channel {
	ch := &Channel{
		Id:     id,
		Status: common.ChannelStatusEnabled,
		ChannelInfo: ChannelInfo{
			IsMultiKey:         isMultiKey,
			MultiKeyStatusList: keyStatus,
		},
	}
	if isMultiKey {
		// Store keys in channel.Key as JSON array
		if len(keys) > 0 {
			ch.Key = `["` + keys[0] + `"`
			for i := 1; i < len(keys); i++ {
				ch.Key += `,"` + keys[i] + `"`
			}
			ch.Key += `]`
		}
	} else if len(keys) > 0 {
		ch.Key = keys[0]
	}
	return ch
}

// testRouteChannelAtPriority is testRouteChannel with a scheduling tier set.
func testRouteChannelAtPriority(id int, priority int64, keys []string) *Channel {
	ch := testRouteChannel(id, false, keys, nil)
	ch.Priority = &priority
	return ch
}

func testRoute(routeId, channelId, keyIndex int, alias, upstreamModel string, weight int) ChannelModelRoute {
	return ChannelModelRoute{
		Id:               routeId,
		PublicModelAlias: alias,
		ChannelId:        channelId,
		KeyIndex:         keyIndex,
		UpstreamModel:    upstreamModel,
		StaticWeight:     weight,
		Enabled:          true,
	}
}

func TestSelectRouteUnit_SingleCandidate(t *testing.T) {
	const group, alias = "test-group", "test-model"

	ch := testRouteChannel(1001, false, []string{"sk-single"}, nil)
	routes := []ChannelModelRoute{
		testRoute(1, 1001, 0, alias, "upstream-model", 100),
	}
	cleanup := withRouteUnitFixture(t, []*Channel{ch}, group, alias, routes)
	defer cleanup()

	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	rnd := rand.New(rand.NewPCG(42, 0))
	selected, err := SelectRouteUnit(group, alias, "", 0, nil, 0, rnd)
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, 1, selected.RouteId)
	assert.Equal(t, 1001, selected.ChannelId)
	assert.Equal(t, 0, selected.KeyIndex)
	assert.Equal(t, "sk-single", selected.Key)
	assert.Equal(t, "upstream-model", selected.UpstreamModel)
}
func TestSelectRouteUnit_MultiKeyChannel(t *testing.T) {
	const group, alias = "test-group", "test-model"

	ch := testRouteChannel(1002, true, []string{"sk-key0", "sk-key1", "sk-key2"}, nil)
	routes := []ChannelModelRoute{
		testRoute(1, 1002, 0, alias, "upstream-a", 100),
		testRoute(2, 1002, 1, alias, "upstream-b", 100),
		testRoute(3, 1002, 2, alias, "upstream-c", 100),
	}
	cleanup := withRouteUnitFixture(t, []*Channel{ch}, group, alias, routes)
	defer cleanup()

	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	// Run many times - all three key indices should be selected with roughly equal probability
	rnd := rand.New(rand.NewPCG(100, 0))
	counts := make(map[int]int)
	keyMap := make(map[int]string)
	for range 300 {
		selected, err := SelectRouteUnit(group, alias, "", 0, nil, 0, rnd)
		require.NoError(t, err)
		require.NotNil(t, selected)
		counts[selected.KeyIndex]++
		keyMap[selected.KeyIndex] = selected.Key
	}

	// All three key indices should be selected
	assert.Equal(t, 3, len(counts))
	assert.Contains(t, counts, 0)
	assert.Contains(t, counts, 1)
	assert.Contains(t, counts, 2)

	// Verify correct key is returned for each key index (keys are stored as JSON, so they include quotes)
	assert.Equal(t, "\"sk-key0\"", keyMap[0])
	assert.Equal(t, "\"sk-key1\"", keyMap[1])
	assert.Equal(t, "\"sk-key2\"", keyMap[2])
}

func TestSelectRouteUnit_MultiKeyDisabledKeyExcluded(t *testing.T) {
	const group, alias = "test-group", "test-model"

	// Key index 1 is disabled
	keyStatus := map[int]int{0: common.ChannelStatusEnabled, 1: common.ChannelStatusManuallyDisabled, 2: common.ChannelStatusEnabled}
	ch := testRouteChannel(1003, true, []string{"sk-key0", "sk-key1", "sk-key2"}, keyStatus)
	routes := []ChannelModelRoute{
		testRoute(1, 1003, 0, alias, "upstream-a", 100),
		testRoute(2, 1003, 1, alias, "upstream-b", 100),
		testRoute(3, 1003, 2, alias, "upstream-c", 100),
	}
	cleanup := withRouteUnitFixture(t, []*Channel{ch}, group, alias, routes)
	defer cleanup()

	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	// Run many times - key index 1 should never be selected
	rnd := rand.New(rand.NewPCG(200, 0))
	counts := make(map[int]int)
	for range 100 {
		selected, err := SelectRouteUnit(group, alias, "", 0, nil, 0, rnd)
		require.NoError(t, err)
		require.NotNil(t, selected)
		counts[selected.KeyIndex]++
	}
	assert.Equal(t, 0, counts[1], "disabled key index 1 should never be selected")
	assert.Greater(t, counts[0], 0)
	assert.Greater(t, counts[2], 0)
}

func TestSelectRouteUnit_ExcludeRoutes(t *testing.T) {
	const group, alias = "test-group", "test-model"

	ch1 := testRouteChannel(1004, false, []string{"sk-1"}, nil)
	ch2 := testRouteChannel(1005, false, []string{"sk-2"}, nil)
	routes := []ChannelModelRoute{
		testRoute(1, 1004, 0, alias, "upstream-1", 100),
		testRoute(2, 1005, 0, alias, "upstream-2", 100),
	}
	cleanup := withRouteUnitFixture(t, []*Channel{ch1, ch2}, group, alias, routes)
	defer cleanup()

	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	// Exclude route 1 (channel 1004, keyIndex 0)
	excludeRoutes := map[RouteKey]bool{{ChannelId: 1004, KeyIndex: 0, Model: alias}: true}
	rnd := rand.New(rand.NewPCG(300, 0))
	selected, err := SelectRouteUnit(group, alias, "", 0, excludeRoutes, 0, rnd)
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, 1005, selected.ChannelId, "excluded route should not be selected")
}

func TestSelectRouteUnit_DisabledRouteExcluded(t *testing.T) {
	const group, alias = "test-group", "test-model"

	// Production index boundary: the selector never sees a disabled member —
	// the alias->route index is built from enabled members only, so a disabled
	// channel's row cannot be selected no matter what the draw is.
	cleanupDB := withRouteDB(t)
	defer cleanupDB()
	require.NoError(t, dbx.DB.AutoMigrate(
		&ModelAliasProfile{}, &ModelAliasRouteLayer{}, &ModelAliasRouteMember{}, &ModelAliasRoutePricing{},
	))

	ch1 := testRouteChannel(1006, false, []string{"sk-1"}, nil)
	ch2 := testRouteChannel(1007, false, []string{"sk-2"}, nil)
	require.NoError(t, dbx.DB.Create(ch1).Error)
	require.NoError(t, dbx.DB.Create(ch2).Error)
	for _, channelID := range []int{1006, 1007} {
		require.NoError(t, dbx.DB.Create(&Ability{
			Group: group, Model: alias, ChannelId: channelID, Enabled: true,
		}).Error)
	}
	layer := ModelAliasRouteLayer{Alias: alias, Kind: "all", Enabled: true}
	require.NoError(t, dbx.DB.Create(&layer).Error)
	require.NoError(t, dbx.DB.Create(&ModelAliasRouteMember{
		LayerId: layer.Id, ChannelId: 1006, KeyIndex: 0, UpstreamModel: "upstream-1", Enabled: true,
	}).Error)
	require.NoError(t, dbx.DB.Create(&ModelAliasRouteMember{
		LayerId: layer.Id, ChannelId: 1007, KeyIndex: 0, UpstreamModel: "upstream-2", Enabled: false,
	}).Error)
	// Route rows stay as shadow bookkeeping; selection reads the member flag.
	require.NoError(t, dbx.DB.Create(&ChannelModelRoute{
		Id: 1, PublicModelAlias: alias, ChannelId: 1006, KeyIndex: 0,
		UpstreamModel: "upstream-1", StaticWeight: 100, Enabled: true,
	}).Error)
	require.NoError(t, dbx.DB.Create(&ChannelModelRoute{
		Id: 2, PublicModelAlias: alias, ChannelId: 1007, KeyIndex: 0,
		UpstreamModel: "upstream-2", StaticWeight: 100, Enabled: false,
	}).Error)

	prevGroups := group2model2channels
	prevIDM := channelsIDM
	prevAliasRoutes := alias2routes
	prevAliasLayers := aliasLayersByAlias
	prevAliasMembers := aliasMembersByLayer
	prevAliasPricings := aliasRoutePricingByID
	prevMemoryCache := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = true
	InitChannelCache()
	t.Cleanup(func() {
		channelSyncLock.Lock()
		group2model2channels = prevGroups
		channelsIDM = prevIDM
		alias2routes = prevAliasRoutes
		aliasLayersByAlias = prevAliasLayers
		aliasMembersByLayer = prevAliasMembers
		aliasRoutePricingByID = prevAliasPricings
		channelSyncLock.Unlock()
		common.MemoryCacheEnabled = prevMemoryCache
	})

	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	rnd := rand.New(rand.NewPCG(400, 0))
	for range 50 {
		selected, err := SelectRouteUnit(group, alias, "", 0, nil, 0, rnd)
		require.NoError(t, err)
		require.NotNil(t, selected)
		assert.Equal(t, 1006, selected.ChannelId, "the enabled member is served; the disabled member never entered the index")
	}
}

func TestSelectRouteUnit_CooldownEjection(t *testing.T) {
	const group, alias = "test-group", "test-model"

	ch1 := testRouteChannel(1008, false, []string{"sk-1"}, nil)
	ch2 := testRouteChannel(1009, false, []string{"sk-2"}, nil)
	routes := []ChannelModelRoute{
		testRoute(1, 1008, 0, alias, "upstream-1", 100),
		testRoute(2, 1009, 0, alias, "upstream-2", 100),
	}
	cleanup := withRouteUnitFixture(t, []*Channel{ch1, ch2}, group, alias, routes)
	defer cleanup()

	// The state machine persists to the DB, so install one before driving it.
	withUnitHealthDB(t)
	ClearUnitHealthCache()
	// Keep the failure cooldown live for the whole test window.
	cfg := DefaultUnitHealthSetting()
	cfg.CooldownBaseMs = 3_600_000
	withUnitHealthSetting(t, cfg)

	// One fatal outcome puts route 1008 into its (now long) cooldown: a
	// cooling unit is excluded from the eligible pool, so 1009 takes every draw.
	now := time.Now()
	cooling := RouteKey{ChannelId: 1008, KeyIndex: 0, Model: alias}
	require.NoError(t, ReportOutcome(cooling, UnitFatal, 0, 0, now))
	assert.False(t, IsUnitSelectable(cooling, now), "a cooling unit is excluded")

	rnd := rand.New(rand.NewPCG(500, 0))
	counts := make(map[int]int)
	for range 100 {
		selected, err := SelectRouteUnit(group, alias, "", 0, nil, 0, rnd)
		require.NoError(t, err)
		require.NotNil(t, selected)
		counts[selected.ChannelId]++
	}
	assert.Equal(t, 100, counts[1009], "the healthy route takes every draw")
	assert.Zero(t, counts[1008], "the cooling route is excluded from the pool")

	// Terminal disable is the permanent exclusion: same pool result, kept out.
	require.NoError(t, DisableUnit(cooling, now))
	counts = make(map[int]int)
	for range 50 {
		selected, err := SelectRouteUnit(group, alias, "", 0, nil, 0, rnd)
		require.NoError(t, err)
		require.NotNil(t, selected)
		counts[selected.ChannelId]++
	}
	assert.Zero(t, counts[1008], "a terminal-disabled route must never be selected")
	assert.Equal(t, 50, counts[1009], "only the healthy route remains")
}

func TestSelectRouteUnit_AdvancedCustomPathFilter(t *testing.T) {
	const group, alias = "test-group", "test-model"

	// Advanced Custom channel that only supports /v1/chat/completions
	ch1 := testRouteChannel(1010, false, []string{"sk-1"}, nil)
	ch1.Type = constant.ChannelTypeAdvancedCustom
	ch1.OtherSettings = `{"advanced_custom":{"advanced_routes":[{"incoming_path":"/v1/chat/completions","models":["test-model"]}]}}`

	ch2 := testRouteChannel(1011, false, []string{"sk-2"}, nil)
	ch2.Type = constant.ChannelTypeAdvancedCustom
	ch2.OtherSettings = `{"advanced_custom":{"advanced_routes":[{"incoming_path":"/v1/embeddings","models":["test-model"]}]}}`

	routes := []ChannelModelRoute{
		testRoute(1, 1010, 0, alias, "upstream-1", 100),
		testRoute(2, 1011, 0, alias, "upstream-2", 100),
	}
	cleanup := withRouteUnitFixture(t, []*Channel{ch1, ch2}, group, alias, routes)
	defer cleanup()

	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	// Request to /v1/chat/completions should only select ch1
	rnd := rand.New(rand.NewPCG(600, 0))
	selected, err := SelectRouteUnit(group, alias, "/v1/chat/completions", 0, nil, 0, rnd)
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, 1010, selected.ChannelId)

	// Request to /v1/embeddings should only select ch2
	selected, err = SelectRouteUnit(group, alias, "/v1/embeddings", 0, nil, 0, rnd)
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, 1011, selected.ChannelId)

	// Request to unknown path should select none
	selected, err = SelectRouteUnit(group, alias, "/v1/unknown", 0, nil, 0, rnd)
	require.NoError(t, err)
	assert.Nil(t, selected)
}

func TestSelectRouteUnit_DeterministicCacheVsDB(t *testing.T) {
	const group, alias = "test-group", "test-model"

	ch1 := testRouteChannel(2001, false, []string{"sk-1"}, nil)
	ch2 := testRouteChannel(2002, false, []string{"sk-2"}, nil)
	routes := []ChannelModelRoute{
		testRoute(1, 2001, 0, alias, "upstream-1", 100),
		testRoute(2, 2002, 0, alias, "upstream-2", 200), // higher weight
	}

	// Test with MemoryCacheEnabled = true (cache path)
	cleanupCache := withRouteUnitFixture(t, []*Channel{ch1, ch2}, group, alias, routes)
	defer cleanupCache()

	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	rndCache := rand.New(rand.NewPCG(700, 0))
	rndDB := rand.New(rand.NewPCG(700, 0)) // same seed

	// Cache path
	common.MemoryCacheEnabled = true
	selectedCache, err := SelectRouteUnit(group, alias, "", 0, nil, 0, rndCache)
	require.NoError(t, err)
	require.NotNil(t, selectedCache)

	// DB path (no routes in DB, should return nil)
	common.MemoryCacheEnabled = false
	selectedDB, err := SelectRouteUnit(group, alias, "", 0, nil, 0, rndDB)
	require.NoError(t, err)
	// DB path returns nil because no routes in test DB
	// This is expected - the test verifies both paths don't crash
	assert.Nil(t, selectedDB)

	// Restore cache for cleanup
	common.MemoryCacheEnabled = true
}

func TestSelectRouteUnit_WeightDistribution(t *testing.T) {
	const group, alias = "test-group", "test-model"

	ch1 := testRouteChannel(3001, false, []string{"sk-1"}, nil)
	ch2 := testRouteChannel(3002, false, []string{"sk-2"}, nil)
	routes := []ChannelModelRoute{
		testRoute(1, 3001, 0, alias, "upstream-1", 100), // weight 100
		testRoute(2, 3002, 0, alias, "upstream-2", 300), // weight 300 (3x)
	}
	cleanup := withRouteUnitFixture(t, []*Channel{ch1, ch2}, group, alias, routes)
	defer cleanup()

	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	rnd := rand.New(rand.NewPCG(800, 0))
	counts := make(map[int]int)
	for range 1000 {
		selected, err := SelectRouteUnit(group, alias, "", 0, nil, 0, rnd)
		require.NoError(t, err)
		require.NotNil(t, selected)
		counts[selected.ChannelId]++
	}

	// ch2 has 3x weight and both sit in the same priority tier, so the in-tier
	// weighted draw keeps the share at routingBaseWeight split:
	// P(3002) = 301/(101+301) ≈ 74.9%.
	assert.InDelta(t, 749, counts[3002], 45, "weight 300 takes ~75%% of the tier")
	assert.InDelta(t, 251, counts[3001], 45, "weight 100 correspondingly takes ~25%%")
}

func TestSelectRouteUnit_NormalizedAliasFallback(t *testing.T) {
	const group = "test-group"
	const alias = "gemini-2.5-flash-thinking-512" // FormatMatchingModelName normalizes this

	const normalizedAlias = "gemini-2.5-flash-thinking-*"
	ch := testRouteChannel(4001, false, []string{"sk-1"}, nil)
	// Use fixture but with normalized alias for both group2model2channels and routes
	prevGroups := group2model2channels
	prevIDM := channelsIDM
	prevAliasRoutes := alias2routes
	prevAliasLayers := aliasLayersByAlias
	prevAliasMembers := aliasMembersByLayer
	prevMemoryCache := common.MemoryCacheEnabled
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

	ids := []int{4001}
	idm := map[int]*Channel{4001: ch}
	layer := ModelAliasRouteLayer{Id: 1, Alias: normalizedAlias, Kind: "all", Enabled: true}
	member := ModelAliasRouteMember{
		Id: 1, LayerId: layer.Id, ChannelId: 4001, KeyIndex: 0,
		UpstreamModel: "upstream-normalized", Enabled: true,
	}
	channelSyncLock.Lock()
	// Eligibility and route rows are both derived from channel.Models, so they key
	// on the same string — the normalized alias the operator configured.
	group2model2channels = map[string]map[string][]int{group: {normalizedAlias: ids}}
	channelsIDM = idm
	alias2routes = map[string][]routeCandidate{normalizedAlias: {
		{
			routeId: 1, layerId: layer.Id, memberId: member.Id, channelId: 4001,
			keyIndex: 0, upstreamModel: "upstream-normalized", staticWeight: 100,
		},
	}}
	aliasLayersByAlias = map[string][]ModelAliasRouteLayer{normalizedAlias: {layer}}
	aliasMembersByLayer = map[int][]ModelAliasRouteMember{layer.Id: {member}}
	channelSyncLock.Unlock()
	common.MemoryCacheEnabled = true

	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	// Request with non-normalized alias should fall back to normalized
	rnd := rand.New(rand.NewPCG(900, 0))
	selected, err := SelectRouteUnit(group, alias, "", 0, nil, 0, rnd)
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, alias, selected.Alias) // SelectedRoute.Alias carries the requested model name
	assert.Equal(t, "upstream-normalized", selected.UpstreamModel)
}

func TestSelectRouteUnit_EmptyResult(t *testing.T) {
	const group, alias = "empty-group", "empty-model"

	cleanup := withRouteUnitFixture(t, []*Channel{}, group, alias, []ChannelModelRoute{})
	defer cleanup()

	rnd := rand.New(rand.NewPCG(1000, 0))
	selected, err := SelectRouteUnit(group, alias, "", 0, nil, 0, rnd)
	require.NoError(t, err)
	assert.Nil(t, selected)
}

// TestSelectRouteUnitAttachesStatsHandleWithRouteIdentity pins the attribution
// root: the stats handle must be keyed by the route row's own upstream model,
// captured at selection time. Adaptors (aws, baidu_v2, claude, deepseek) rewrite
// RelayInfo.UpstreamModelName mid-flight, so deriving the key later would
// attribute samples to a route unit that was never selected.
func TestSelectRouteUnitAttachesStatsHandleWithRouteIdentity(t *testing.T) {
	const group, alias = "stats-group", "stats-alias"

	ch := testRouteChannel(7001, false, []string{"sk-1"}, nil)
	routes := []ChannelModelRoute{
		testRoute(1, 7001, 0, alias, "upstream-actual", 100),
	}
	cleanup := withRouteUnitFixture(t, []*Channel{ch}, group, alias, routes)
	defer cleanup()
	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	selected, err := SelectRouteUnit(group, alias, "", 0, nil, 0, rand.New(rand.NewPCG(41, 41)))
	require.NoError(t, err)
	require.NotNil(t, selected)
	require.NotNil(t, selected.StatsHandle, "a selected route must carry a stats handle")

	// The handle must be the very same one a lookup by route identity returns.
	want := routestats.GetOrCreateHandle(routestats.RouteKey{
		PublicModelAlias: alias,
		ChannelID:        7001,
		KeyIndex:         0,
		UpstreamModel:    "upstream-actual",
	})
	assert.Same(t, want.State(), selected.StatsHandle.State(),
		"handle must be keyed by the route row identity captured at selection time")

	// Recording through the selected route must land on that same state.
	selected.StatsHandle.ObserveSuccess(routestats.SuccessObservation)
	assert.Equal(t, 1, want.Snapshot().SampleCount)
}

// TestSelectedRouteFromChannelHasNoStatsHandle pins the guard for a channel that
// owns no route row for the alias: there is no route unit to charge, so recording
// must stay a no-op rather than inventing an identity from the alias.
func TestSelectedRouteFromChannelHasNoStatsHandle(t *testing.T) {
	ch := testRouteChannel(7002, false, []string{"sk-1"}, nil)

	route, err := SelectedRouteFromChannel(ch, "some-alias", "default")
	require.NoError(t, err)
	require.NotNil(t, route)

	assert.Nil(t, route.StatsHandle, "locked-channel replay must leave recording as a no-op")
	assert.Equal(t, 0, route.RouteId)
}

// TestSelectedRouteFromChannelAttributesRealRoute covers the affinity and
// specific-channel paths. They bypass weighted random selection but still serve a
// real route unit, so their samples must land on that unit -- keyed by the route
// row's upstream model, not by the requested alias.
func TestSelectedRouteFromChannelAttributesRealRoute(t *testing.T) {
	const group, alias = "affinity-group", "affinity-alias"

	ch := testRouteChannel(7003, false, []string{"sk-1"}, nil)
	routes := []ChannelModelRoute{
		testRoute(1, 7003, 0, alias, "upstream-affinity", 100),
	}
	cleanup := withRouteUnitFixture(t, []*Channel{ch}, group, alias, routes)
	defer cleanup()

	route, err := SelectedRouteFromChannel(ch, alias, group)
	require.NoError(t, err)
	require.NotNil(t, route)

	assert.Equal(t, group, route.Group)
	assert.Equal(t, "upstream-affinity", route.UpstreamModel,
		"upstream must come from the route row, not from the requested alias")
	require.NotNil(t, route.StatsHandle, "a channel that owns a route row must be attributable")

	want := routestats.GetOrCreateHandle(routestats.RouteKey{
		PublicModelAlias: alias,
		ChannelID:        7003,
		KeyIndex:         0,
		UpstreamModel:    "upstream-affinity",
	})
	assert.Same(t, want.State(), route.StatsHandle.State())
}

// TestSelectedRouteBypassPathsSkipShareWindow pins the post-retirement
// contract: the bypass paths (channel affinity, specific channel, locked
// replay) attribute outcomes to the route unit's EWMA handle, but they no
// longer feed the share window. A channel probe is deliberately not one of
// them: it dials upstream inventory, not an alias route. The share-deficit
// correction was retired with the old scorer, so no selection path records
// opportunities; the window stays empty unless something explicitly
// RecordSelections into it (the routestats package's own tests and the admin
// audit do).
func TestSelectedRouteBypassPathsSkipShareWindow(t *testing.T) {
	const group, alias = "probe-group", "probe-alias"

	withRouteStats(t, nil)
	ch := testRouteChannel(7004, false, []string{"sk-1"}, nil)
	cleanup := withRouteUnitFixture(t, []*Channel{ch}, group, alias, []ChannelModelRoute{
		testRoute(1, 7004, 0, alias, "upstream-probe", 100),
	})
	defer cleanup()

	pool := routestats.PoolKey{PublicModelAlias: alias}
	id := routestats.RouteID{ChannelID: 7004, KeyIndex: 0, UpstreamModel: "upstream-probe"}
	targets := map[routestats.RouteID]float64{id: 1.0}
	cfg := routestats.GetRouteStatsSetting()

	served, err := SelectedRouteFromChannel(ch, alias, group)
	require.NoError(t, err)
	require.NotNil(t, served.StatsHandle, "a bypass path still produces EWMA signal for the route")
	assert.Zero(t, routestats.Corrections(pool, targets, cfg)[id].Opportunities,
		"the retired correction bookkeeping is not fed by any selection path")
	assert.Zero(t, routestats.Corrections(pool, targets, cfg)[id].Selections)
}

// TestSelectedRouteForChannelProbeMapsWithoutBilling pins the ownership
// boundary of a channel test: it dials the upstream model the alias route maps
// this channel to (legacy installs keep mapping sources in the channel's model
// list), but it never resolves route pricing and never creates an attribution
// handle — the test neither bills nor reports traffic.
func TestSelectedRouteForChannelProbeMapsWithoutBilling(t *testing.T) {
	const group, alias = "probe-group", "gpt-inventory"

	withRouteStats(t, nil)
	ch := testRouteChannel(7005, false, []string{"sk-1"}, nil)
	cleanup := withRouteUnitFixture(t, []*Channel{ch}, group, alias, []ChannelModelRoute{
		testRoute(3, 7005, 0, alias, "gpt-inventory-2026", 100),
	})
	defer cleanup()

	// Give the route member a pricing contract so a probe that fell back to
	// selectedRouteFromChannel would return it and fail the zero assertion.
	pricingID := 42
	channelSyncLock.Lock()
	for i := range alias2routes[alias] {
		if alias2routes[alias][i].channelId == 7005 {
			alias2routes[alias][i].pricingId = pricingID
		}
	}
	for _, layer := range aliasLayersByAlias[alias] {
		members := aliasMembersByLayer[layer.Id]
		for i := range members {
			if members[i].ChannelId == 7005 {
				members[i].PricingId = &pricingID
			}
		}
		aliasMembersByLayer[layer.Id] = members
	}
	channelSyncLock.Unlock()

	probe, err := SelectedRouteForChannelProbe(ch, alias, group)
	require.NoError(t, err)
	require.NotNil(t, probe)
	assert.Equal(t, "gpt-inventory-2026", probe.UpstreamModel,
		"the test must dial the model the alias route maps this channel to")
	assert.Zero(t, probe.PricingId, "a channel test never resolves route pricing")
	assert.Zero(t, probe.RouteId)
	assert.Nil(t, probe.StatsHandle)
	assert.Equal(t, "sk-1", probe.Key)

	raw, err := SelectedRouteForChannelProbe(ch, "plain-inventory", group)
	require.NoError(t, err)
	require.NotNil(t, raw)
	assert.Equal(t, "plain-inventory", raw.UpstreamModel,
		"an inventory name with no route member is dialed as-is")
}

// TestSelectedRouteFromChannelBuildsFullRouteForLockedReplay covers the locked-channel
// replay path in its multi-key shape, which is where a partially-built route is
// most damaging.
//
// A locked replay does not run a weighted draw — the channel is already decided —
// but the relay loop consumes the result exactly like a selected route: it reads
// Channel, Key, KeyIndex and UpstreamModel to build the upstream request, and
// StatsHandle to attribute the outcome. So "no draw" must not mean "no identity":
// the returned SelectedRoute has to be complete and consistent, with the key
// index it actually picked matching the route row whose upstream model it
// reports. Deriving upstream from the requested alias instead would charge a
// route unit that never served, and returning a zero RouteId would silently drop
// the replay out of attribution entirely.
func TestSelectedRouteFromChannelBuildsFullRouteForLockedReplay(t *testing.T) {
	const group, alias = "locked-group", "locked-alias"

	// Key 0 is disabled, so the only usable unit is key 1 — the route row whose
	// upstream model differs from both the alias and key 0's upstream.
	ch := testRouteChannel(7101, true, []string{"sk-key0", "sk-key1"},
		map[int]int{0: common.ChannelStatusManuallyDisabled, 1: common.ChannelStatusEnabled})
	ch.ChannelInfo.MultiKeySize = 2
	ch.ChannelInfo.MultiKeyMode = constant.MultiKeyModeRandom

	cleanup := withRouteUnitFixture(t, []*Channel{ch}, group, alias, []ChannelModelRoute{
		testRoute(11, 7101, 0, alias, "upstream-key0", 100),
		testRoute(12, 7101, 1, alias, "upstream-key1", 100),
	})
	defer cleanup()

	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	route, err := SelectedRouteFromChannel(ch, alias, group)
	require.NoError(t, err)
	require.NotNil(t, route)

	// Every field the relay loop reads must be populated and mutually consistent.
	assert.Equal(t, 12, route.RouteId, "the replay must name the route row it served")
	assert.Equal(t, group, route.Group, "group comes from the route row, not from the request")
	assert.Equal(t, alias, route.Alias)
	assert.Same(t, ch, route.Channel)
	assert.Equal(t, 7101, route.ChannelId)
	assert.Equal(t, 1, route.KeyIndex, "the disabled key index must not be replayed")
	assert.Equal(t, `"sk-key1"`, route.Key, "the key must be the one at the selected index")
	assert.Equal(t, "upstream-key1", route.UpstreamModel,
		"upstream must come from the selected key's route row, not the alias or a sibling key")
	require.NotNil(t, route.StatsHandle, "a replay serving a real route unit must be attributable")

	// The handle must be the one keyed by that exact route identity, so a sample
	// recorded through the replay lands on the unit that served it.
	want := routestats.GetOrCreateHandle(routestats.RouteKey{
		PublicModelAlias: alias,
		ChannelID:        7101,
		KeyIndex:         1,
		UpstreamModel:    "upstream-key1",
	})
	assert.Same(t, want.State(), route.StatsHandle.State())

	// And it must not be the sibling key's handle, which is the mistake a
	// channel-keyed identity would make.
	sibling := routestats.GetOrCreateHandle(routestats.RouteKey{
		PublicModelAlias: alias,
		ChannelID:        7101,
		KeyIndex:         0,
		UpstreamModel:    "upstream-key0",
	})
	route.StatsHandle.ObserveSuccess(routestats.SuccessObservation)
	assert.Equal(t, 1, want.Snapshot().SampleCount)
	assert.Zero(t, sibling.Snapshot().SampleCount,
		"the sibling route unit on the same channel must be untouched")
}

// TestPriorityTierDescentByRetry pins the tier order: retry indexes the
// distinct channel priorities of the eligible pool, descending — attempt 0
// starts at the top tier and every retry drops one tier.
func TestPriorityTierDescentByRetry(t *testing.T) {
	const group, alias = "ptier-group", "ptier-model"

	top := testRouteChannelAtPriority(8401, 10, []string{"sk-top"})
	mid := testRouteChannelAtPriority(8402, 5, []string{"sk-mid"})
	bottom := testRouteChannelAtPriority(8403, 0, []string{"sk-low"})
	cleanup := withRouteUnitFixture(t, []*Channel{top, mid, bottom}, group, alias, []ChannelModelRoute{
		testRoute(1, 8401, 0, alias, "up-top", 100),
		testRoute(2, 8402, 0, alias, "up-mid", 100),
		testRoute(3, 8403, 0, alias, "up-low", 100),
	})
	defer cleanup()

	withUnitHealthDB(t)
	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	expectChannel := func(retry int, wantChannel int) {
		t.Helper()
		selected, err := SelectRouteUnit(group, alias, "", retry, nil, 0, rand.New(rand.NewPCG(uint64(retry)+1, 3)))
		require.NoError(t, err)
		require.NotNil(t, selected)
		assert.Equal(t, wantChannel, selected.ChannelId, "retry %d must land on tier of channel %d", retry, wantChannel)
	}
	expectChannel(0, 8401)
	expectChannel(1, 8402)
	expectChannel(2, 8403)
}

// TestPriorityRetryClampsToLowestTier pins the clamp: retries beyond the last
// tier keep serving from the lowest tier instead of failing the model.
func TestPriorityRetryClampsToLowestTier(t *testing.T) {
	const group, alias = "ptierc-group", "ptierc-model"

	top := testRouteChannelAtPriority(8411, 10, []string{"sk-top"})
	bottom := testRouteChannelAtPriority(8412, 0, []string{"sk-low"})
	cleanup := withRouteUnitFixture(t, []*Channel{top, bottom}, group, alias, []ChannelModelRoute{
		testRoute(1, 8411, 0, alias, "up-top", 100),
		testRoute(2, 8412, 0, alias, "up-low", 100),
	})
	defer cleanup()

	withUnitHealthDB(t)
	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	for _, retry := range []int{2, 9, 100} {
		selected, err := SelectRouteUnit(group, alias, "", retry, nil, 0, rand.New(rand.NewPCG(uint64(retry), 5)))
		require.NoError(t, err)
		require.NotNil(t, selected)
		assert.Equal(t, 8412, selected.ChannelId, "retry %d must clamp to the lowest tier", retry)
	}
}

// TestPriorityWeightedShareWithinTier pins the in-tier distribution: same
// priority, weights split the tier's traffic by static weight (30:10 → 75:25).
func TestPriorityWeightedShareWithinTier(t *testing.T) {
	const group, alias = "pw-group", "pw-model"

	heavy := testRouteChannelAtPriority(8421, 5, []string{"sk-heavy"})
	light := testRouteChannelAtPriority(8422, 5, []string{"sk-light"})
	cleanup := withRouteUnitFixture(t, []*Channel{heavy, light}, group, alias, []ChannelModelRoute{
		testRoute(1, 8421, 0, alias, "up-heavy", 30),
		testRoute(2, 8422, 0, alias, "up-light", 10),
	})
	defer cleanup()

	withUnitHealthDB(t)
	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	const draws = 10000
	counts := drawShares(t, group, alias, draws, 0x5EED)
	// routingBaseWeight adds the +1 selectable floor: 31:11 ≈ 73.8%:26.2%.
	assert.InDelta(t, draws*31/42, counts[8421], draws/20,
		"weight 30 must take ~75%% of the tier, got %.2f%%", 100*float64(counts[8421])/draws)
}

// TestPriorityZeroWeightStaysSelectable pins the +1 floor: a weight-0 route in
// a weighted tier keeps the smallest share instead of vanishing.
func TestPriorityZeroWeightStaysSelectable(t *testing.T) {
	const group, alias = "pw0-group", "pw0-model"

	weighted := testRouteChannelAtPriority(8431, 5, []string{"sk-w"})
	zero := testRouteChannelAtPriority(8432, 5, []string{"sk-z"})
	cleanup := withRouteUnitFixture(t, []*Channel{weighted, zero}, group, alias, []ChannelModelRoute{
		testRoute(1, 8431, 0, alias, "up-w", 100),
		testRoute(2, 8432, 0, alias, "up-z", 0),
	})
	defer cleanup()

	withUnitHealthDB(t)
	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	const draws = 4000
	counts := drawShares(t, group, alias, draws, 0x0F00)
	assert.Greater(t, counts[8432], 0,
		"the weight-0 route must stay selectable at the floor share")
	// 101:1 ≈ 1%: the zero-weight route gets about draws/102.
	assert.InDelta(t, draws/102, counts[8432], 120,
		"the zero-weight route keeps the floor share, got %d", counts[8432])
}

// TestPriorityLowerTierServesWhenTopTierIsCooling pins that tiers are computed
// over the HEALTHY pool: a cooling top-tier unit cannot wedge the model — the
// next tier serves at retry 0 until the cooldown expires.
func TestPriorityLowerTierServesWhenTopTierIsCooling(t *testing.T) {
	const group, alias = "ptiercool-group", "ptiercool-model"

	top := testRouteChannelAtPriority(8441, 10, []string{"sk-top"})
	bottom := testRouteChannelAtPriority(8442, 5, []string{"sk-low"})
	cleanup := withRouteUnitFixture(t, []*Channel{top, bottom}, group, alias, []ChannelModelRoute{
		testRoute(1, 8441, 0, alias, "up-top", 100),
		testRoute(2, 8442, 0, alias, "up-low", 100),
	})
	defer cleanup()

	withUnitHealthDB(t)
	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	// Pin the clock so the cooling window is deterministic.
	base := time.Unix(0, 0)
	prevNow := ChannelHealthNow
	ChannelHealthNow = func() time.Time { return base }
	t.Cleanup(func() { ChannelHealthNow = prevNow })

	seedUnitHealthRow(t, &ChannelModelHealth{
		ChannelId: 8441, KeyIndex: 0, Model: alias,
		State: "healthy", Version: 1, EwmaScore: 1.0,
		CooldownUntilMs: 60000, LastCoolingOutcome: -1,
	})

	for range 5 {
		selected, err := SelectRouteUnit(group, alias, "", 0, nil, 0, rand.New(rand.NewPCG(0xC0, 1)))
		require.NoError(t, err)
		require.NotNil(t, selected)
		assert.Equal(t, 8442, selected.ChannelId,
			"with the top tier cooling, the next tier serves at retry 0")
	}
}

// TestPriorityAllCoolingReturnsNoRoute pins the terminal arm: when every unit
// of the pool is inside a live cooldown, selection returns no candidate — the
// relay loop's failover budget then waits out MinCooldownRemainingForModel
// instead of dialing anything.
func TestPriorityAllCoolingReturnsNoRoute(t *testing.T) {
	const group, alias = "pallcool-group", "pallcool-model"

	chA := testRouteChannelAtPriority(8451, 10, []string{"sk-a"})
	chB := testRouteChannelAtPriority(8452, 5, []string{"sk-b"})
	cleanup := withRouteUnitFixture(t, []*Channel{chA, chB}, group, alias, []ChannelModelRoute{
		testRoute(1, 8451, 0, alias, "up-a", 100),
		testRoute(2, 8452, 0, alias, "up-b", 100),
	})
	defer cleanup()

	withUnitHealthDB(t)
	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	base := time.Unix(0, 0)
	prevNow := ChannelHealthNow
	ChannelHealthNow = func() time.Time { return base }
	t.Cleanup(func() { ChannelHealthNow = prevNow })

	seedUnitHealthRow(t, &ChannelModelHealth{
		ChannelId: 8451, KeyIndex: 0, Model: alias,
		State: "healthy", Version: 1, EwmaScore: 1.0,
		CooldownUntilMs: 5000, LastCoolingOutcome: -1,
	})
	seedUnitHealthRow(t, &ChannelModelHealth{
		ChannelId: 8452, KeyIndex: 0, Model: alias,
		State: "healthy", Version: 1, EwmaScore: 1.0,
		CooldownUntilMs: 3000, LastCoolingOutcome: -1,
	})

	selected, err := SelectRouteUnit(group, alias, "", 0, nil, 0, nil)
	require.NoError(t, err)
	assert.Nil(t, selected, "an all-cooling pool must yield no candidate")
}

// TestEqualWeightsSplitUniformly pins the baseline distribution: equal
// priorities and equal weights split the pool evenly (the routingBaseWeight
// +1 offset cancels out on equal weights).
func TestEqualWeightsSplitUniformly(t *testing.T) {
	const group, alias = "punif-group", "punif-model"

	chA := testRouteChannelAtPriority(8331, 0, []string{"sk-a"})
	chB := testRouteChannelAtPriority(8332, 0, []string{"sk-b"})
	chC := testRouteChannelAtPriority(8333, 0, []string{"sk-c"})
	chD := testRouteChannelAtPriority(8334, 0, []string{"sk-d"})
	cleanup := withRouteUnitFixture(t, []*Channel{chA, chB, chC, chD}, group, alias, []ChannelModelRoute{
		testRoute(1, 8331, 0, alias, "up-a", 100),
		testRoute(2, 8332, 0, alias, "up-b", 100),
		testRoute(3, 8333, 0, alias, "up-c", 100),
		testRoute(4, 8334, 0, alias, "up-d", 100),
	})
	defer cleanup()

	withUnitHealthDB(t)
	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	counts := drawShares(t, group, alias, 4000, 0xA2C03)
	for _, id := range []int{8331, 8332, 8333, 8334} {
		assert.InDelta(t, 1000, counts[id], 150,
			"four equal candidates must each take 1/4, got %d for %d", counts[id], id)
	}
}

// TestSelectorDeterministicUnderSeed pins that selection consumes randomness
// only through the injected source: identical seeds must produce identical
// selection sequences, so distribution tests stay reproducible.
func TestSelectorDeterministicUnderSeed(t *testing.T) {
	const group, alias = "pdet-group", "pdet-model"

	chA := testRouteChannelAtPriority(8321, 0, []string{"sk-a"})
	chB := testRouteChannelAtPriority(8322, 0, []string{"sk-b"})
	cleanup := withRouteUnitFixture(t, []*Channel{chA, chB}, group, alias, []ChannelModelRoute{
		testRoute(1, 8321, 0, alias, "up-a", 100),
		testRoute(2, 8322, 0, alias, "up-b", 40),
	})
	defer cleanup()

	withUnitHealthDB(t)
	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	run := func() []int {
		rnd := rand.New(rand.NewPCG(0x51EE, 7))
		ids := make([]int, 0, 50)
		for range 50 {
			selected, err := SelectRouteUnit(group, alias, "", 0, nil, 0, rnd)
			require.NoError(t, err)
			require.NotNil(t, selected)
			ids = append(ids, selected.ChannelId)
		}
		return ids
	}
	assert.Equal(t, run(), run(), "same seed must reproduce the same selection sequence")
}
