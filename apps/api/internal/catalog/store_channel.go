package channel

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/QuantumNous/new-api/internal/common"
	"github.com/QuantumNous/new-api/internal/common/dbx"
	"math/rand/v2"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/internal/constant"
	"github.com/QuantumNous/new-api/internal/logger"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"

	"github.com/samber/lo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Channel struct {
	Id                 int     `json:"id"`
	Type               int     `json:"type" gorm:"default:0"`
	Key                string  `json:"key" gorm:"not null"`
	OpenAIOrganization *string `json:"openai_organization"`
	TestModel          *string `json:"test_model"`
	Status             int     `json:"status" gorm:"default:1"`
	// Priority orders scheduling: route units of the highest-priority serving
	// channel are tried first, and static weight splits traffic inside a tier.
	// NULL reads as 0 so the zero value is the neutral tier.
	Priority *int64 `json:"priority"`
	// Weight is the channel-level default for its models. A model-level row in
	// channel_model_routing overrides it; route units inherit it at expansion.
	Weight             *int    `json:"weight"`
	Name               string  `json:"name" gorm:"index"`
	CreatedTime        int64   `json:"created_time" gorm:"bigint"`
	TestTime           int64   `json:"test_time" gorm:"bigint"`
	ResponseTime       int     `json:"response_time"` // in milliseconds
	BaseURL            *string `json:"base_url" gorm:"column:base_url;default:''"`
	Other              string  `json:"other"`
	Balance            float64 `json:"balance"` // in USD
	BalanceUpdatedTime int64   `json:"balance_updated_time" gorm:"bigint"`
	Models             string  `json:"models"`
	Group              string  `json:"group" gorm:"type:varchar(64);default:'default'"`
	UsedQuota          int64   `json:"used_quota" gorm:"bigint;default:0"`
	// UsedQuotaDisplay is the API-boundary rendering of UsedQuota in the
	// configured display currency. gorm:"-" so it is never a column; AfterFind
	// fills it on every read, so the frontend never divides by QuotaPerUnit.
	UsedQuotaDisplay float64 `json:"used_quota_display" gorm:"-"`
	ModelMapping     *string `json:"model_mapping" gorm:"type:text"`
	//MaxInputTokens     *int    `json:"max_input_tokens" gorm:"default:0"`
	StatusCodeMapping *string `json:"status_code_mapping" gorm:"type:varchar(1024);default:''"`
	AutoBan           *int    `json:"auto_ban" gorm:"default:0"`
	OtherInfo         string  `json:"other_info"`
	Tag               *string `json:"tag" gorm:"index"`
	Setting           *string `json:"setting" gorm:"type:text"` // 渠道额外设置
	ParamOverride     *string `json:"param_override" gorm:"type:text"`
	HeaderOverride    *string `json:"header_override" gorm:"type:text"`
	Remark            *string `json:"remark" gorm:"type:varchar(255)" validate:"max=255"`
	// add after v0.8.5
	ChannelInfo ChannelInfo `json:"channel_info" gorm:"type:json"`

	OtherSettings string `json:"settings" gorm:"column:settings"` // 其他设置，存储azure版本等不需要检索的信息，详见dto.ChannelOtherSettings

	// cache info
	Keys []string `json:"-" gorm:"-"`
}

type ChannelInfo struct {
	IsMultiKey             bool                  `json:"is_multi_key"`                        // 是否多Key模式
	MultiKeySize           int                   `json:"multi_key_size"`                      // 多Key模式下的Key数量
	MultiKeyStatusList     map[int]int           `json:"multi_key_status_list"`               // key状态列表，key index -> status
	MultiKeyDisabledReason map[int]string        `json:"multi_key_disabled_reason,omitempty"` // key禁用原因列表，key index -> reason
	MultiKeyDisabledTime   map[int]int64         `json:"multi_key_disabled_time,omitempty"`   // key禁用时间列表，key index -> time
	MultiKeyPollingIndex   int                   `json:"multi_key_polling_index"`             // 多Key模式下轮询的key索引
	MultiKeyMode           constant.MultiKeyMode `json:"multi_key_mode"`
}

type ChannelSortOptions struct {
	SortBy    string
	SortOrder string
	IDSort    bool
}

var channelSortColumns = map[string]string{
	"id":            "id",
	"name":          "name",
	"balance":       "balance",
	"response_time": "response_time",
	"test_time":     "test_time",
}

func NewChannelSortOptions(sortBy string, sortOrder string, idSort bool) ChannelSortOptions {
	normalizedSortBy := strings.ToLower(strings.TrimSpace(sortBy))
	normalizedSortOrder := strings.ToLower(strings.TrimSpace(sortOrder))
	if _, ok := channelSortColumns[normalizedSortBy]; !ok {
		normalizedSortBy = ""
		normalizedSortOrder = ""
	} else if normalizedSortOrder != "asc" {
		normalizedSortOrder = "desc"
	}

	return ChannelSortOptions{
		SortBy:    normalizedSortBy,
		SortOrder: normalizedSortOrder,
		IDSort:    idSort,
	}
}

func (options ChannelSortOptions) Apply(query *gorm.DB) *gorm.DB {
	if columnName, ok := channelSortColumns[options.SortBy]; ok {
		return query.Order(clause.OrderByColumn{
			Column: clause.Column{Name: columnName},
			Desc:   options.SortOrder != "asc",
		})
	}
	if options.IDSort {
		return query.Order(clause.OrderByColumn{
			Column: clause.Column{Name: "id"},
			Desc:   true,
		})
	}
	// The default used to be `priority desc`, back when priority ordered the
	// candidate list. Scheduling now reads route unit static weights, and the
	// column is gone, so the admin list falls back to the newest channel first.
	return query.Order(clause.OrderByColumn{
		Column: clause.Column{Name: "id"},
		Desc:   true,
	})
}

func resolveChannelSortOptions(idSort bool, sortOptions []ChannelSortOptions) ChannelSortOptions {
	if len(sortOptions) == 0 {
		return NewChannelSortOptions("", "", idSort)
	}
	options := sortOptions[0]
	options.IDSort = options.IDSort || idSort
	return options
}

func NormalizeChannelGroupFilter(group string) string {
	group = strings.TrimSpace(group)
	if group == "" || strings.EqualFold(group, "all") || strings.EqualFold(group, "null") {
		return ""
	}
	return group
}

func channelGroupFilterCondition() string {
	if common.UsingMainDatabase(common.DatabaseTypeMySQL) {
		return `CONCAT(',', ` + dbx.GroupCol() + `, ',') LIKE ? ESCAPE '!'`
	}
	return `(',' || ` + dbx.GroupCol() + ` || ',') LIKE ? ESCAPE '!'`
}

func channelGroupFilterPattern(group string) string {
	group = strings.NewReplacer(
		"!", "!!",
		"%", "!%",
		"_", "!_",
	).Replace(group)
	return "%," + group + ",%"
}

func ApplyChannelGroupFilter(query *gorm.DB, group string) *gorm.DB {
	group = NormalizeChannelGroupFilter(group)
	if group == "" {
		return query
	}
	return query.Where(channelGroupFilterCondition(), channelGroupFilterPattern(group))
}

// Value implements driver.Valuer interface
func (c ChannelInfo) Value() (driver.Value, error) {
	return common.Marshal(&c)
}

// Scan implements sql.Scanner interface
func (c *ChannelInfo) Scan(value interface{}) error {
	bytesValue, _ := value.([]byte)
	return common.Unmarshal(bytesValue, c)
}

func (channel *Channel) GetKeys() []string {
	if channel.Key == "" {
		return []string{}
	}
	if len(channel.Keys) > 0 {
		return channel.Keys
	}
	trimmed := strings.TrimSpace(channel.Key)
	// If the key starts with '[', try to parse it as a JSON array (e.g., for Vertex AI scenarios)
	if strings.HasPrefix(trimmed, "[") {
		var arr []json.RawMessage
		if err := common.Unmarshal([]byte(trimmed), &arr); err == nil {
			res := make([]string, len(arr))
			for i, v := range arr {
				res[i] = string(v)
			}
			return res
		}
	}
	// Otherwise, fall back to splitting by newline
	keys := strings.Split(strings.Trim(channel.Key, "\n"), "\n")
	return keys
}

func (channel *Channel) GetNextEnabledKey(model string) (string, int, *types.NewAPIError) {
	// If not in multi-key mode, return the original key string directly.
	if !channel.ChannelInfo.IsMultiKey {
		return channel.Key, 0, nil
	}

	keys := channel.GetKeys()
	if len(keys) == 0 {
		return "", 0, types.NewError(errors.New("no keys available"), types.ErrorCodeChannelNoAvailableKey)
	}

	lock := channelPollingLock(channel.Id)
	lock.Lock()
	defer lock.Unlock()

	statusList := channel.ChannelInfo.MultiKeyStatusList
	getStatus := func(idx int) int {
		if statusList == nil {
			return common.ChannelStatusEnabled
		}
		if status, ok := statusList[idx]; ok {
			return status
		}
		return common.ChannelStatusEnabled
	}
	statusEnabledIdx := make([]int, 0, len(keys))
	healthyIdx := make([]int, 0, len(keys))
	for i := range keys {
		if getStatus(i) != common.ChannelStatusEnabled {
			continue
		}
		statusEnabledIdx = append(statusEnabledIdx, i)
		if IsUnitSelectable(RouteKey{ChannelId: channel.Id, KeyIndex: i, Model: model}, ChannelHealthNow()) {
			healthyIdx = append(healthyIdx, i)
		}
	}
	if len(statusEnabledIdx) == 0 {
		return "", 0, types.NewError(errors.New("no enabled keys"), types.ErrorCodeChannelNoAvailableKey)
	}
	// If every usable key is isolated, keep the channel probeable. Channel
	// selection has already discounted the route; forcing a local retry failure
	// here would make a soft-isolated pool appear empty.
	enabledIdx := healthyIdx
	if len(enabledIdx) == 0 {
		enabledIdx = statusEnabledIdx
	}

	switch channel.ChannelInfo.MultiKeyMode {
	case constant.MultiKeyModeRandom:
		selectedIdx := enabledIdx[rand.IntN(len(enabledIdx))]
		return keys[selectedIdx], selectedIdx, nil
	case constant.MultiKeyModePolling:
		channelInfo, err := CacheGetChannelInfo(channel.Id)
		if err != nil {
			return "", 0, types.NewError(err, types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
		}
		defer func() {
			if common.DebugEnabled {
				logger.LogDebug(nil, "channel %d polling index: %d", channel.Id, channel.ChannelInfo.MultiKeyPollingIndex)
			}
			if !common.MemoryCacheEnabled {
				_ = channel.SaveChannelInfo()
			}
		}()
		start := channelInfo.MultiKeyPollingIndex
		if start < 0 || start >= len(keys) {
			start = 0
		}
		for i := 0; i < len(keys); i++ {
			idx := (start + i) % len(keys)
			for _, enabled := range enabledIdx {
				if idx == enabled {
					channel.ChannelInfo.MultiKeyPollingIndex = (idx + 1) % len(keys)
					return keys[idx], idx, nil
				}
			}
		}
		return keys[enabledIdx[0]], enabledIdx[0], nil
	default:
		return keys[enabledIdx[0]], enabledIdx[0], nil
	}
}

func (channel *Channel) SaveChannelInfo() error {
	return dbx.DB.Model(channel).Update("channel_info", channel.ChannelInfo).Error
}

func (channel *Channel) GetModels() []string {
	if channel.Models == "" {
		return []string{}
	}
	return strings.Split(strings.Trim(channel.Models, ","), ",")
}

func (channel *Channel) GetGroups() []string {
	if channel.Group == "" {
		return []string{}
	}
	groups := strings.Split(strings.Trim(channel.Group, ","), ",")
	for i, group := range groups {
		groups[i] = strings.TrimSpace(group)
	}
	return groups
}

func (channel *Channel) GetOtherInfo() map[string]interface{} {
	otherInfo := make(map[string]interface{})
	if channel.OtherInfo != "" {
		err := common.Unmarshal([]byte(channel.OtherInfo), &otherInfo)
		if err != nil {
			common.SysLog(fmt.Sprintf("failed to unmarshal other info: channel_id=%d, tag=%s, name=%s, error=%v", channel.Id, channel.GetTag(), channel.Name, err))
		}
	}
	return otherInfo
}

func (channel *Channel) SetOtherInfo(otherInfo map[string]interface{}) {
	otherInfoBytes, err := common.Marshal(otherInfo)
	if err != nil {
		common.SysLog(fmt.Sprintf("failed to marshal other info: channel_id=%d, tag=%s, name=%s, error=%v", channel.Id, channel.GetTag(), channel.Name, err))
		return
	}
	channel.OtherInfo = string(otherInfoBytes)
}

func (channel *Channel) GetTag() string {
	if channel.Tag == nil {
		return ""
	}
	return *channel.Tag
}

func (channel *Channel) GetAutoBan() bool {
	if channel.AutoBan == nil {
		return false
	}
	return *channel.AutoBan == 1
}

func (channel *Channel) Save() error {
	return dbx.DB.Save(channel).Error
}

// saveStatusState persists only the fields owned by the channel status flow.
// Keeping this allowlist here prevents a stale channel snapshot from
// overwriting credentials, accounting counters, or channel configuration.
func (channel *Channel) saveStatusState() error {
	return channel.SaveStatusStateWithTx(dbx.DB)
}

// SaveStatusStateWithTx is the tx-aware form of saveStatusState. It writes the
// same status-owned columns through the given transaction so callers can
// commit the channel row together with the gateway routing revision bump.
// Exported because the channel health capability (internal/catalog)
// owns the channel status mutation chain and must persist the row through the
// shared MutateGatewayRouting transaction.
func (channel *Channel) SaveStatusStateWithTx(tx *gorm.DB) error {
	if channel.Id == 0 {
		return errors.New("channel ID is 0")
	}
	updates := map[string]any{
		"status":     channel.Status,
		"other_info": channel.OtherInfo,
	}
	if channel.ChannelInfo.IsMultiKey {
		updates["channel_info"] = channel.ChannelInfo
	}
	return tx.Model(&Channel{}).Where("id = ?", channel.Id).Updates(updates).Error
}

// AfterFind fills the API-boundary display field so every channel payload (list,
// search, single) carries the converted amount without each handler repeating
// the math.
func (channel *Channel) AfterFind(_ *gorm.DB) error {
	channel.UsedQuotaDisplay = resolveChannelUsedQuotaDisplay(channel.UsedQuota)
	return nil
}

func (channel *Channel) BeforeCreate(_ *gorm.DB) error {
	if channel.AutoBan == nil {
		autoBan := 0
		channel.AutoBan = &autoBan
	}
	return nil
}

func GetAllChannels(startIdx int, num int, selectAll bool, idSort bool, sortOptions ...ChannelSortOptions) ([]*Channel, error) {
	var channels []*Channel
	var err error
	order := resolveChannelSortOptions(idSort, sortOptions)
	if selectAll {
		err = order.Apply(dbx.DB).Find(&channels).Error
	} else {
		err = order.Apply(dbx.DB).Limit(num).Offset(startIdx).Omit("key").Find(&channels).Error
	}
	return channels, err
}

func GetChannelsByTag(tag string, idSort bool, selectAll bool, sortOptions ...ChannelSortOptions) ([]*Channel, error) {
	var channels []*Channel
	order := resolveChannelSortOptions(idSort, sortOptions)
	query := order.Apply(dbx.DB.Where("tag = ?", tag))
	if !selectAll {
		query = query.Omit("key")
	}
	err := query.Find(&channels).Error
	return channels, err
}

func SearchChannels(keyword string, group string, model string, idSort bool, sortOptions ...ChannelSortOptions) ([]*Channel, error) {
	var channels []*Channel
	modelsCol := "`models`"

	// 如果是 PostgreSQL，使用双引号
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		modelsCol = `"models"`
	}

	baseURLCol := "`base_url`"
	// 如果是 PostgreSQL，使用双引号
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		baseURLCol = `"base_url"`
	}

	order := resolveChannelSortOptions(idSort, sortOptions)

	// 构造基础查询
	baseQuery := dbx.DB.Model(&Channel{}).Omit("key")

	// 构造WHERE子句
	whereClause := "(id = ? OR name LIKE ? OR " + dbx.KeyCol() + " = ? OR " + baseURLCol + " LIKE ?) AND " + modelsCol + " LIKE ?"
	args := []any{common.String2Int(keyword), "%" + keyword + "%", keyword, "%" + keyword + "%", "%" + model + "%"}
	baseQuery = ApplyChannelGroupFilter(baseQuery.Where(whereClause, args...), group)

	// 执行查询
	err := order.Apply(baseQuery).Find(&channels).Error
	if err != nil {
		return nil, err
	}
	return channels, nil
}

func GetChannelById(id int, selectAll bool) (*Channel, error) {
	channel := &Channel{Id: id}
	var err error = nil
	if selectAll {
		err = dbx.DB.First(channel, "id = ?", id).Error
	} else {
		err = dbx.DB.Omit("key").First(channel, "id = ?", id).Error
	}
	if err != nil {
		return nil, err
	}
	return channel, nil
}

// batchInsertWithTx creates every channel row and its derived ability rows
// inside the given transaction. MutateGatewayRouting owns the outer
// transaction, so a failure in any chunk rolls back all prior channel and
// ability rows together with the routing revision bump.
func batchInsertWithTx(tx *gorm.DB, channels []Channel) error {
	for _, chunk := range lo.Chunk(channels, 50) {
		if err := tx.Create(&chunk).Error; err != nil {
			return err
		}
		for _, channel_ := range chunk {
			if err := channel_.AddAbilities(tx); err != nil {
				return err
			}
			if err := SyncChannelModelRoutesWithTx(tx, channel_.Id); err != nil {
				return err
			}
		}
	}
	return nil
}

// BatchInsertChannels creates channels and their derived abilities under one
// MutateGatewayRouting revision so candidate-visible changes commit atomically.
// The caller must refresh the channel cache only after this returns nil.
func BatchInsertChannels(channels []Channel) error {
	if len(channels) == 0 {
		return nil
	}
	_, err := MutateGatewayRouting(func(tx *gorm.DB) error {
		return batchInsertWithTx(tx, channels)
	})
	return err
}

// batchDeleteWithTx deletes channel rows and their ability, route and route
// health rows inside the given transaction. MutateGatewayRouting owns the outer
// transaction so the deletes and the routing revision bump commit together.
func batchDeleteWithTx(tx *gorm.DB, ids []int) (int64, error) {
	var deletedCount int64
	for _, chunk := range lo.Chunk(ids, 200) {
		result := tx.Where("id in (?)", chunk).Delete(&Channel{})
		if result.Error != nil {
			return 0, result.Error
		}
		deletedCount += result.RowsAffected
		if err := deleteAbilitiesByChannelIDsWithTx(tx, chunk); err != nil {
			return 0, err
		}
		if err := deleteAliasRouteMembersByChannelIDsWithTx(tx, chunk); err != nil {
			return 0, err
		}
		if err := deleteUnitHealthByChannelIDsWithTx(tx, chunk); err != nil {
			return 0, err
		}
		if err := DeleteChannelModelRoutesByChannelIDsWithTx(tx, chunk); err != nil {
			return 0, err
		}
	}
	return deletedCount, nil
}

// BatchDeleteChannels removes channels and their abilities under one
// MutateGatewayRouting revision. The caller must refresh the channel cache
// only after this returns nil.
func BatchDeleteChannels(ids []int) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	var deletedCount int64
	_, err := MutateGatewayRouting(func(tx *gorm.DB) error {
		var dErr error
		deletedCount, dErr = batchDeleteWithTx(tx, ids)
		return dErr
	})
	if err != nil {
		return 0, err
	}
	return deletedCount, nil
}

// GetPriority is the channel's scheduling tier: higher tiers are tried first.
// NULL reads as 0, the neutral tier.
func (channel *Channel) GetPriority() int64 {
	if channel.Priority == nil {
		return 0
	}
	return *channel.Priority
}

func (channel *Channel) GetBaseURL() string {
	if channel.BaseURL == nil {
		return ""
	}
	url := *channel.BaseURL
	if url == "" {
		url = constant.ChannelBaseURLs[channel.Type]
	}
	return url
}

func (channel *Channel) GetModelMapping() string {
	if channel.ModelMapping == nil {
		return ""
	}
	return *channel.ModelMapping
}

func (channel *Channel) GetStatusCodeMapping() string {
	if channel.StatusCodeMapping == nil {
		return ""
	}
	return *channel.StatusCodeMapping
}

func (channel *Channel) insertWithTx(tx *gorm.DB) error {
	if err := tx.Create(channel).Error; err != nil {
		return err
	}
	if err := channel.AddAbilities(tx); err != nil {
		return err
	}
	// Selection reads route units, not abilities, so a channel whose route rows
	// were never written is invisible to routing until the next full seed.
	return SyncChannelModelRoutesWithTx(tx, channel.Id)
}

func (channel *Channel) Insert() error {
	_, err := MutateGatewayRouting(func(tx *gorm.DB) error {
		return channel.insertWithTx(tx)
	})
	return err
}

func (channel *Channel) updateWithTx(tx *gorm.DB) error {
	// The previous default weight is what "still inheriting" is measured against
	// in syncChannelWeightToRoutes, so it must be read before the update.
	var previous Channel
	if err := tx.Select("weight").Where("id = ?", channel.Id).Take(&previous).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		previous.Weight = nil
	}
	if channel.ChannelInfo.IsMultiKey {
		keyStr := channel.Key
		if keyStr == "" {
			var existing Channel
			if err := tx.First(&existing, "id = ?", channel.Id).Error; err == nil {
				keyStr = existing.Key
			}
		}
		trimmed := strings.TrimSpace(keyStr)
		keys := []string{}
		if trimmed != "" {
			keys = strings.Split(strings.Trim(keyStr, "\n"), "\n")
			if strings.HasPrefix(trimmed, "[") {
				var arr []json.RawMessage
				if err := common.Unmarshal([]byte(trimmed), &arr); err == nil {
					keys = make([]string, len(arr))
					for i, value := range arr {
						keys[i] = string(value)
					}
				}
			}
		}
		channel.ChannelInfo.MultiKeySize = len(keys)
		if channel.ChannelInfo.MultiKeyStatusList != nil {
			for idx := range channel.ChannelInfo.MultiKeyStatusList {
				if idx >= channel.ChannelInfo.MultiKeySize {
					delete(channel.ChannelInfo.MultiKeyStatusList, idx)
				}
			}
		}
	}
	if err := tx.Model(channel).Updates(channel).Error; err != nil {
		return err
	}
	if err := deleteUnitHealthOutsideKeyRangeWithTx(tx, channel.Id, channel.ChannelInfo.MultiKeySize); err != nil {
		return err
	}
	if channel.ChannelInfo.IsMultiKey {
		if err := deleteAliasRouteMembersOutsideKeyRangeWithTx(tx, channel.Id, channel.ChannelInfo.MultiKeySize); err != nil {
			return err
		}
	}
	if err := tx.First(channel, "id = ?", channel.Id).Error; err != nil {
		return err
	}
	if err := channel.UpdateAbilities(tx); err != nil {
		return err
	}
	// An edit that changes models, groups or key count changes the route unit set;
	// syncing here is what keeps the selector's view of this channel current.
	if err := SyncChannelModelRoutesWithTx(tx, channel.Id); err != nil {
		return err
	}
	// SyncChannelModelRoutesWithTx preserves existing per-unit weights by design,
	// so a changed channel default must be projected onto the units that were
	// still inheriting it — otherwise the footer's Weight control would only
	// change the displayed number, never the traffic split.
	return syncChannelWeightToRoutes(tx, channel.Id, previous.Weight, channel.Weight)
}

func (channel *Channel) Update() error {
	_, err := MutateGatewayRouting(func(tx *gorm.DB) error {
		return channel.updateWithTx(tx)
	})
	return err
}

func (channel *Channel) UpdateResponseTime(responseTime int64) {
	err := dbx.DB.Model(channel).Select("response_time", "test_time").Updates(Channel{
		TestTime:     common.GetTimestamp(),
		ResponseTime: int(responseTime),
	}).Error
	if err != nil {
		common.SysLog(fmt.Sprintf("failed to update response time: channel_id=%d, error=%v", channel.Id, err))
	}
}

func (channel *Channel) UpdateBalance(balance float64) {
	err := dbx.DB.Model(channel).Select("balance_updated_time", "balance").Updates(Channel{
		BalanceUpdatedTime: common.GetTimestamp(),
		Balance:            balance,
	}).Error
	if err != nil {
		common.SysLog(fmt.Sprintf("failed to update balance: channel_id=%d, error=%v", channel.Id, err))
	}
}

func (channel *Channel) deleteWithTx(tx *gorm.DB) error {
	if err := tx.Delete(channel).Error; err != nil {
		return err
	}
	if err := deleteAbilitiesWithTx(tx, channel.Id); err != nil {
		return err
	}
	if err := deleteAliasRouteMembersByChannelIDsWithTx(tx, []int{channel.Id}); err != nil {
		return err
	}
	// Override rows would otherwise outlive their channel forever: the admin
	// endpoints resolve the channel first and 404, so nothing else clears them.
	if err := tx.Where("channel_id = ?", channel.Id).Delete(&ChannelModelRouting{}).Error; err != nil {
		return err
	}
	// The channel row is already gone, so this sync deletes its route rows: a
	// stale route unit would keep the deleted channel selectable.
	if err := SyncChannelModelRoutesWithTx(tx, channel.Id); err != nil {
		return err
	}
	return deleteUnitHealthByChannelIDsWithTx(tx, []int{channel.Id})
}

func (channel *Channel) Delete() error {
	_, err := MutateGatewayRouting(func(tx *gorm.DB) error {
		return channel.deleteWithTx(tx)
	})
	return err
}

// PollingLockFn is the channel polling-lock entry point. The capability package
// internal/catalog injects the real implementation from its init
// (see status_store.go); model cannot import the capability without creating an
// import cycle, so the dependency points the other way. When nil (capability not
// loaded, e.g. in model-only tests) GetNextEnabledKey falls back to a sync.Map so
// multi-key polling stays correct without the capability.
var PollingLockFn func(channelId int) *sync.Mutex

// RegisterPollingLockFunc installs the capability's GetChannelPollingLock
// implementation. Called once by internal/catalog in its init.
func RegisterPollingLockFunc(f func(int) *sync.Mutex) {
	PollingLockFn = f
}

// channelPollingLock returns the per-channel polling mutex.
// If the capability has registered its implementation, it delegates; otherwise
// it uses a local sync.Map so multi-key polling works without the capability
// (e.g. in model-only tests).
var storeChannelPollingLocks sync.Map

func channelPollingLock(channelId int) *sync.Mutex {
	if PollingLockFn != nil {
		return PollingLockFn(channelId)
	}
	// Fallback for tests / capability-absent builds.
	if lock, exists := storeChannelPollingLocks.Load(channelId); exists {
		return lock.(*sync.Mutex)
	}
	newLock := &sync.Mutex{}
	actual, _ := storeChannelPollingLocks.LoadOrStore(channelId, newLock)
	return actual.(*sync.Mutex)
}

// UpdateChannelStatusFn is the channel-status mutation entry point. The
// capability package internal/catalog injects the real
// implementation from its init (see status_store.go); model cannot import the
// capability without creating an import cycle, so the dependency points the
// other way. When nil (capability not loaded, e.g. in model-only tests) the
// call falls back to the legacy local implementation below.
var UpdateChannelStatusFn func(channelId int, usingKey string, status int, reason string) bool

// RegisterUpdateChannelStatusFunc installs the capability's
// StoreUpdateChannelStatus implementation. Called once by
// internal/catalog in its init.
func RegisterUpdateChannelStatusFunc(f func(int, string, int, string) bool) {
	UpdateChannelStatusFn = f
}

// StoreUpdateChannelStatus mutates the channel status (and, for multi-key channels,
// the per-key status) inside a MutateGatewayRouting transaction. When the
// capability has registered its implementation it delegates; otherwise it
// falls back to the legacy local implementation so model-only tests keep
// working without the capability package loaded.
func StoreUpdateChannelStatus(channelId int, usingKey string, status int, reason string) bool {
	if UpdateChannelStatusFn != nil {
		return UpdateChannelStatusFn(channelId, usingKey, status, reason)
	}
	return legacyUpdateChannelStatus(channelId, usingKey, status, reason)
}

// HandlerMultiKeyUpdate applies a status change to one key of a multi-key
// channel, updating the per-key status maps and deriving the channel-level
// status. Exported so the channel health capability (which owns the status
// mutation chain) can call it without duplicating the logic.
func HandlerMultiKeyUpdate(channel *Channel, usingKey string, status int, reason string) {
	keys := channel.GetKeys()
	if len(keys) == 0 {
		channel.Status = status
		return
	}
	keyIndex := -1
	for i, key := range keys {
		if key == usingKey {
			keyIndex = i
			break
		}
	}
	if keyIndex < 0 {
		if usingKey != "" {
			common.SysLog(fmt.Sprintf("failed to update multi-key status: channel_id=%d, using key not found", channel.Id))
			return
		}
		channel.Status = status
		info := channel.GetOtherInfo()
		info["status_reason"] = reason
		info["status_time"] = common.GetTimestamp()
		channel.SetOtherInfo(info)
		return
	}
	if channel.ChannelInfo.MultiKeyStatusList == nil {
		channel.ChannelInfo.MultiKeyStatusList = make(map[int]int)
	}
	if status == common.ChannelStatusEnabled {
		delete(channel.ChannelInfo.MultiKeyStatusList, keyIndex)
	} else {
		channel.ChannelInfo.MultiKeyStatusList[keyIndex] = status
		if channel.ChannelInfo.MultiKeyDisabledReason == nil {
			channel.ChannelInfo.MultiKeyDisabledReason = make(map[int]string)
		}
		if channel.ChannelInfo.MultiKeyDisabledTime == nil {
			channel.ChannelInfo.MultiKeyDisabledTime = make(map[int]int64)
		}
		channel.ChannelInfo.MultiKeyDisabledReason[keyIndex] = reason
		channel.ChannelInfo.MultiKeyDisabledTime[keyIndex] = common.GetTimestamp()
	}
	if !HasEnabledMultiKey(keys, channel.ChannelInfo.MultiKeyStatusList) {
		channel.Status = common.ChannelStatusAutoDisabled
		info := channel.GetOtherInfo()
		info["status_reason"] = "All keys are disabled"
		info["status_time"] = common.GetTimestamp()
		channel.SetOtherInfo(info)
	} else if status == common.ChannelStatusEnabled {
		channel.Status = common.ChannelStatusEnabled
	}
}

// HasEnabledMultiKey reports whether any key in keys is still enabled.
// Exported for the channel health capability.
func HasEnabledMultiKey(keys []string, statusList map[int]int) bool {
	for i := range keys {
		if statusList == nil {
			return true
		}
		status, ok := statusList[i]
		if !ok || status == common.ChannelStatusEnabled {
			return true
		}
	}
	return false
}

// storeChannelStatusLock guards the cache-refresh section of the legacy
// StoreUpdateChannelStatus fallback. The capability owns its own copy.
var storeChannelStatusLock sync.Mutex

// legacyUpdateChannelStatus is the fallback used when the capability package
// is not loaded (e.g. model-only tests). It mirrors the capability
// implementation using only model-internal symbols.
func legacyUpdateChannelStatus(channelId int, usingKey string, status int, reason string) bool {
	if common.MemoryCacheEnabled {
		storeChannelStatusLock.Lock()
		defer storeChannelStatusLock.Unlock()
	}
	pollingLock := channelPollingLock(channelId)
	pollingLock.Lock()
	defer pollingLock.Unlock()

	channel, err := GetChannelById(channelId, true)
	if err != nil || channel == nil {
		return false
	}
	if channel.Status == status {
		return false
	}

	shouldUpdateAbilities := false
	if channel.ChannelInfo.IsMultiKey {
		beforeStatus := channel.Status
		HandlerMultiKeyUpdate(channel, usingKey, status, reason)
		if beforeStatus != channel.Status {
			shouldUpdateAbilities = true
		}
	} else {
		info := channel.GetOtherInfo()
		info["status_reason"] = reason
		info["status_time"] = common.GetTimestamp()
		channel.SetOtherInfo(info)
		channel.Status = status
		shouldUpdateAbilities = true
	}

	_, mutateErr := MutateGatewayRouting(func(tx *gorm.DB) error {
		if err := channel.SaveStatusStateWithTx(tx); err != nil {
			return err
		}
		if shouldUpdateAbilities {
			enabled := channel.Status == common.ChannelStatusEnabled
			if err := UpdateAbilityStatusWithTx(tx, channelId, enabled); err != nil {
				return err
			}
			if err := SyncChannelModelRoutesWithTx(tx, channelId); err != nil {
				return err
			}
		}
		return nil
	})
	if mutateErr != nil {
		common.SysLog(fmt.Sprintf("failed to update channel status: channel_id=%d, status=%d, error=%v", channel.Id, status, mutateErr))
		return false
	}
	if common.MemoryCacheEnabled {
		committed, loadErr := GetChannelById(channelId, true)
		if loadErr != nil || committed == nil {
			return true
		}
		if committed.ChannelInfo.IsMultiKey {
			CacheUpdateChannelStatus(channelId, committed.Status)
		} else if committed.Status == status {
			CacheUpdateChannelStatus(channelId, status)
		} else {
			CacheUpdateChannelStatus(channelId, committed.Status)
		}
	}
	return true
}

// UpdateAbilityStatusWithTx is the tx-aware form of UpdateAbilityStatus.
// It writes the enabled column for every ability row of the channel through the
// given transaction so callers can commit it together with the channel status
// and the gateway routing revision bump.
// Exported because the channel health capability (internal/catalog)
// owns the channel status mutation chain and must update abilities through the
// shared MutateGatewayRouting transaction.
func UpdateAbilityStatusWithTx(tx *gorm.DB, channelId int, status bool) error {
	return updateAbilityStatusWithTx(tx, channelId, status)
}

// EnableChannelByTag flips the status of every channel carrying tag to enabled
// and updates the derived abilities inside one MutateGatewayRouting revision, so
// the channel rows, ability rows and routing revision commit together. The
// caller must refresh the channel cache only after this returns nil.
func EnableChannelByTag(tag string) error {
	_, err := MutateGatewayRouting(func(tx *gorm.DB) error {
		if err := tx.Model(&Channel{}).Where("tag = ?", tag).Update("status", common.ChannelStatusEnabled).Error; err != nil {
			return err
		}
		if err := updateAbilityStatusByTagWithTx(tx, tag, true); err != nil {
			return err
		}
		// Status changes are per channel, so the route rows of every channel
		// carrying the tag have to be resynced for selection to see the change.
		var ids []int
		if err := tx.Model(&Channel{}).Where("tag = ?", tag).Pluck("id", &ids).Error; err != nil {
			return err
		}
		for _, id := range ids {
			if err := SyncChannelModelRoutesWithTx(tx, id); err != nil {
				return err
			}
		}
		return nil
	})
	return err
}

// DisableChannelByTag flips the status of every channel carrying tag to
// manually disabled and updates the derived abilities inside one
// MutateGatewayRouting revision. The caller must refresh the channel cache
// only after this returns nil.
func DisableChannelByTag(tag string) error {
	_, err := MutateGatewayRouting(func(tx *gorm.DB) error {
		if err := tx.Model(&Channel{}).Where("tag = ?", tag).Update("status", common.ChannelStatusManuallyDisabled).Error; err != nil {
			return err
		}
		if err := updateAbilityStatusByTagWithTx(tx, tag, false); err != nil {
			return err
		}
		var ids []int
		if err := tx.Model(&Channel{}).Where("tag = ?", tag).Pluck("id", &ids).Error; err != nil {
			return err
		}
		for _, id := range ids {
			if err := SyncChannelModelRoutesWithTx(tx, id); err != nil {
				return err
			}
		}
		return nil
	})
	return err
}

// EditChannelByTag applies route-visible mutations to every channel carrying
// tag inside one MutateGatewayRouting revision. Channel row updates and derived
// ability updates commit together with the routing revision bump. The caller
// must refresh the channel cache only after this returns nil.
func EditChannelByTag(tag string, newTag *string, modelMapping *string, models *string, group *string, paramOverride *string, headerOverride *string) error {
	updateData := Channel{}
	shouldReCreateAbilities := false
	updatedTag := tag
	if newTag != nil && *newTag != tag {
		updateData.Tag = newTag
		updatedTag = *newTag
	}
	if modelMapping != nil {
		updateData.ModelMapping = modelMapping
	}
	if models != nil && *models != "" {
		shouldReCreateAbilities = true
		updateData.Models = *models
	}
	if group != nil && *group != "" {
		shouldReCreateAbilities = true
		updateData.Group = *group
	}
	if paramOverride != nil {
		updateData.ParamOverride = paramOverride
	}
	if headerOverride != nil {
		updateData.HeaderOverride = headerOverride
	}

	_, err := MutateGatewayRouting(func(tx *gorm.DB) error {
		if err := tx.Model(&Channel{}).Where("tag = ?", tag).Updates(updateData).Error; err != nil {
			return err
		}
		if shouldReCreateAbilities {
			channels, err := GetChannelsByTag(updatedTag, false, false)
			if err != nil {
				return err
			}
			for _, channel := range channels {
				if err := channel.UpdateAbilities(tx); err != nil {
					return fmt.Errorf("failed to update abilities: channel_id=%d, tag=%s, error=%w", channel.Id, channel.GetTag(), err)
				}
				if err := SyncChannelModelRoutesWithTx(tx, channel.Id); err != nil {
					return err
				}
			}
		} else {
			if err := updateAbilityByTagWithTx(tx, tag, newTag); err != nil {
				return err
			}
			var ids []int
			if err := tx.Model(&Channel{}).Where("tag = ?", updatedTag).Pluck("id", &ids).Error; err != nil {
				return err
			}
			for _, id := range ids {
				if err := SyncChannelModelRoutesWithTx(tx, id); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return err
}

// The batch queue lives in dbx but the write targets this domain's rows, so the
// flusher is registered beside the writer it calls.
func init() {
	dbx.RegisterChannelUsedQuotaFlusher(func(deltas map[int]int) {
		for id, delta := range deltas {
			updateChannelUsedQuota(id, delta)
		}
	})
}

func UpdateChannelUsedQuota(id int, quota int) {
	if common.BatchUpdateEnabled {
		dbx.AddNewRecord(dbx.BatchUpdateTypeChannelUsedQuota, id, quota)
		return
	}
	updateChannelUsedQuota(id, quota)
}

func updateChannelUsedQuota(id int, quota int) {
	err := dbx.DB.Model(&Channel{}).Where("id = ?", id).Update("used_quota", gorm.Expr("used_quota + ?", quota)).Error
	if err != nil {
		common.SysLog(fmt.Sprintf("failed to update channel used quota: channel_id=%d, delta_quota=%d, error=%v", id, quota, err))
	}
}

// deleteChannelByStatusWithTx deletes abilities before channel rows so the
// post-delete channel subquery cannot lose the IDs it needs to match.
func deleteChannelByStatusWithTx(tx *gorm.DB, status int64) (int64, error) {
	var ids []int
	if err := tx.Model(&Channel{}).Where("status = ?", status).Pluck("id", &ids).Error; err != nil {
		return 0, err
	}
	if err := deleteAbilitiesByChannelIDsWithTx(tx, ids); err != nil {
		return 0, err
	}
	if err := deleteUnitHealthByChannelIDsWithTx(tx, ids); err != nil {
		return 0, err
	}
	if err := DeleteChannelModelRoutesByChannelIDsWithTx(tx, ids); err != nil {
		return 0, err
	}
	result := tx.Where("status = ?", status).Delete(&Channel{})
	return result.RowsAffected, result.Error
}

// DeleteChannelByStatus removes channels and their abilities matching status
// under one MutateGatewayRouting revision. The caller must refresh the channel
// cache only after this returns nil.
func DeleteChannelByStatus(status int64) (int64, error) {
	var deletedCount int64
	_, err := MutateGatewayRouting(func(tx *gorm.DB) error {
		var dErr error
		deletedCount, dErr = deleteChannelByStatusWithTx(tx, status)
		return dErr
	})
	if err != nil {
		return 0, err
	}
	return deletedCount, nil
}

// DeleteDisabledChannel removes auto-disabled and manually-disabled channels
// and their abilities under one MutateGatewayRouting revision. The caller must
// refresh the channel cache only after this returns nil.
func DeleteDisabledChannel() (int64, error) {
	var deletedCount int64
	_, err := MutateGatewayRouting(func(tx *gorm.DB) error {
		var dErr error
		deletedCount, dErr = deleteDisabledChannelWithTx(tx)
		return dErr
	})
	if err != nil {
		return 0, err
	}
	return deletedCount, nil
}

// deleteDisabledChannelWithTx deletes abilities before channel rows so both
// disabled statuses are removed atomically.
func deleteDisabledChannelWithTx(tx *gorm.DB) (int64, error) {
	var ids []int
	if err := tx.Model(&Channel{}).
		Where("status = ? or status = ?", common.ChannelStatusAutoDisabled, common.ChannelStatusManuallyDisabled).
		Pluck("id", &ids).Error; err != nil {
		return 0, err
	}
	if err := deleteAbilitiesByChannelIDsWithTx(tx, ids); err != nil {
		return 0, err
	}
	if err := deleteUnitHealthByChannelIDsWithTx(tx, ids); err != nil {
		return 0, err
	}
	if err := DeleteChannelModelRoutesByChannelIDsWithTx(tx, ids); err != nil {
		return 0, err
	}
	result := tx.Where("status = ? or status = ?", common.ChannelStatusAutoDisabled, common.ChannelStatusManuallyDisabled).Delete(&Channel{})
	return result.RowsAffected, result.Error
}

func GetPaginatedChannelTags(query *gorm.DB, offset int, limit int) ([]*string, error) {
	var tags []*string
	err := query.
		Select("DISTINCT tag").
		Where("tag is not null AND tag != ''").
		Order(clause.OrderByColumn{Column: clause.Column{Name: "tag"}}).
		Offset(offset).
		Limit(limit).
		Find(&tags).Error
	return tags, err
}

func SearchTags(keyword string, group string, model string) ([]*string, error) {
	var tags []*string
	modelsCol := "`models`"

	// 如果是 PostgreSQL，使用双引号
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		modelsCol = `"models"`
	}

	baseURLCol := "`base_url`"
	// 如果是 PostgreSQL，使用双引号
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		baseURLCol = `"base_url"`
	}

	// The subquery only feeds DISTINCT tag, so its order never reaches the caller.
	// It used to be `priority desc`, and that column is retired; newest-first is
	// what ChannelSortOptions.Apply now defaults to. The old idSort parameter
	// selected between two orders that are now the same one, so it is gone.
	const order = "id desc"

	// 构造基础查询
	baseQuery := dbx.DB.Model(&Channel{}).Omit("key")

	// 构造WHERE子句
	whereClause := "(id = ? OR name LIKE ? OR " + dbx.KeyCol() + " = ? OR " + baseURLCol + " LIKE ?) AND " + modelsCol + " LIKE ?"
	args := []any{common.String2Int(keyword), "%" + keyword + "%", keyword, "%" + keyword + "%", "%" + model + "%"}
	baseQuery = ApplyChannelGroupFilter(baseQuery.Where(whereClause, args...), group)

	subQuery := baseQuery.
		Select("tag").
		Where("tag != ''").
		Order(order)

	err := dbx.DB.Table("(?) as sub", subQuery).
		Select("DISTINCT tag").
		Find(&tags).Error

	if err != nil {
		return nil, err
	}

	return tags, nil
}

func (channel *Channel) ValidateSettings() error {
	channelParams := &dto.ChannelSettings{}
	if channel.Setting != nil && *channel.Setting != "" {
		err := common.Unmarshal([]byte(*channel.Setting), channelParams)
		if err != nil {
			return err
		}
	}
	if _, err := common.ParseProxyURLStrict(channelParams.Proxy); err != nil {
		return fmt.Errorf("invalid channel proxy: %w", err)
	}
	if err := channelParams.ValidateHTTPTransport(); err != nil {
		return err
	}
	if err := channelParams.ValidatePreset(); err != nil {
		return err
	}
	channelOtherSettings := &dto.ChannelOtherSettings{}
	if channel.OtherSettings != "" {
		err := common.UnmarshalJsonStr(channel.OtherSettings, channelOtherSettings)
		if err != nil {
			return err
		}
	}
	if channel.Type == constant.ChannelTypeAdvancedCustom {
		if channelOtherSettings.AdvancedCustom == nil {
			return fmt.Errorf("advanced_custom is required")
		}
	}
	if channelOtherSettings.AdvancedCustom != nil {
		if err := channelOtherSettings.AdvancedCustom.Validate(); err != nil {
			return err
		}
	}
	if channelOtherSettings.ProbePolicy != nil {
		if err := channelOtherSettings.ProbePolicy.Validate(); err != nil {
			return err
		}
	}
	if channel.Type == constant.ChannelTypeAdvancedCustom && channelOtherSettings.UpstreamModelUpdateCheckEnabled {
		if _, ok := channelOtherSettings.AdvancedCustom.ModelListRoute(); !ok {
			return fmt.Errorf("advanced custom channels require a %s route when upstream model update checks are enabled", dto.AdvancedCustomModelListPath)
		}
	}
	return nil
}

func (channel *Channel) GetSetting() dto.ChannelSettings {
	setting := dto.ChannelSettings{}
	if channel.Setting != nil && *channel.Setting != "" {
		err := common.Unmarshal([]byte(*channel.Setting), &setting)
		if err != nil {
			common.SysLog(fmt.Sprintf("failed to unmarshal setting: channel_id=%d, error=%v", channel.Id, err))
			channel.Setting = nil // 清空设置以避免后续错误
			_ = channel.Save()    // 保存修改
		}
	}
	return setting
}

func (channel *Channel) SetSetting(setting dto.ChannelSettings) {
	settingBytes, err := common.Marshal(setting)
	if err != nil {
		common.SysLog(fmt.Sprintf("failed to marshal setting: channel_id=%d, error=%v", channel.Id, err))
		return
	}
	channel.Setting = common.GetPointer[string](string(settingBytes))
}

func (channel *Channel) GetOtherSettings() dto.ChannelOtherSettings {
	setting := dto.ChannelOtherSettings{}
	if channel.OtherSettings != "" {
		err := common.UnmarshalJsonStr(channel.OtherSettings, &setting)
		if err != nil {
			common.SysLog(fmt.Sprintf("failed to unmarshal setting: channel_id=%d, error=%v", channel.Id, err))
			channel.OtherSettings = "{}" // 清空设置以避免后续错误
			_ = channel.Save()           // 保存修改
		}
	}
	return setting
}

func (channel *Channel) SetOtherSettings(setting dto.ChannelOtherSettings) {
	settingBytes, err := common.Marshal(setting)
	if err != nil {
		common.SysLog(fmt.Sprintf("failed to marshal setting: channel_id=%d, error=%v", channel.Id, err))
		return
	}
	channel.OtherSettings = string(settingBytes)
}

func (channel *Channel) GetParamOverride() map[string]interface{} {
	paramOverride := make(map[string]interface{})
	if channel.ParamOverride != nil && *channel.ParamOverride != "" {
		err := common.Unmarshal([]byte(*channel.ParamOverride), &paramOverride)
		if err != nil {
			common.SysLog(fmt.Sprintf("failed to unmarshal param override: channel_id=%d, error=%v", channel.Id, err))
		}
	}
	return paramOverride
}

func (channel *Channel) GetHeaderOverride() map[string]interface{} {
	headerOverride := make(map[string]interface{})
	if channel.HeaderOverride != nil && *channel.HeaderOverride != "" {
		err := common.Unmarshal([]byte(*channel.HeaderOverride), &headerOverride)
		if err != nil {
			common.SysLog(fmt.Sprintf("failed to unmarshal header override: channel_id=%d, error=%v", channel.Id, err))
		}
	}
	return headerOverride
}

func GetChannelsByIds(ids []int) ([]*Channel, error) {
	var channels []*Channel
	err := dbx.DB.Where("id in (?)", ids).Find(&channels).Error
	return channels, err
}

// BatchSetChannelTag re-tags channels and rebuilds their ability rows under
// one MutateGatewayRouting transaction: the ability rows carry the channel
// tag, so the rebuild must read the freshly written tag through the same
// transaction (a pooled read would see the pre-update tag), and the whole
// route-visible change commits with a single gateway routing revision bump.
func BatchSetChannelTag(ids []int, tag *string) error {
	_, err := MutateGatewayRouting(func(tx *gorm.DB) error {
		if err := tx.Model(&Channel{}).Where("id in (?)", ids).Update("tag", tag).Error; err != nil {
			return err
		}
		var channels []*Channel
		if err := tx.Where("id in (?)", ids).Find(&channels).Error; err != nil {
			return err
		}
		for _, channel := range channels {
			if err := channel.UpdateAbilities(tx); err != nil {
				return fmt.Errorf("failed to update abilities: channel_id=%d, error=%w", channel.Id, err)
			}
			if err := SyncChannelModelRoutesWithTx(tx, channel.Id); err != nil {
				return err
			}
		}
		return nil
	})
	return err
}

// CountAllChannels returns total channels in DB
func CountAllChannels() (int64, error) {
	var total int64
	err := dbx.DB.Model(&Channel{}).Count(&total).Error
	return total, err
}

// CountAllTags returns number of non-empty distinct tags
func CountAllTags() (int64, error) {
	return CountChannelTags(dbx.DB.Model(&Channel{}))
}

// GetAllTags returns every non-empty tag in use, without loading channels.
func GetAllTags() ([]string, error) {
	var tags []string
	err := dbx.DB.Model(&Channel{}).
		Where("tag is not null AND tag != ''").
		Distinct("tag").
		Order("tag").
		Pluck("tag", &tags).Error
	return tags, err
}

func CountChannelTags(query *gorm.DB) (int64, error) {
	var total int64
	err := query.Where("tag is not null AND tag != ''").Distinct("tag").Count(&total).Error
	return total, err
}
