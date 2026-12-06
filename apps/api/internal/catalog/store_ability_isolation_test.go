package channel

// Model-level isolation (DisableChannelModel) must hold across every unrelated
// derived-row mutation. Abilities are alias-scoped derived data: a channel edit,
// a tag flip, a status cycle or FixAbility deletes and reinserts them. The
// durable channel_model_disabled row is the authority that keeps the isolation
// alive across those rebuilds, so a dead upstream cannot be resurrected in the
// marketplace or keep receiving traffic through a route row.
//
// The invariant under test: route rows derive their enabled flag from the
// ability rows of the same (channel, alias) pair, and ability rebuilds preserve
// the durable per-model isolation. RestoreChannelModel is the explicit operator
// recovery path that clears it.

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/internal/common"
	"github.com/QuantumNous/new-api/internal/common/dbx"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupIsolationTest(t *testing.T) {
	t.Helper()

	previousDB := dbx.DB
	previousMain := common.MainDatabaseType()
	previousLog := common.LogDatabaseType()
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	dbx.InitColumns()

	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&Channel{}, &Ability{}, &ChannelModelRoute{}, &ChannelModelHealth{},
		&ModelAliasProfile{}, &ModelAliasRouteLayer{}, &ModelAliasRouteMember{},
		&ModelAliasRoutePricing{}, &ChannelModelDisabled{},
		&GatewayConfigRevision{}, &GatewayConfigOutbox{},
	))
	dbx.DB = db
	require.NoError(t, InitializeGatewayConfigRevision())

	memoryCacheEnabled := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() {
		dbx.DB = previousDB
		common.SetDatabaseTypes(previousMain, previousLog)
		dbx.InitColumns()
		common.MemoryCacheEnabled = memoryCacheEnabled
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
}

func seedIsolationChannel(t *testing.T, id int, models string) Channel {
	t.Helper()

	channel := Channel{
		Id: id, Type: 1, Name: "isolation", Key: "sk-isolation",
		Models: models, Group: "g1,g2", Status: common.ChannelStatusEnabled,
	}
	require.NoError(t, channel.Insert())
	grantIsolationGroups(t, id, "g1,g2", models)
	return channel
}

// grantIsolationGroups replays the operator step the alias-owned model
// requires: a channel no longer seeds alias visibility, and it no longer
// provisions an alias or its member either. A provisioned alias starts with
// no visible groups and no scheduled model, so it grants no ability or route
// row. Assigning groups, adding the alias's member (the scheduled model) and
// re-deriving the rows is what makes the model routable, so every isolation
// fixture needs it before it can observe a derived row.
func grantIsolationGroups(t *testing.T, channelID int, groups string, models string) {
	t.Helper()

	for _, model := range strings.Split(models, ",") {
		model = strings.TrimSpace(model)
		if model == "" {
			continue
		}
		profile := ModelAliasProfile{Alias: model}
		require.NoError(t, dbx.DB.Where(&ModelAliasProfile{Alias: model}).
			Assign(ModelAliasProfile{
				VisibleGroups: groups,
				Status:        AliasStatusEnabled,
				UpdatedAt:     common.GetTimestamp(),
			}).FirstOrCreate(&profile).Error)
		layer := ModelAliasRouteLayer{Alias: model, Kind: "all", Enabled: true}
		require.NoError(t, dbx.DB.Where(&ModelAliasRouteLayer{Alias: model, Kind: "all"}).
			Assign(ModelAliasRouteLayer{Enabled: true}).FirstOrCreate(&layer).Error)
		member := ModelAliasRouteMember{
			LayerId: layer.Id, ChannelId: channelID, KeyIndex: 0,
			UpstreamModel: model, Enabled: true,
		}
		priority, weight := int64(100), 100
		member.Priority = &priority
		member.Weight = &weight
		require.NoError(t, dbx.DB.Where(&ModelAliasRouteMember{
			LayerId: layer.Id, ChannelId: channelID, KeyIndex: 0, UpstreamModel: model,
		}).Assign(ModelAliasRouteMember{Enabled: true}).FirstOrCreate(&member).Error)
	}
	require.NoError(t, SyncChannelModelRoutesWithTx(dbx.DB, channelID))
}

func abilityEnabledByModel(t *testing.T, channelID int) map[string]bool {
	t.Helper()

	rows := []Ability{}
	require.NoError(t, dbx.DB.Where("channel_id = ?", channelID).Find(&rows).Error)
	enabled := make(map[string]bool)
	for _, row := range rows {
		previous, seen := enabled[row.Model]
		if seen {
			require.Equal(t, previous, row.Enabled,
				"ability rows of one model must not disagree across groups")
		}
		enabled[row.Model] = row.Enabled
	}
	return enabled
}

func routeEnabledByAlias(t *testing.T, channelID int) map[string]bool {
	t.Helper()

	rows := []ChannelModelRoute{}
	require.NoError(t, dbx.DB.Where("channel_id = ?", channelID).Find(&rows).Error)
	enabled := make(map[string]bool)
	for _, row := range rows {
		previous, seen := enabled[row.PublicModelAlias]
		if seen {
			require.Equal(t, previous, row.Enabled,
				"route rows of one alias must not disagree across groups")
		}
		enabled[row.PublicModelAlias] = row.Enabled
	}
	return enabled
}

func TestDisableChannelModelDisablesAbilitiesAndRoutes(t *testing.T) {
	setupIsolationTest(t)
	seedIsolationChannel(t, 9101, "model-a,model-b")

	require.NoError(t, DisableChannelModel(9101, "model-a"))

	abilities := abilityEnabledByModel(t, 9101)
	assert.False(t, abilities["model-a"], "isolated model ability rows must be disabled")
	assert.True(t, abilities["model-b"], "healthy model ability rows must stay enabled")

	routes := routeEnabledByAlias(t, 9101)
	assert.False(t, routes["model-a"],
		"isolated model route rows must be disabled, or the model keeps receiving traffic")
	assert.True(t, routes["model-b"], "healthy model route rows must stay enabled")
}

// TestAutoDisableChannelModelMarkedAndRecoverable pins the auto-disabled
// marker: an automatic disable marks the ability rows, a manual disable does
// not, and automatic recovery revives only the marked rows.
func TestAutoDisableChannelModelMarkedAndRecoverable(t *testing.T) {
	setupIsolationTest(t)
	seedIsolationChannel(t, 9110, "auto-model,manual-model")

	require.NoError(t, AutoDisableChannelModel(9110, "auto-model"))
	require.NoError(t, DisableChannelModel(9110, "manual-model"))

	assertAbilityMarker := func(model string, wantEnabled, wantAuto bool) {
		t.Helper()
		var rows []Ability
		require.NoError(t, dbx.DB.Where("channel_id = ? AND model = ?", 9110, model).Find(&rows).Error)
		require.NotEmpty(t, rows)
		for _, row := range rows {
			assert.Equal(t, wantEnabled, row.Enabled, "model %s enabled", model)
			assert.Equal(t, wantAuto, row.AutoDisabled, "model %s auto_disabled marker", model)
		}
	}

	assertAbilityMarker("auto-model", false, true)
	assertAbilityMarker("manual-model", false, false)

	require.NoError(t, RestoreAutoDisabledChannelModel(9110, "auto-model"))
	require.NoError(t, RestoreAutoDisabledChannelModel(9110, "manual-model"))

	assertAbilityMarker("auto-model", true, false)
	assertAbilityMarker("manual-model", false, false)
}

func TestChannelEditPreservesModelIsolation(t *testing.T) {
	setupIsolationTest(t)
	channel := seedIsolationChannel(t, 9102, "model-a,model-b")
	require.NoError(t, DisableChannelModel(9102, "model-a"))

	// The exact production trigger: an admin edit that keeps the isolated
	// model in the list must not resurrect it.
	channel.Models = "model-a,model-b,model-c"
	require.NoError(t, channel.Update())
	grantIsolationGroups(t, 9102, "g1,g2", "model-c")

	abilities := abilityEnabledByModel(t, 9102)
	assert.False(t, abilities["model-a"], "channel edit must preserve model isolation")
	assert.True(t, abilities["model-b"])
	assert.True(t, abilities["model-c"], "newly added model must be enabled")

	routes := routeEnabledByAlias(t, 9102)
	assert.False(t, routes["model-a"], "route rows must stay derived from isolated abilities")
	assert.True(t, routes["model-b"])
	assert.True(t, routes["model-c"])
}

func TestRemoveAndReaddModelKeepsDurableIsolation(t *testing.T) {
	setupIsolationTest(t)
	channel := seedIsolationChannel(t, 9103, "model-a,model-b")
	require.NoError(t, DisableChannelModel(9103, "model-a"))

	// Removing the model drops its derived rows, but the durable disable row
	// survives inventory churn: re-adding a known-dead model must not put it
	// back into rotation.
	channel.Models = "model-b"
	require.NoError(t, channel.Update())
	channel.Models = "model-a,model-b"
	require.NoError(t, channel.Update())

	abilities := abilityEnabledByModel(t, 9103)
	assert.False(t, abilities["model-a"], "re-added model must stay isolated")
	routes := routeEnabledByAlias(t, 9103)
	assert.False(t, routes["model-a"], "re-added model must not be routable while isolated")

	// A channel model is inert inventory: taking it back does not restore the
	// alias's member, so the operator re-provisions it before recovery.
	grantIsolationGroups(t, 9103, "g1,g2", "model-a")
	assert.False(t, abilityEnabledByModel(t, 9103)["model-a"],
		"a re-provisioned member must not resurrect an isolated model")

	// The explicit operator recovery path clears the durable row.
	require.NoError(t, RestoreChannelModel(9103, "model-a"))
	abilities = abilityEnabledByModel(t, 9103)
	assert.True(t, abilities["model-a"], "the explicit recovery must revive the model")
	routes = routeEnabledByAlias(t, 9103)
	assert.True(t, routes["model-a"], "a recovered model must be routable again")
}

func TestChannelStatusCyclePreservesModelIsolation(t *testing.T) {
	setupIsolationTest(t)
	seedIsolationChannel(t, 9104, "model-a,model-b")
	require.NoError(t, DisableChannelModel(9104, "model-a"))

	require.True(t, StoreUpdateChannelStatus(9104, "", common.ChannelStatusManuallyDisabled, "test"),
		"disabling an enabled channel must take effect")
	assert.Equal(t, map[string]bool{"model-a": false, "model-b": false}, abilityEnabledByModel(t, 9104))
	assert.Equal(t, map[string]bool{"model-a": false, "model-b": false}, routeEnabledByAlias(t, 9104),
		"routes must follow the disabled channel's abilities")

	require.True(t, StoreUpdateChannelStatus(9104, "", common.ChannelStatusEnabled, "test"),
		"re-enabling a disabled channel must take effect")
	assert.Equal(t, map[string]bool{"model-a": false, "model-b": true}, abilityEnabledByModel(t, 9104),
		"a status cycle must not clear the durable per-model isolation")
	assert.Equal(t, map[string]bool{"model-a": false, "model-b": true}, routeEnabledByAlias(t, 9104),
		"routes must agree with the rebuilt abilities after the cycle")
}

func TestDisableChannelModelIsolatesMultipleModels(t *testing.T) {
	setupIsolationTest(t)
	channel := seedIsolationChannel(t, 9106, "model-a,model-b,model-c")
	require.NoError(t, DisableChannelModel(9106, "model-a"))
	require.NoError(t, DisableChannelModel(9106, "model-c"))

	// An unrelated edit that keeps both isolated models in the list must not
	// resurrect either of them.
	channel.Models = "model-a,model-b,model-c,model-d"
	require.NoError(t, channel.Update())
	grantIsolationGroups(t, 9106, "g1,g2", "model-d")

	abilities := abilityEnabledByModel(t, 9106)
	assert.False(t, abilities["model-a"])
	assert.False(t, abilities["model-c"], "every isolated model must survive an edit")
	assert.True(t, abilities["model-b"])
	assert.True(t, abilities["model-d"])
	routes := routeEnabledByAlias(t, 9106)
	assert.False(t, routes["model-a"])
	assert.False(t, routes["model-c"])
	assert.True(t, routes["model-b"])
	assert.True(t, routes["model-d"])
}

func TestTagStatusFlipDoesNotLeakAcrossChannels(t *testing.T) {
	setupIsolationTest(t)

	tag := "flip-me"
	tagged := Channel{
		Id: 9107, Type: 1, Name: "tagged", Key: "sk-tagged",
		Models: "model-a,model-b", Group: "g1", Tag: &tag,
		Status: common.ChannelStatusEnabled,
	}
	untagged := Channel{
		Id: 9108, Type: 1, Name: "untagged", Key: "sk-untagged",
		Models: "model-a,model-b", Group: "g1",
		Status: common.ChannelStatusEnabled,
	}
	require.NoError(t, tagged.Insert())
	grantIsolationGroups(t, 9107, "g1", "model-a,model-b")
	require.NoError(t, untagged.Insert())
	grantIsolationGroups(t, 9108, "g1", "model-a,model-b")
	require.NoError(t, DisableChannelModel(9107, "model-a"))
	require.NoError(t, DisableChannelModel(9108, "model-a"))

	require.NoError(t, DisableChannelByTag(tag))
	require.NoError(t, EnableChannelByTag(tag))

	// A tag flip no longer clears durable model isolation; it must leave the
	// tagged channel's isolation in place and the untagged channel untouched.
	assert.Equal(t, map[string]bool{"model-a": false, "model-b": true},
		abilityEnabledByModel(t, 9107), "tag flip must not clear a durable model isolation")
	assert.Equal(t, map[string]bool{"model-a": false, "model-b": true},
		routeEnabledByAlias(t, 9107))
	assert.Equal(t, map[string]bool{"model-a": false, "model-b": true},
		abilityEnabledByModel(t, 9108), "untagged channel isolation must be untouched")
	assert.Equal(t, map[string]bool{"model-a": false, "model-b": true},
		routeEnabledByAlias(t, 9108))
}

func TestBatchSetChannelTagStampsNewTagAndKeepsIsolation(t *testing.T) {
	setupIsolationTest(t)
	seedIsolationChannel(t, 9109, "model-a,model-b")
	require.NoError(t, DisableChannelModel(9109, "model-a"))

	newTag := "batch-tag"
	require.NoError(t, BatchSetChannelTag([]int{9109}, &newTag))

	// The ability rows are rebuilt inside the same transaction that wrote the
	// tag, so they must carry the new tag — reading the channel back through a
	// pooled connection used to stamp the pre-update tag.
	rows := []Ability{}
	require.NoError(t, dbx.DB.Where("channel_id = ?", 9109).Find(&rows).Error)
	require.NotEmpty(t, rows)
	for _, row := range rows {
		require.NotNil(t, row.Tag, "rebuilt ability rows must carry the batch tag")
		assert.Equal(t, newTag, *row.Tag)
	}

	// Re-tagging is not a reset: an isolated model stays isolated in both tables.
	assert.Equal(t, map[string]bool{"model-a": false, "model-b": true}, abilityEnabledByModel(t, 9109))
	assert.Equal(t, map[string]bool{"model-a": false, "model-b": true}, routeEnabledByAlias(t, 9109))
}

func TestRouteDeriveDisablesAliasWithoutAbilityRow(t *testing.T) {
	setupIsolationTest(t)
	seedIsolationChannel(t, 9110, "model-a,model-b")

	// An ability-only rewrite (the shape the upstream model sync used to leave
	// behind) drops model-b's ability rows while its route rows survive. The
	// next sync must stop that alias serving instead of trusting the stale row.
	require.NoError(t, dbx.DB.Where("channel_id = ? AND model = ?", 9110, "model-b").
		Delete(&Ability{}).Error)
	require.NoError(t, dbx.DB.Transaction(func(tx *gorm.DB) error {
		return deriveRouteEnabledFromAbilities(tx, 9110)
	}))

	routes := routeEnabledByAlias(t, 9110)
	assert.True(t, routes["model-a"])
	assert.False(t, routes["model-b"],
		"an alias with no ability row must not keep serving")
}

func TestRebuildChannelRoutingSyncsAddedAndRemovedModels(t *testing.T) {
	setupIsolationTest(t)
	channel := seedIsolationChannel(t, 9111, "model-a,model-b")

	// The upstream model sync mutates the model list and then rebuilds; route
	// rows must follow, or added models are unroutable and removed models keep
	// serving.
	channel.Models = "model-a,model-c"
	require.NoError(t, dbx.DB.Model(&Channel{}).Where("id = ?", 9111).
		Update("models", channel.Models).Error)
	require.NoError(t, channel.RebuildChannelRouting())
	grantIsolationGroups(t, 9111, "g1,g2", "model-c")

	assert.Equal(t, map[string]bool{"model-a": true, "model-c": true},
		abilityEnabledByModel(t, 9111))
	assert.Equal(t, map[string]bool{"model-a": true, "model-c": true},
		routeEnabledByAlias(t, 9111), "route rows must match the rebuilt model list")
}

func TestFixAbilityRebuildsRoutesFromDurableState(t *testing.T) {
	setupIsolationTest(t)
	seedIsolationChannel(t, 9105, "model-a,model-b")
	require.NoError(t, DisableChannelModel(9105, "model-a"))

	success, failed, err := FixAbility()
	require.NoError(t, err)
	require.Equal(t, 1, success)
	require.Equal(t, 0, failed)

	// FixAbility re-derives the alias rows from the durable disable table, so a
	// known-dead model stays isolated across the repair and its route row must
	// agree instead of resurrecting the upstream.
	assert.Equal(t, map[string]bool{"model-a": false, "model-b": true}, abilityEnabledByModel(t, 9105))
	assert.Equal(t, map[string]bool{"model-a": false, "model-b": true}, routeEnabledByAlias(t, 9105))
}

func TestAliasWithoutActiveMemberIsAutoDisabled(t *testing.T) {
	setupIsolationTest(t)
	seedIsolationChannel(t, 9120, "model-a,model-b")

	// Model isolation is a hold, not a missing scheduled model: the member
	// stays provisioned, so the alias stays listed while it recovers.
	require.NoError(t, DisableChannelModel(9120, "model-a"))
	require.NoError(t, SyncChannelModelRoutesWithTx(dbx.DB, 9120))
	assert.Equal(t, AliasStatusEnabled, aliasProfileStatus(t, "model-a"),
		"an isolated model still has a scheduled member, so its alias stays listed")
	assert.False(t, abilityEnabledByModel(t, 9120)["model-a"],
		"isolation must still withhold the ability row")

	// An alias whose every member is disabled has no scheduled model left: the
	// rebuild must hide it rather than keep advertising a model that cannot
	// route. The profile is disabled, not deleted — routing and billing stay
	// keyed on the alias, and re-enabling is a deliberate act.
	require.NoError(t, dbx.DB.Model(&ModelAliasRouteMember{}).
		Where("channel_id = ? AND upstream_model = ?", 9120, "model-a").
		Update("enabled", false).Error)
	require.NoError(t, SyncChannelModelRoutesWithTx(dbx.DB, 9120))
	assert.Equal(t, AliasStatusDisabled, aliasProfileStatus(t, "model-a"),
		"an alias with no active member must be hidden, not deleted")
	assert.Equal(t, AliasStatusEnabled, aliasProfileStatus(t, "model-b"),
		"an alias that still serves must stay enabled")

	// The reverse transition is deliberately absent: re-enabling happens when
	// the operator saves the alias, never silently when a channel recovers.
	require.NoError(t, RestoreChannelModel(9120, "model-a"))
	assert.Equal(t, AliasStatusDisabled, aliasProfileStatus(t, "model-a"),
		"a model-level recovery must not revive a hidden alias")
}

func TestChannelStatusCycleKeepsAliasListed(t *testing.T) {
	setupIsolationTest(t)
	seedIsolationChannel(t, 9121, "model-a")

	// A channel status flip is maintenance, not a decision about the alias:
	// the member still names the scheduled model, so the alias stays listed
	// and comes back with no operator step when the channel returns. Hiding
	// it would blank the plaza for a maintenance window, and a disabled
	// profile makes the ability rebuild drop the rows instead of re-deriving
	// them, so the models would stay invisible afterwards.
	require.True(t, StoreUpdateChannelStatus(9121, "", common.ChannelStatusManuallyDisabled, "test"),
		"disabling the channel must take effect")
	assert.Equal(t, AliasStatusEnabled, aliasProfileStatus(t, "model-a"),
		"a stopped channel must not hide the aliases it still schedules")
	assert.Equal(t, map[string]bool{"model-a": false}, abilityEnabledByModel(t, 9121),
		"a stopped channel must grant no enabled ability row")

	require.True(t, StoreUpdateChannelStatus(9121, "", common.ChannelStatusEnabled, "test"),
		"re-enabling the channel must take effect")
	assert.Equal(t, AliasStatusEnabled, aliasProfileStatus(t, "model-a"),
		"a recovered channel must find its aliases listed again")
	assert.Equal(t, map[string]bool{"model-a": true}, abilityEnabledByModel(t, 9121),
		"a recovered channel must re-derive the ability rows with no manual step")
}

func aliasProfileStatus(t *testing.T, alias string) int {
	t.Helper()

	var profile ModelAliasProfile
	require.NoError(t, dbx.DB.Where("alias = ?", alias).Take(&profile).Error)
	return profile.Status
}
