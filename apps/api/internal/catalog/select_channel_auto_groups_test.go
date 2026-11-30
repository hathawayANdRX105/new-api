package channel

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	ratio_setting "github.com/QuantumNous/new-api/internal/catalog/configure_ratio"
	"github.com/QuantumNous/new-api/internal/common"
	"github.com/QuantumNous/new-api/internal/common/dbx"
	"github.com/QuantumNous/new-api/internal/constant"
	"github.com/QuantumNous/new-api/internal/transport/fiberadapter"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupChannelSelectAutoGroupsTest(t *testing.T) *gorm.DB {
	t.Helper()

	originalDB := dbx.DB
	originalMemoryCacheEnabled := common.MemoryCacheEnabled
	originalRetryTimes := common.RetryTimes
	originalAutoGroups := AutoGroups2JsonString()
	originalUsableGroups := UserUsableGroups2JSONString()
	originalGroupRatios := ratio_setting.GroupRatio2JSONString()
	originalMaxTokenAutoGroups := GetMaxTokenAutoGroups()

	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&Channel{}, &Ability{}, &ChannelModelRoute{}, &ChannelModelRouting{},
		&ModelAliasProfile{}, &ModelAliasRouteLayer{}, &ModelAliasRouteMember{},
	))
	dbx.DB = db
	common.MemoryCacheEnabled = true
	common.RetryTimes = 0

	require.NoError(t, UpdateAutoGroupsByJsonString(`[]`))
	require.NoError(t, UpdateUserUsableGroupsByJSONString(`{"default":"Default","vip":"VIP"}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"vip":2}`))
	require.NoError(t, UpdateMaxTokenAutoGroups("2"))

	t.Cleanup(func() {
		dbx.DB = originalDB
		common.MemoryCacheEnabled = originalMemoryCacheEnabled
		common.RetryTimes = originalRetryTimes
		require.NoError(t, UpdateAutoGroupsByJsonString(originalAutoGroups))
		require.NoError(t, UpdateUserUsableGroupsByJSONString(originalUsableGroups))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(originalGroupRatios))
		require.NoError(t, UpdateMaxTokenAutoGroups(fmt.Sprintf("%d", originalMaxTokenAutoGroups)))

		if originalMemoryCacheEnabled && originalDB != nil &&
			originalDB.Migrator().HasTable(&Channel{}) && originalDB.Migrator().HasTable(&Ability{}) {
			InitChannelCache()
		}
		sqlDB, err := db.DB()
		if err == nil {
			require.NoError(t, sqlDB.Close())
		}
	})

	return db
}
func createChannelSelectAutoGroupsChannel(t *testing.T, db *gorm.DB, id int, group, modelName string) {
	t.Helper()
	require.NoError(t, db.Create(&Channel{
		Id:     id,
		Type:   constant.ChannelTypeOpenAI,
		Key:    fmt.Sprintf("key-%d", id),
		Status: common.ChannelStatusEnabled,
		Name:   fmt.Sprintf("channel-%d", id),
		Models: modelName,
		Group:  group,
	}).Error)
	require.NoError(t, db.Create(&Ability{
		Group:     group,
		Model:     modelName,
		ChannelId: id,
		Enabled:   true,
	}).Error)

	// The selector resolves candidates from the alias layers/members, so the
	// alias side has to exist too; the test pre-creates the profile with both
	// groups so the ability rows below stay the eligibility authority.
	var profile ModelAliasProfile
	if err := db.Where("alias = ?", modelName).Take(&profile).Error; err != nil {
		require.ErrorIs(t, err, gorm.ErrRecordNotFound)
		require.NoError(t, db.Create(&ModelAliasProfile{Alias: modelName, VisibleGroups: group}).Error)
	}
	var layer ModelAliasRouteLayer
	err := db.Where("alias = ? AND kind = ?", modelName, "all").Take(&layer).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		layer = ModelAliasRouteLayer{Alias: modelName, Kind: "all", Enabled: true}
		require.NoError(t, db.Create(&layer).Error)
	} else {
		require.NoError(t, err)
	}
	require.NoError(t, db.Create(&ModelAliasRouteMember{
		LayerId: layer.Id, ChannelId: id, KeyIndex: 0, UpstreamModel: modelName, Enabled: true,
	}).Error)
	// Shadow bookkeeping row kept for parity with the channel sync.
	require.NoError(t, db.Create(&ChannelModelRoute{
		PublicModelAlias: modelName,
		ChannelId:        id,
		KeyIndex:         0,
		UpstreamModel:    modelName,
		StaticWeight:     defaultRouteStaticWeight,
		Enabled:          true,
	}).Error)
}

func TestCacheGetRandomSatisfiedChannelUsesTokenAutoGroupsWhenGlobalAutoIsEmpty(t *testing.T) {
	db := setupChannelSelectAutoGroupsTest(t)
	const modelName = "auto-groups-runtime-model"
	// The alias is visible to both groups; the ability rows seeded per channel
	// below remain the per-group eligibility authority (intersection semantics).
	require.NoError(t, db.Create(&ModelAliasProfile{Alias: modelName, VisibleGroups: "default,vip"}).Error)
	createChannelSelectAutoGroupsChannel(t, db, 2101, "vip", modelName)
	createChannelSelectAutoGroupsChannel(t, db, 2102, "default", modelName)
	InitChannelCache()

	ctx, _ := fiberadapter.NewSyntheticContext(nil)
	common.SetCtxKey(ctx, constant.ContextKeyUserGroup, "default")
	common.SetCtxKey(ctx, constant.ContextKeyTokenAutoGroups, []string{"vip", "default"})
	common.SetCtxKey(ctx, constant.ContextKeyTokenCrossGroupRetry, true)

	retry := 0
	param := &SelectParams{
		Ctx:         ctx,
		TokenGroup:  "auto",
		ModelName:   modelName,
		RequestPath: "/v1/chat/completions",
		Retry:       &retry,
	}

	first, selectedGroup, err := CacheGetRandomSatisfiedChannel(param)
	require.NoError(t, err)
	require.NotNil(t, first)
	assert.Equal(t, 2101, first.ChannelId)
	assert.Equal(t, "vip", selectedGroup)
	assert.Equal(t, "vip", common.GetCtxKeyString(ctx, constant.ContextKeyAutoGroup))
	assert.Empty(t, GetAutoGroups(), "the selection must not depend on the global Auto list")

	param.IncreaseRetry()
	second, selectedGroup, err := CacheGetRandomSatisfiedChannel(param)
	require.NoError(t, err)
	require.NotNil(t, second)
	assert.Equal(t, 2102, second.ChannelId)
	assert.Equal(t, "default", selectedGroup)
	assert.Equal(t, "default", common.GetCtxKeyString(ctx, constant.ContextKeyAutoGroup))
}
