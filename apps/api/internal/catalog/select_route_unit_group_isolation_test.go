package channel

import (
	"errors"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/internal/common"
	"github.com/QuantumNous/new-api/internal/common/dbx"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Group isolation is the one property of this scheduler whose failure is a
// security incident rather than a performance regression: a user reaching a
// channel their group does not grant is data leaving the boundary the operator
// paid for. Route units are no longer keyed by group, so nothing in the route
// table itself constrains who may use one — the constraint moved to selection,
// and these tests are what hold it there.
//
// The fixture builds the real cache state InitChannelCache would produce, then
// drives the real selector end to end. Both cache modes are exercised, because
// eligibility is resolved from group2model2channels when the memory cache is on
// and straight from abilities when it is off, and a divergence between the two is
// exactly how an isolation bug would hide in production.

// withGroupIsolationRouteDB installs a scratch database plus the cache globals, and
// restores everything afterwards.
func withGroupIsolationRouteDB(t *testing.T) *gorm.DB {
	t.Helper()

	prevDB := dbx.DB
	prevMain := common.MainDatabaseType()
	prevLog := common.LogDatabaseType()
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	dbx.InitColumns()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&Channel{}, &Ability{}, &ChannelModelRoute{}, &ChannelModelHealth{},
		&ModelAliasProfile{}, &ModelAliasRouteLayer{}, &ModelAliasRouteMember{}, &ModelAliasRoutePricing{},
		&ModelAliasDispatchPolicy{}, &ModelAliasContextRoute{},
		&ChannelModelDisabled{}, &ChannelModelRouting{},
		&GatewayConfigRevision{}, &GatewayConfigOutbox{},
	))
	dbx.DB = db
	require.NoError(t, InitializeGatewayConfigRevision())

	prevMemoryCache := common.MemoryCacheEnabled
	prevGroups := group2model2channels
	prevIDM := channelsIDM
	prevAliasRoutes := alias2routes
	prevAliasLayers := aliasLayersByAlias
	prevAliasMembers := aliasMembersByLayer
	prevAliasPricings := aliasRoutePricingByID

	ClearUnitHealthCache()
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
		dbx.DB = prevDB
		common.SetDatabaseTypes(prevMain, prevLog)
		dbx.InitColumns()
		ClearUnitHealthCache()
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

// seedGroupIsolationChannel writes one channel and the alias side channel sync
// would provision for it: the alias profile (created with the alias's own
// visible groups and never overwritten), its catch-all layer, a route member,
// and the ability rows derived from that profile. A channel's group list is not
// part of the boundary: groups are assigned on the alias only.
func seedGroupIsolationChannel(t *testing.T, db *gorm.DB, id int, groups []string, alias string) {
	t.Helper()

	groupCSV := strings.Join(groups, ",")
	require.NoError(t, db.Create(&Channel{
		Id: id, Type: 1, Name: "iso-channel", Key: "sk-iso",
		Models: alias, Group: groupCSV, Status: common.ChannelStatusEnabled,
	}).Error)

	var profile ModelAliasProfile
	err := db.Where("alias = ?", alias).Take(&profile).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		profile = ModelAliasProfile{
			Alias: alias, VisibleGroups: groupCSV, UpdatedAt: common.GetTimestamp(),
		}
		require.NoError(t, db.Create(&profile).Error)
	} else {
		require.NoError(t, err)
	}

	var layer ModelAliasRouteLayer
	err = db.Where("alias = ? AND kind = ?", alias, "all").Order("sort_order ASC, id ASC").Take(&layer).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		layer = ModelAliasRouteLayer{Alias: alias, Kind: "all", Enabled: true}
		require.NoError(t, db.Create(&layer).Error)
	} else {
		require.NoError(t, err)
	}

	require.NoError(t, db.Create(&ModelAliasRouteMember{
		LayerId: layer.Id, ChannelId: id, KeyIndex: 0, UpstreamModel: alias, Enabled: true,
	}).Error)
	// Shadow bookkeeping row: selection reads the member, not this table.
	require.NoError(t, db.Create(&ChannelModelRoute{
		PublicModelAlias: alias, ChannelId: id, KeyIndex: 0,
		UpstreamModel: alias, StaticWeight: 100, Enabled: true,
	}).Error)

	// Derive the ability rows exactly as the channel sync does, so the fixture
	// cannot drift from the visibility rule under test.
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		return rebuildAliasAbilitiesForAliasWithTx(tx, alias)
	}))
}

// selectManyChannelIDs drives the real selector repeatedly and returns the set of
// channel ids it handed out. Repetition matters: the draw is weighted-random, so a
// single call could miss a leaking channel by chance.
func selectManyChannelIDs(t *testing.T, group, alias string, draws int) map[int]int {
	t.Helper()
	rnd := rand.New(rand.NewPCG(20260910, 7))
	seen := make(map[int]int)
	for range draws {
		route, err := SelectRouteUnit(group, alias, "", 0, nil, 0, rnd)
		require.NoError(t, err)
		if route == nil {
			seen[0]++
			continue
		}
		seen[route.ChannelId]++
	}
	return seen
}

// TestGroupIsolationFollowsAliasVisibility pins where the group boundary lives
// after the alias cutover. The alias is the public model entity: every group in
// its visible_groups may reach every enabled member, and a member's own channel
// group list never narrows that. Groups exist on the alias only.
func TestGroupIsolationFollowsAliasVisibility(t *testing.T) {
	const alias = "iso-model"
	for _, memoryCache := range []bool{true, false} {
		name := "memory-cache"
		if !memoryCache {
			name = "db-path"
		}
		t.Run(name, func(t *testing.T) {
			db := withGroupIsolationRouteDB(t)
			seedGroupIsolationChannel(t, db, 8101, []string{"default", "vip"}, alias)
			seedGroupIsolationChannel(t, db, 8102, []string{"vip"}, alias)

			common.MemoryCacheEnabled = memoryCache
			InitChannelCache()
			if !memoryCache {
				// InitChannelCache early-returns with the cache off; the selector
				// must then resolve layers and eligibility from the database.
				channelSyncLock.Lock()
				group2model2channels = nil
				alias2routes = nil
				aliasLayersByAlias = nil
				aliasMembersByLayer = nil
				channelsIDM = map[int]*Channel{}
				var channels []*Channel
				require.NoError(t, db.Find(&channels).Error)
				for _, ch := range channels {
					channelsIDM[ch.Id] = ch
				}
				channelSyncLock.Unlock()
			}

			defaultSeen := selectManyChannelIDs(t, "default", alias, 60)
			vipSeen := selectManyChannelIDs(t, "vip", alias, 60)
			assert.Contains(t, vipSeen, 8101)
			assert.Contains(t, vipSeen, 8102)
			assert.Contains(t, defaultSeen, 8101)
			assert.Contains(t, defaultSeen, 8102,
				"alias-owned visibility grants every member to every visible group; "+
					"a channel group list must not narrow it")
		})
	}
}

// TestDisabledAliasGrantsNoAbilities pins the alias status switch: a disabled
// alias must revoke every ability row, so no group can select it.
func TestDisabledAliasGrantsNoAbilities(t *testing.T) {
	const alias = "iso-model"
	db := withGroupIsolationRouteDB(t)
	seedGroupIsolationChannel(t, db, 8401, []string{"default"}, alias)

	// Positive control: the fixture must grant the row before the switch flips,
	// otherwise the zero-count assertion below would pass for the wrong reason.
	var granted int64
	require.NoError(t, db.Model(&Ability{}).Where("model = ? AND enabled = ?", alias, true).Count(&granted).Error)
	require.NotZero(t, granted, "seed must grant an enabled ability row")

	require.NoError(t, db.Model(&ModelAliasProfile{}).Where("alias = ?", alias).
		Update("status", AliasStatusDisabled).Error)
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		return rebuildAliasAbilitiesForAliasWithTx(tx, alias)
	}))

	common.MemoryCacheEnabled = true
	InitChannelCache()

	var count int64
	require.NoError(t, db.Model(&Ability{}).Where("model = ?", alias).Count(&count).Error)
	assert.Zero(t, count, "a disabled alias must not grant any ability row")
	seen := selectManyChannelIDs(t, "default", alias, 20)
	assert.NotContains(t, seen, 8401)
}

// TestGroupIsolationFailsClosedForUnknownGroup pins the fail-closed direction. A
// group nobody granted must select nothing, rather than falling through to the
// alias's full candidate set. Alias visibility is the authority, so an
// "unfiltered means allow all" mistake here would expose every channel to every
// caller, including an empty group string.
func TestGroupIsolationFailsClosedForUnknownGroup(t *testing.T) {
	const alias = "iso-model"
	db := withGroupIsolationRouteDB(t)
	seedGroupIsolationChannel(t, db, 8201, []string{"vip"}, alias)

	common.MemoryCacheEnabled = true
	InitChannelCache()

	for _, group := range []string{"no-such-group", ""} {
		route, err := SelectRouteUnit(group, alias, "", 0, nil, 0, rand.New(rand.NewPCG(1, 2)))
		require.NoError(t, err)
		assert.Nil(t, route, "group %q was never granted this alias, so it must select nothing", group)
	}

	// Sanity: the granted group still works, so the assertions above are not
	// passing merely because the fixture is broken.
	route, err := SelectRouteUnit("vip", alias, "", 0, nil, 0, rand.New(rand.NewPCG(1, 2)))
	require.NoError(t, err)
	require.NotNil(t, route)
	assert.Equal(t, 8201, route.ChannelId)
}

// TestGroupIsolationHonoursPerModelDisable covers the interaction with
// DisableChannelModel: the durable per-(channel, alias) row re-derives the
// ability rows with enabled=false, so a disabled model must disappear from
// selection even though its route member row is untouched.
func TestGroupIsolationHonoursPerModelDisable(t *testing.T) {
	const alias = "iso-model"
	db := withGroupIsolationRouteDB(t)
	seedGroupIsolationChannel(t, db, 8301, []string{"default"}, alias)
	seedGroupIsolationChannel(t, db, 8302, []string{"default"}, alias)

	common.MemoryCacheEnabled = true
	InitChannelCache()
	require.Contains(t, selectManyChannelIDs(t, "default", alias, 40), 8302)

	require.NoError(t, DisableChannelModel(8302, alias))
	InitChannelCache()

	seen := selectManyChannelIDs(t, "default", alias, 40)
	assert.NotContains(t, seen, 8302,
		"a model disabled on a channel must leave the candidate set")
	assert.Contains(t, seen, 8301, "its healthy peer must keep serving")
}
