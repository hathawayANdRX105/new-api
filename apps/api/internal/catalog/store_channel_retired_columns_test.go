package channel

import (
	"testing"

	ratio_setting "github.com/QuantumNous/new-api/internal/catalog/configure_ratio"
	"github.com/QuantumNous/new-api/internal/catalog/routestats"
	"github.com/QuantumNous/new-api/internal/common"
	"github.com/QuantumNous/new-api/internal/common/dbx"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// withRetiredColumnDB installs a database migrated from the current structs.
// The retirement removes only the two abilities columns, so any query still
// ordering by one fails with "no such column". channels.priority and
// channels.weight are declared again by the struct, so AutoMigrate owns them
// here just as it does in production.
func withRetiredColumnDB(t *testing.T) *gorm.DB {
	t.Helper()

	previousDB := dbx.DB
	previousMain := common.MainDatabaseType()
	previousLog := common.LogDatabaseType()
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	dbx.InitColumns()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&Channel{}, &Ability{}, &ChannelModelRoute{}, &ChannelModelRouting{}))
	dbx.DB = db

	t.Cleanup(func() {
		dbx.DB = previousDB
		common.SetDatabaseTypes(previousMain, previousLog)
		dbx.InitColumns()
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

// TestSearchTagsOnSchemaWithoutLegacyColumns is the regression gate for the tag
// mode admin channel list. SearchTags used to default its subquery order to
// "priority desc"; the weight columns are dropped by the migration, so on every
// migrated database the endpoint failed outright. The order is now the one the
// rest of the admin list already uses, so there is nothing left to order by
// that can vanish. channels.priority and channels.weight are live scheduling
// columns again (the struct declares them); abilities.* stays retired.
func TestSearchTagsOnSchemaWithoutLegacyColumns(t *testing.T) {
	db := withRetiredColumnDB(t)

	require.True(t, db.Migrator().HasColumn(&Channel{}, "weight"),
		"channels.weight is a live channel-level default again")

	tagA, tagB := "team-a", "team-b"
	require.NoError(t, db.Create(&Channel{
		Id: 7301, Type: 1, Name: "tagged-alpha", Key: "sk-a", Models: "gpt-4",
		Group: "default", Tag: &tagA, Status: common.ChannelStatusEnabled,
	}).Error)
	require.NoError(t, db.Create(&Channel{
		Id: 7302, Type: 1, Name: "tagged-beta", Key: "sk-b", Models: "gpt-4",
		Group: "default", Tag: &tagB, Status: common.ChannelStatusEnabled,
	}).Error)

	tags, err := SearchTags("tagged", "default", "gpt-4")
	require.NoError(t, err, "SearchTags must not order by a retired column")
	found := make(map[string]bool, len(tags))
	for _, tag := range tags {
		if tag != nil {
			found[*tag] = true
		}
	}
	assert.True(t, found[tagA], "tag %q must be listed", tagA)
	assert.True(t, found[tagB], "tag %q must be listed", tagB)
}

// TestGetActiveRouteStatsPoolKeysWithoutMemoryCache is the regression gate for
// the hourly sweep. alias2routes is only built by InitChannelCache, which
// early-returns when the memory cache is disabled — the default. Returning nil
// there made SweepSharePools read "keep nothing" and delete every share pool
// once an hour, discarding all correction history.
func TestGetActiveRouteStatsPoolKeysWithoutMemoryCache(t *testing.T) {
	db := withRetiredColumnDB(t)

	prevMemoryCache := common.MemoryCacheEnabled
	prevAliasRoutes := alias2routes
	common.MemoryCacheEnabled = false
	channelSyncLock.Lock()
	alias2routes = nil
	channelSyncLock.Unlock()
	t.Cleanup(func() {
		common.MemoryCacheEnabled = prevMemoryCache
		channelSyncLock.Lock()
		alias2routes = prevAliasRoutes
		channelSyncLock.Unlock()
	})

	require.NoError(t, db.Create(&ChannelModelRoute{
		Id: 1, PublicModelAlias: "gpt-4", ChannelId: 7401,
		KeyIndex: 0, UpstreamModel: "gpt-4", StaticWeight: 100, Enabled: true,
	}).Error)
	require.NoError(t, db.Create(&ChannelModelRoute{
		Id: 2, PublicModelAlias: "gpt-4", ChannelId: 7402,
		KeyIndex: 0, UpstreamModel: "gpt-4", StaticWeight: 100, Enabled: true,
	}).Error)
	require.NoError(t, db.Create(&ChannelModelRoute{
		Id: 3, PublicModelAlias: "retired", ChannelId: 7401,
		KeyIndex: 0, UpstreamModel: "retired", StaticWeight: 100, Enabled: false,
	}).Error)

	keep := GetActiveRouteStatsPoolKeys()
	require.NotNil(t, keep, "a live route table must never read as an unknown keep set")
	assert.Contains(t, keep, routestats.PoolKey{PublicModelAlias: "gpt-4"})
	assert.NotContains(t, keep, routestats.PoolKey{PublicModelAlias: "retired"},
		"a disabled route unit backs no live pool")

	// The consumer's half of the contract: a pool backed by a live route survives
	// the sweep that used to wipe it.
	routestats.ResetShares()
	t.Cleanup(routestats.ResetShares)
	cfg := routestats.DefaultRouteStatsSetting()
	live := routestats.PoolKey{PublicModelAlias: "gpt-4"}
	orphan := routestats.PoolKey{PublicModelAlias: "retired"}
	selected := routestats.RouteID{ChannelID: 7401, KeyIndex: 0, UpstreamModel: "gpt-4"}
	targets := map[routestats.RouteID]float64{selected: 1.0}
	routestats.RecordSelection(live, selected, targets, cfg)
	routestats.RecordSelection(orphan, selected, targets, cfg)
	require.Equal(t, 2, routestats.SharePoolCount())

	assert.Equal(t, 1, routestats.SweepSharePools(GetActiveRouteStatsPoolKeys()),
		"only the pool with no live route may be evicted")
	assert.Equal(t, 1, routestats.SharePoolCount())
	assert.Equal(t, 1, routestats.Corrections(live, targets, cfg)[selected].Opportunities,
		"the live pool must keep its share history")
}

// TestSaveAliasRouteConfigInvalidatesSelectionIndex is the regression gate for
// the alias route editor, the admin write that owns route weights and member
// enablement. Selection reads alias2routes, which only InitChannelCache
// rebuilds, so a save that skipped invalidation would return 200 while traffic
// kept following the old weights — and a member disabled in the editor would
// keep serving until the next sync tick.
func TestSaveAliasRouteConfigInvalidatesSelectionIndex(t *testing.T) {
	db := withRetiredColumnDB(t)
	require.NoError(t, db.AutoMigrate(
		&ModelAliasProfile{}, &ModelAliasRouteLayer{}, &ModelAliasRouteMember{}, &ModelAliasRoutePricing{},
		&ChannelModelDisabled{}, &ModelAliasDispatchPolicy{}, &ModelAliasContextRoute{},
		&GatewayConfigRevision{}, &GatewayConfigOutbox{},
	))
	require.NoError(t, InitializeGatewayConfigRevision())

	// The editor validates visible groups against the live ratio map.
	prevGroupRatios := ratio_setting.GroupRatio2JSONString()
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1}`))
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(prevGroupRatios))
	})

	prevMemoryCache := common.MemoryCacheEnabled
	prevGroups := group2model2channels
	prevIDM := channelsIDM
	prevAliasRoutes := alias2routes
	prevAliasLayers := aliasLayersByAlias
	prevAliasMembers := aliasMembersByLayer
	prevAliasPricings := aliasRoutePricingByID
	common.MemoryCacheEnabled = true
	t.Cleanup(func() {
		common.MemoryCacheEnabled = prevMemoryCache
		channelSyncLock.Lock()
		group2model2channels = prevGroups
		channelsIDM = prevIDM
		alias2routes = prevAliasRoutes
		aliasLayersByAlias = prevAliasLayers
		aliasMembersByLayer = prevAliasMembers
		aliasRoutePricingByID = prevAliasPricings
		channelSyncLock.Unlock()
	})

	require.NoError(t, db.Create(&Channel{
		Id: 7501, Type: 1, Name: "route-unit-cache", Key: "sk-c", Models: "gpt-4",
		Group: "default", Status: common.ChannelStatusEnabled,
	}).Error)

	save := func(weight int, enabled bool) {
		t.Helper()
		require.NoError(t, SaveAliasRouteConfig(AliasRouteConfigInput{
			Alias:         "gpt-4",
			VisibleGroups: []string{"default"},
			Layers: []AliasRouteLayerInput{{
				Kind: "all", Enabled: true,
				Members: []AliasRouteMemberInput{{
					ChannelId: 7501, KeyIndex: 0, UpstreamModel: "gpt-4",
					Weight: &weight, Enabled: enabled,
				}},
			}},
		}))
	}

	save(100, true)
	channelSyncLock.RLock()
	initial := getCandidatesFromCache("default", "gpt-4")
	channelSyncLock.RUnlock()
	require.Len(t, initial, 1, "the saved member must be visible to selection")
	require.Equal(t, 100, initial[0].staticWeight)

	save(250, true)
	channelSyncLock.RLock()
	reweighted := getCandidatesFromCache("default", "gpt-4")
	channelSyncLock.RUnlock()
	require.Len(t, reweighted, 1)
	assert.Equal(t, 250, reweighted[0].staticWeight,
		"a weight change must reach the in-memory index without waiting for a sync tick")

	save(250, false)
	channelSyncLock.RLock()
	afterDisable := getCandidatesFromCache("default", "gpt-4")
	channelSyncLock.RUnlock()
	assert.Empty(t, afterDisable,
		"a disabled member must disappear from selection immediately")
}
