package dbx

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// withRouteDB gives each test a scratch database holding the two tables the
// migration touches.
//
// The tables are created with raw DDL rather than AutoMigrate'd from the catalog
// record types on purpose: catalog imports this package, so importing it back
// here is an import cycle. The migration itself has the same constraint and
// solves it the same way — it addresses both tables by name (see columnExists),
// never by Go type — so asserting against the table contract is what production
// actually depends on.
func withRouteDB(t *testing.T) func() {
	t.Helper()
	previous := DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.Exec("CREATE TABLE channels (id integer PRIMARY KEY, `key` text, models text, `group` text, status integer)").Error)
	require.NoError(t, db.Exec(`CREATE TABLE channel_model_routes (
		id integer PRIMARY KEY AUTOINCREMENT,
		`+"`group`"+` text,
		public_model_alias text,
		channel_id integer,
		key_index integer,
		upstream_model text,
		static_weight integer,
		enabled numeric
	)`).Error)
	// abilities carries the other two retired columns. It is created here because
	// leaving it out is what hid a real failure: Ability.Priority and
	// Ability.Weight carried gorm `index` tags, and SQLite refuses
	// ALTER TABLE ... DROP COLUMN while an index still references the column
	// ("error in index idx_abilities_weight after drop column"). Without this
	// table the migration silently had nothing to drop.
	require.NoError(t, db.Exec("CREATE TABLE abilities (`group` text, model text, channel_id integer, enabled numeric, tag text)").Error)
	DB = db
	return func() { DB = previous }
}

// seedLegacyAbilityColumns re-creates the pre-cleanup abilities shape, including
// the indexes GORM generated from the `index` tags. The indexes are the point:
// they are what made the bare column drop fail.
func seedLegacyAbilityColumns(t *testing.T, rows map[int]int) {
	t.Helper()
	require.NoError(t, DB.Exec("ALTER TABLE abilities ADD COLUMN priority integer DEFAULT 0").Error)
	require.NoError(t, DB.Exec("ALTER TABLE abilities ADD COLUMN weight integer DEFAULT 0").Error)
	require.NoError(t, DB.Exec("CREATE INDEX idx_abilities_priority ON abilities(priority)").Error)
	require.NoError(t, DB.Exec("CREATE INDEX idx_abilities_weight ON abilities(weight)").Error)
	for channelID, weight := range rows {
		require.NoError(t, DB.Exec(
			"INSERT INTO abilities (`group`, model, channel_id, enabled, priority, weight) VALUES (?, ?, ?, ?, ?, ?)",
			"default", "model-a", channelID, true, 0, weight).Error)
	}
}

// seedLegacyWeightColumn simulates an upgrading instance: channels.weight is a
// live column today, but a pre-cleanup deployment carries tuned values there that
// the route rows have never seen, so the migration reads them before retiring the
// two abilities columns. channels.priority is deliberately absent: the struct
// declares it again, so a real deployment's AutoMigrate owns that column and the
// migration must never touch it.
func seedLegacyWeightColumn(t *testing.T, weights map[int]int) {
	t.Helper()
	require.NoError(t, DB.Exec("ALTER TABLE channels ADD COLUMN weight integer DEFAULT 0").Error)
	for id, weight := range weights {
		require.NoError(t, DB.Exec(
			"INSERT INTO channels (id, `key`, models, `group`, status, weight) VALUES (?, ?, ?, ?, ?, ?)",
			id, "sk-test", "model-a", "default", 1, weight).Error)
	}
}

// seedRoute inserts one route unit row. static_weight is stated per row because
// whether it still sits at legacyRouteSeedWeight is exactly what decides if the
// carry-over may overwrite it.
func seedRoute(t *testing.T, group string, channelID, staticWeight int) {
	t.Helper()
	require.NoError(t, DB.Exec(
		"INSERT INTO channel_model_routes (`group`, public_model_alias, channel_id, key_index, upstream_model, static_weight, enabled) VALUES (?, ?, ?, ?, ?, ?, ?)",
		group, "model-a", channelID, 0, "model-a", staticWeight, true).Error)
}

// TestCarryOverChannelWeightPreservesTunedRoutes is the contract that makes
// dropping channels.weight non-destructive.
//
// The two settings were never linked: route units seed at
// legacyRouteSeedWeight and route expansion never read channel.Weight. An
// operator who tuned channel weights therefore has that intent recorded only in
// the column being dropped, and a bare DROP COLUMN would silently reset their
// traffic split to uniform. At the same time a weight already tuned in the route
// unit UI is the newer intent and must survive untouched.
func TestCarryOverChannelWeightPreservesTunedRoutes(t *testing.T) {
	cleanup := withRouteDB(t)
	defer cleanup()

	seedLegacyWeightColumn(t, map[int]int{1: 25, 2: 0})

	// Channel 1 owns two routes: one still at the seed default, one already tuned.
	// Channel 2 carries no legacy weight at all.
	seedRoute(t, "default", 1, legacyRouteSeedWeight)
	seedRoute(t, "vip", 1, 7)
	seedRoute(t, "default", 2, legacyRouteSeedWeight)

	require.NoError(t, carryOverChannelWeightToRoutes())

	weightOf := func(group string, channelID int) int {
		var weight int
		require.NoError(t, DB.Raw(
			"SELECT static_weight FROM channel_model_routes WHERE `group` = ? AND channel_id = ?",
			group, channelID).Scan(&weight).Error)
		return weight
	}

	assert.Equal(t, 25, weightOf("default", 1),
		"a route still at the seed default must inherit the retiring channel weight")
	assert.Equal(t, 7, weightOf("vip", 1),
		"a route tuned in the route unit UI expresses newer intent and must not be overwritten")
	assert.Equal(t, legacyRouteSeedWeight, weightOf("default", 2),
		"a channel with no legacy weight must leave its routes at the default")
}

// TestDropLegacySchedulingColumnsIsIdempotent pins that a restart cannot fail on
// columns a previous boot already removed, and that the live channels.weight
// column survives every boot — it is the channel default again, not a legacy
// artifact.
func TestDropLegacySchedulingColumnsIsIdempotent(t *testing.T) {
	cleanup := withRouteDB(t)
	defer cleanup()

	seedLegacyWeightColumn(t, map[int]int{1: 40})
	require.True(t, columnExists("channels", "weight"), "fixture must start with the legacy column")

	require.NoError(t, DropLegacySchedulingColumns())
	assert.True(t, columnExists("channels", "weight"),
		"channels.weight is a live channel default and must survive the migration")

	require.NoError(t, DropLegacySchedulingColumns(), "second run must be a no-op, not an error")
	assert.True(t, columnExists("channels", "weight"))
}

// TestDropLegacySchedulingColumnsDropsIndexedAbilityColumns is the regression for
// the failure that a channels-only fixture could not see.
//
// Ability.Priority and Ability.Weight carried gorm `index` tags, so an upgrading
// instance has idx_abilities_priority/idx_abilities_weight in its schema. SQLite
// refuses to drop a column an index still references, failing the whole boot with
// "error in index idx_abilities_weight after drop column: no such column: weight".
// Dropping the index first is what makes the retirement survive a real upgrade.
func TestDropLegacySchedulingColumnsDropsIndexedAbilityColumns(t *testing.T) {
	cleanup := withRouteDB(t)
	defer cleanup()

	seedLegacyWeightColumn(t, map[int]int{1: 40})
	seedLegacyAbilityColumns(t, map[int]int{1: 40})
	require.True(t, columnExists("abilities", "weight"), "fixture must start with the legacy column")

	indexNames := func() []string {
		var names []string
		require.NoError(t, DB.Raw(
			"SELECT name FROM sqlite_master WHERE type='index' AND tbl_name='abilities'").Scan(&names).Error)
		return names
	}
	require.Contains(t, indexNames(), "idx_abilities_weight", "fixture must carry the generated index")

	require.NoError(t, DropLegacySchedulingColumns())

	assert.False(t, columnExists("abilities", "weight"))
	assert.False(t, columnExists("abilities", "priority"))
	assert.NotContains(t, indexNames(), "idx_abilities_weight",
		"the index must go with the column, or the next boot fails on it")
	assert.NotContains(t, indexNames(), "idx_abilities_priority")

	// The table must still be writable afterwards: a surviving stale index would
	// make every ability insert fail.
	require.NoError(t, DB.Exec(
		"INSERT INTO abilities (`group`, model, channel_id, enabled) VALUES (?, ?, ?, ?)",
		"default", "model-b", 2, true).Error)

	require.NoError(t, DropLegacySchedulingColumns(), "second run must be a clean no-op")
}

// TestCarryOverSkippedWithoutLegacyColumn covers the fresh-install path: with no
// weight column there is nothing to read, and the carry-over must not error on the
// missing column.
func TestCarryOverSkippedWithoutLegacyColumn(t *testing.T) {
	cleanup := withRouteDB(t)
	defer cleanup()

	require.False(t, columnExists("channels", "weight"))
	require.NoError(t, carryOverChannelWeightToRoutes())
}

// TestCarryOverSkippedWithoutRouteTable covers the other fresh-install ordering:
// an instance that still carries legacy channels.weight from a previous
// deployment but has not yet AutoMigrate'd channel_model_routes. There is nothing
// to migrate onto, so the carry-over must no-op instead of failing on the missing
// table and blocking the column drop.
func TestCarryOverSkippedWithoutRouteTable(t *testing.T) {
	cleanup := withRouteDB(t)
	defer cleanup()

	seedLegacyWeightColumn(t, map[int]int{1: 25})
	require.NoError(t, DB.Exec("DROP TABLE channel_model_routes").Error)
	require.False(t, tableExists("channel_model_routes"))

	require.NoError(t, carryOverChannelWeightToRoutes())
	require.NoError(t, DropLegacySchedulingColumns(), "the legacy column must still be droppable")
	assert.True(t, columnExists("channels", "weight"),
		"channels.weight is a live channel default and must survive the migration")
}

// TestCarryOverRunsOnlyWhileLegacyMarkerSurvives pins the one-time contract: the
// carry-over is driven by abilities.weight (the upgrading instance's marker), so
// once the marker is retired a restart must not rewrite route rows that the
// operator has tuned back to the seed value.
func TestCarryOverRunsOnlyWhileLegacyMarkerSurvives(t *testing.T) {
	cleanup := withRouteDB(t)
	defer cleanup()

	seedLegacyAbilityColumns(t, map[int]int{1: 40})
	seedLegacyWeightColumn(t, map[int]int{1: 25})
	seedRoute(t, "default", 1, legacyRouteSeedWeight)

	require.NoError(t, DropLegacySchedulingColumns())
	weightOf := func() int {
		var weight int
		require.NoError(t, DB.Raw(
			"SELECT static_weight FROM channel_model_routes WHERE `group` = 'default' AND channel_id = 1",
		).Scan(&weight).Error)
		return weight
	}
	require.Equal(t, 25, weightOf(), "the marker run carries the tuned channel weight")

	// The operator retunes this unit back to the seed value, then the instance
	// restarts: no abilities.weight marker remains, so the row must survive.
	require.NoError(t, DB.Exec(
		"UPDATE channel_model_routes SET static_weight = ? WHERE channel_id = 1",
		legacyRouteSeedWeight).Error)
	require.NoError(t, DropLegacySchedulingColumns())
	assert.Equal(t, legacyRouteSeedWeight, weightOf(),
		"a restart without the legacy marker must not rewrite route weights")
}
