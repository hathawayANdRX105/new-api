package channel

import (
	"testing"

	"github.com/QuantumNous/new-api/internal/common/dbx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// routeWeightForTest reads the static_weight of one model's single key row.
func routeWeightForTest(t *testing.T, channelID int, model string) int {
	t.Helper()
	var weight int
	require.NoError(t, dbx.DB.Model(&ChannelModelRoute{}).
		Where("channel_id = ? AND public_model_alias = ?", channelID, model).
		Select("static_weight").Scan(&weight).Error)
	return weight
}

// TestSaveModelRoutingOverrideMergesPartialUpdates pins the merge contract:
// a priority-only save keeps the stored weight override and does not rewrite the
// route units, which is what stops a priority edit from wiping per-unit weights.
func TestSaveModelRoutingOverrideMergesPartialUpdates(t *testing.T) {
	withUnitHealthDB(t)

	channelWeight := 50
	ch := makeSingleKeyChannel(9101, "model-a", "group-1", nil)
	ch.Weight = &channelWeight
	require.NoError(t, dbx.DB.Create(ch).Error)
	require.NoError(t, dbx.DB.Create(&ChannelModelRoute{
		PublicModelAlias: "model-a", ChannelId: 9101, KeyIndex: 0,
		UpstreamModel: "model-a", StaticWeight: 50, Enabled: true,
	}).Error)

	priority := int64(7)
	require.NoError(t, SaveModelRoutingOverride(9101, "model-a", &priority, nil))

	var row ChannelModelRouting
	require.NoError(t, dbx.DB.Where("channel_id = ? AND model = ?", 9101, "model-a").Take(&row).Error)
	require.NotNil(t, row.Priority)
	assert.Equal(t, int64(7), *row.Priority)
	assert.Nil(t, row.Weight, "a priority-only save must not invent a weight override")
	assert.Equal(t, 50, routeWeightForTest(t, 9101, "model-a"),
		"a priority-only save must not rewrite static_weight")

	weight := 7
	require.NoError(t, SaveModelRoutingOverride(9101, "model-a", nil, &weight))
	require.NoError(t, dbx.DB.Where("channel_id = ? AND model = ?", 9101, "model-a").Take(&row).Error)
	assert.Equal(t, int64(7), *row.Priority, "a weight-only save must keep the stored priority")
	require.NotNil(t, row.Weight)
	assert.Equal(t, 7, *row.Weight)
	assert.Equal(t, 7, routeWeightForTest(t, 9101, "model-a"),
		"a weight save writes through to every key of the model")

	priority = 9
	require.NoError(t, SaveModelRoutingOverride(9101, "model-a", &priority, nil))
	require.NoError(t, dbx.DB.Where("channel_id = ? AND model = ?", 9101, "model-a").Take(&row).Error)
	assert.Equal(t, int64(9), *row.Priority)
	require.NotNil(t, row.Weight)
	assert.Equal(t, 7, *row.Weight, "the earlier weight override must survive a later priority edit")
	assert.Equal(t, 7, routeWeightForTest(t, 9101, "model-a"),
		"the later priority edit must not rewrite static_weight")
}

// TestClearModelRoutingOverrideRestoresInheritedWeight pins the reset path: the
// override row disappears and every key of that model returns to the channel
// default in the same transaction.
func TestClearModelRoutingOverrideRestoresInheritedWeight(t *testing.T) {
	withUnitHealthDB(t)

	channelWeight := 50
	ch := makeSingleKeyChannel(9102, "model-a", "group-1", nil)
	ch.Weight = &channelWeight
	require.NoError(t, dbx.DB.Create(ch).Error)
	require.NoError(t, dbx.DB.Create(&ChannelModelRoute{
		PublicModelAlias: "model-a", ChannelId: 9102, KeyIndex: 0,
		UpstreamModel: "model-a", StaticWeight: 7, Enabled: true,
	}).Error)

	priority := int64(3)
	weight := 7
	require.NoError(t, SaveModelRoutingOverride(9102, "model-a", &priority, &weight))
	require.Equal(t, 7, routeWeightForTest(t, 9102, "model-a"))

	require.NoError(t, ClearModelRoutingOverride(9102, "model-a", channelWeight))

	var count int64
	require.NoError(t, dbx.DB.Model(&ChannelModelRouting{}).Where("channel_id = ?", 9102).Count(&count).Error)
	assert.Zero(t, count, "clearing must remove the override row")
	assert.Equal(t, channelWeight, routeWeightForTest(t, 9102, "model-a"),
		"clearing must restore the inherited channel weight")
}

// TestUpdateChannelWeightProjectsOnlyInheritingRows pins the write-through: a
// channel-default change reaches rows still sitting at the previous default,
// while an individually tuned row and a model with its own override are left
// alone.
func TestUpdateChannelWeightProjectsOnlyInheritingRows(t *testing.T) {
	cleanup := withRouteDB(t)
	defer cleanup()

	channelWeight := 100
	ch := makeSingleKeyChannel(9103, "model-a,model-b,model-c", "group-1", nil)
	ch.Weight = &channelWeight
	require.NoError(t, ch.insertWithTx(dbx.DB))

	// model-a was tuned by hand in the route-unit table.
	require.NoError(t, dbx.DB.Model(&ChannelModelRoute{}).
		Where("channel_id = ? AND public_model_alias = ?", 9103, "model-a").
		Update("static_weight", 7).Error)
	// model-b carries an explicit model-level weight override.
	overrideWeight := 30
	overridePriority := int64(1)
	require.NoError(t, dbx.DB.Create(&ChannelModelRouting{
		ChannelId: 9103, Model: "model-b", Priority: &overridePriority, Weight: &overrideWeight,
	}).Error)
	require.NoError(t, dbx.DB.Model(&ChannelModelRoute{}).
		Where("channel_id = ? AND public_model_alias = ?", 9103, "model-b").
		Update("static_weight", overrideWeight).Error)

	newWeight := 25
	ch.Weight = &newWeight
	require.NoError(t, ch.updateWithTx(dbx.DB))

	assert.Equal(t, 7, routeWeightForTest(t, 9103, "model-a"),
		"a row tuned in the route-unit table must not be rewritten")
	assert.Equal(t, overrideWeight, routeWeightForTest(t, 9103, "model-b"),
		"a model with its own weight override must be skipped")
	assert.Equal(t, newWeight, routeWeightForTest(t, 9103, "model-c"),
		"a row still sitting at the old default must adopt the new channel weight")
}

// TestExpandHonorsExplicitZeroChannelWeight pins the nil-vs-zero distinction:
// nil inherits the seed, an explicit 0 is a real weight and must not fall back
// to the seed default.
func TestExpandHonorsExplicitZeroChannelWeight(t *testing.T) {
	ch := makeSingleKeyChannel(9104, "model-a", "group-1", nil)
	routes := expandChannelModelRoutes(ch, nil)
	require.Len(t, routes, 1)
	assert.Equal(t, defaultRouteStaticWeight, routes[0].StaticWeight,
		"a nil channel weight must inherit the seed default")

	zero := 0
	ch.Weight = &zero
	routes = expandChannelModelRoutes(ch, nil)
	require.Len(t, routes, 1)
	assert.Equal(t, 0, routes[0].StaticWeight,
		"an explicit 0 is a real weight, not 'unset'")
}
