package usage

// 回归：渠道测试失败行与成功行同样属于系统行为。RecordErrorLog 的 isSystem
// 分支必须把 user_id 归零、username 覆盖为“系统”，否则运营者手动测试的
// 上游失败（如 404 model_not_found）会出现在操作者自己的错误日志里。

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/internal/common"
	"github.com/QuantumNous/new-api/internal/common/dbx"
	"github.com/QuantumNous/new-api/internal/transport/contract"
	"github.com/QuantumNous/new-api/internal/transport/testutil"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestRecordErrorLogSystemAttribution(t *testing.T) {
	previousDB, previousLogDB := dbx.DB, dbx.LogDB
	previousMain, previousLog := common.MainDatabaseType(), common.LogDatabaseType()
	previousRedis := common.RedisEnabled
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	dbx.InitColumns()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	dbx.DB, dbx.LogDB = db, db
	common.RedisEnabled = false

	require.NoError(t, db.AutoMigrate(&Log{}), "migrate logs table")
	require.NoError(t, db.Exec(`CREATE TABLE users (id INTEGER PRIMARY KEY, setting TEXT, deleted_at DATETIME)`).Error)

	t.Cleanup(func() {
		dbx.DB, dbx.LogDB = previousDB, previousLogDB
		common.SetDatabaseTypes(previousMain, previousLog)
		dbx.InitColumns()
		common.RedisEnabled = previousRedis
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})

	request := httptest.NewRequest(http.MethodPost, "/api/channel/test/1", nil)
	resp := testutil.ServeBufferedRoute(t, http.MethodPost, "/api/channel/test/1", []contract.Middleware{
		func(c contract.Context) {
			// The operator's own identity is on the context; a system error log
			// must ignore it rather than attribute the failure to the operator.
			c.Set("username", "operator")
			c.Next()
		},
	}, func(c contract.Context) {
		RecordErrorLog(c, 42, 1, "test-model", "模型测试", "status_code=404, model not found", 0, 3, false, "default", map[string]interface{}{"request_path": "channel_test"}, true)
		_ = c.JSON(http.StatusOK, common.H{"success": true})
	}, request)
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var row Log
	require.NoError(t, db.Where("user_id = ?", 0).First(&row).Error, "system error log must be owned by user 0")
	assert.Equal(t, "系统", row.Username)
	assert.Equal(t, LogTypeError, row.Type)
	assert.Equal(t, "模型测试", row.TokenName)
	assert.Equal(t, "status_code=404, model not found", row.Content)
}

// 非 isSystem 调用保持原语义：user_id/username 照调用方传入与上下文落库。
func TestRecordErrorLogUserAttribution(t *testing.T) {
	previousDB, previousLogDB := dbx.DB, dbx.LogDB
	previousMain, previousLog := common.MainDatabaseType(), common.LogDatabaseType()
	previousRedis := common.RedisEnabled
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	dbx.InitColumns()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	dbx.DB, dbx.LogDB = db, db
	common.RedisEnabled = false

	require.NoError(t, db.AutoMigrate(&Log{}), "migrate logs table")
	require.NoError(t, db.Exec(`CREATE TABLE users (id INTEGER PRIMARY KEY, setting TEXT, deleted_at DATETIME)`).Error)

	t.Cleanup(func() {
		dbx.DB, dbx.LogDB = previousDB, previousLogDB
		common.SetDatabaseTypes(previousMain, previousLog)
		dbx.InitColumns()
		common.RedisEnabled = previousRedis
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})

	request := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	resp := testutil.ServeBufferedRoute(t, http.MethodPost, "/v1/chat/completions", []contract.Middleware{
		func(c contract.Context) {
			c.Set("username", "realuser")
			c.Next()
		},
	}, func(c contract.Context) {
		RecordErrorLog(c, 7, 1, "test-model", "token-a", "upstream 500", 0, 1, false, "default", nil, false)
		_ = c.JSON(http.StatusOK, common.H{"success": true})
	}, request)
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var row Log
	require.NoError(t, db.Where("user_id = ?", 7).First(&row).Error, "user error log keeps caller attribution")
	assert.Equal(t, "realuser", row.Username)
	assert.Equal(t, LogTypeError, row.Type)
}
