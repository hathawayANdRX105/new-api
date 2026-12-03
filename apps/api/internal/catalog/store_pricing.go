package channel

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	ratio_setting "github.com/QuantumNous/new-api/internal/catalog/configure_ratio"
	"github.com/QuantumNous/new-api/internal/common"
	"github.com/QuantumNous/new-api/internal/common/dbx"
	"github.com/QuantumNous/new-api/internal/constant"
	"github.com/QuantumNous/new-api/internal/types"
	"github.com/QuantumNous/new-api/relaykit/dto"
)

// OnResolveTieredBilling reports the tiered-expression pricing configured for a
// model. The billing domain owns that setting and already imports this package,
// so it registers the lookup from its own init() instead of catalog importing
// billing. Unregistered means no tiered expression, the same result the
// non-tiered branch produced before.
var OnResolveTieredBilling func(model string) (mode string, expr string, ok bool)
var OnResolveContextTier func(model string) (string, bool)
var OnResolveContextTierPerCall func(model string) (string, bool)

type Pricing struct {
	ModelName                 string                  `json:"model_name"`
	Description               string                  `json:"description,omitempty"`
	Icon                      string                  `json:"icon,omitempty"`
	Tags                      string                  `json:"tags,omitempty"`
	VendorID                  int                     `json:"vendor_id,omitempty"`
	QuotaType                 int                     `json:"quota_type"`
	ModelRatio                float64                 `json:"model_ratio"`
	ModelPrice                float64                 `json:"model_price"`
	OwnerBy                   string                  `json:"owner_by"`
	CompletionRatio           float64                 `json:"completion_ratio"`
	CacheRatio                *float64                `json:"cache_ratio,omitempty"`
	CreateCacheRatio          *float64                `json:"create_cache_ratio,omitempty"`
	ImageRatio                *float64                `json:"image_ratio,omitempty"`
	AudioRatio                *float64                `json:"audio_ratio,omitempty"`
	AudioCompletionRatio      *float64                `json:"audio_completion_ratio,omitempty"`
	EnableGroup               []string                `json:"enable_groups"`
	SupportedEndpointTypes    []constant.EndpointType `json:"supported_endpoint_types"`
	BillingMode               string                  `json:"billing_mode,omitempty"`
	BillingExpr               string                  `json:"billing_expr,omitempty"`
	BillingContextTier        string                  `json:"billing_context_tier,omitempty"`
	BillingContextTierPerCall string                  `json:"billing_context_tier_per_call,omitempty"`
	PricingVersion            string                  `json:"pricing_version,omitempty"`
}

type PricingVendor struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Icon        string `json:"icon,omitempty"`
}

var (
	// pricingMap, vendorsList, supportedEndpointMap and lastGetPricingTime are
	// the pricing cache. Every read and write MUST hold updatePricingLock
	// (RLock for reads, Lock for writes): the writers replace the slice headers
	// wholesale (InvalidatePricingCache on every channel sync, updatePricing on
	// rebuild), so an unsynchronized reader can observe a torn header - a new
	// backing-array pointer spliced with a stale length - and panic with a nil
	// dereference or out-of-range read, surfacing as an intermittent HTTP 500.
	pricingMap           []Pricing
	vendorsList          []PricingVendor
	supportedEndpointMap map[string]common.EndpointInfo
	lastGetPricingTime   time.Time
	updatePricingLock    sync.RWMutex

	// 缓存映射：模型名 -> 启用分组 / 计费类型
	modelEnableGroups     = make(map[string][]string)
	modelQuotaTypeMap     = make(map[string]int)
	modelEnableGroupsLock = sync.RWMutex{}
)

var (
	modelSupportEndpointTypes = make(map[string][]constant.EndpointType)
	modelSupportEndpointsLock = sync.RWMutex{}
)

// pricingSnapshot copies the pricing cache under a read lock and reports
// whether the snapshot is fresh (rebuilt within the last minute and non-empty).
func pricingSnapshot() (pricing []Pricing, vendors []PricingVendor, fresh bool) {
	updatePricingLock.RLock()
	defer updatePricingLock.RUnlock()
	fresh = time.Since(lastGetPricingTime) <= time.Minute*1 && len(pricingMap) > 0
	return pricingMap, vendorsList, fresh
}

func GetPricing() []Pricing {
	if pricing, _, fresh := pricingSnapshot(); fresh {
		return pricing
	}
	updatePricingLock.Lock()
	defer updatePricingLock.Unlock()
	// Double check after acquiring the lock
	if time.Since(lastGetPricingTime) > time.Minute*1 || len(pricingMap) == 0 {
		modelSupportEndpointsLock.Lock()
		defer modelSupportEndpointsLock.Unlock()
		updatePricing()
	}
	return pricingMap
}

func InvalidatePricingCache() {
	updatePricingLock.Lock()
	defer updatePricingLock.Unlock()

	pricingMap = nil
	vendorsList = nil
	lastGetPricingTime = time.Time{}
}

// GetVendors 返回当前定价接口使用到的供应商信息
func GetVendors() []PricingVendor {
	_, vendors, fresh := pricingSnapshot()
	if !fresh {
		// 保证先刷新一次
		GetPricing()
		_, vendors, _ = pricingSnapshot()
	}
	return vendors
}

func GetModelSupportEndpointTypes(model string) []constant.EndpointType {
	if model == "" {
		return make([]constant.EndpointType, 0)
	}
	modelSupportEndpointsLock.RLock()
	defer modelSupportEndpointsLock.RUnlock()
	if endpoints, ok := modelSupportEndpointTypes[model]; ok {
		return endpoints
	}
	return make([]constant.EndpointType, 0)
}

func getPricingEndpointTypesForAbility(ability AbilityWithChannel, advancedCustomConfigs map[int]*dto.AdvancedCustomConfig) []constant.EndpointType {
	if ability.ChannelType != constant.ChannelTypeAdvancedCustom {
		return common.GetEndpointTypesByChannelType(ability.ChannelType, ability.Model)
	}
	if config := advancedCustomConfigs[ability.ChannelId]; config != nil {
		return config.SupportedEndpointTypesForModel(ability.Model)
	}
	return common.GetEndpointTypesByChannelType(ability.ChannelType, ability.Model)
}

// loadPricingAdvancedCustomConfigs runs inside updatePricing while
// updatePricingLock is held, and nests channelSyncLock.RLock. This defines the
// global lock order updatePricingLock -> channelSyncLock: any code path holding
// channelSyncLock must release it before touching the pricing cache (see
// InitChannelCache / CacheUpdateChannel), otherwise it deadlocks.
// The returned configs are pointers shared with the channel cache; they are
// replaced wholesale on update and never mutated in place, so reading them after
// RUnlock is safe.
func loadPricingAdvancedCustomConfigs(enableAbilities []AbilityWithChannel) map[int]*dto.AdvancedCustomConfig {
	channelIDs := make([]int, 0)
	seen := make(map[int]struct{})
	for _, ability := range enableAbilities {
		if ability.ChannelType != constant.ChannelTypeAdvancedCustom {
			continue
		}
		if _, exists := seen[ability.ChannelId]; exists {
			continue
		}
		seen[ability.ChannelId] = struct{}{}
		channelIDs = append(channelIDs, ability.ChannelId)
	}
	if len(channelIDs) == 0 {
		return nil
	}

	if configs, ok := LookupAdvancedCustomConfigs(channelIDs); ok {
		return configs
	}
	configs := make(map[int]*dto.AdvancedCustomConfig, len(channelIDs))

	for _, channelID := range channelIDs {
		channel, err := CacheGetChannel(channelID)
		if err != nil {
			common.SysLog(fmt.Sprintf("load advanced custom channel settings error: channel_id=%d, error=%v", channelID, err))
			continue
		}
		if channel.Type != constant.ChannelTypeAdvancedCustom {
			continue
		}
		if config := channel.GetOtherSettings().AdvancedCustom; config != nil {
			configs[channelID] = config
		}
	}
	return configs
}

func appendPricingEndpoint(endpoints []string, endpoint string) []string {
	if endpoint == "" || common.StringsContains(endpoints, endpoint) {
		return endpoints
	}
	return append(endpoints, endpoint)
}

func updatePricing() {
	//modelRatios := common.GetModelRatios()
	enableAbilities, err := GetAllEnableAbilityWithChannels()
	if err != nil {
		common.SysLog(fmt.Sprintf("GetAllEnableAbilityWithChannels error: %v", err))
		return
	}
	// 预加载模型元数据与供应商一次，避免循环查询
	var allMeta []Model
	_ = dbx.DB.Find(&allMeta).Error
	metaMap := make(map[string]*Model)
	prefixList := make([]*Model, 0)
	suffixList := make([]*Model, 0)
	containsList := make([]*Model, 0)
	for i := range allMeta {
		m := &allMeta[i]
		if m.NameRule == NameRuleExact {
			metaMap[m.ModelName] = m
		} else {
			switch m.NameRule {
			case NameRulePrefix:
				prefixList = append(prefixList, m)
			case NameRuleSuffix:
				suffixList = append(suffixList, m)
			case NameRuleContains:
				containsList = append(containsList, m)
			}
		}
	}

	// 将非精确规则模型匹配到 metaMap
	for _, m := range prefixList {
		for _, pricingModel := range enableAbilities {
			if strings.HasPrefix(pricingModel.Model, m.ModelName) {
				if _, exists := metaMap[pricingModel.Model]; !exists {
					metaMap[pricingModel.Model] = m
				}
			}
		}
	}
	for _, m := range suffixList {
		for _, pricingModel := range enableAbilities {
			if strings.HasSuffix(pricingModel.Model, m.ModelName) {
				if _, exists := metaMap[pricingModel.Model]; !exists {
					metaMap[pricingModel.Model] = m
				}
			}
		}
	}
	for _, m := range containsList {
		for _, pricingModel := range enableAbilities {
			if strings.Contains(pricingModel.Model, m.ModelName) {
				if _, exists := metaMap[pricingModel.Model]; !exists {
					metaMap[pricingModel.Model] = m
				}
			}
		}
	}

	// 预加载供应商
	var vendors []Vendor
	_ = dbx.DB.Find(&vendors).Error
	vendorMap := make(map[int]*Vendor)
	for i := range vendors {
		vendorMap[vendors[i].Id] = &vendors[i]
	}

	// 模型广场只展示别名模型：没有 model_alias_profiles 行的模型无法经别名选择器
	// 路由到，因此不进入 /api/pricing。别名定价来自以别名为键的比例设置，可见分组
	// 来自档案本身——别名才是公开模型实体，分组不再从渠道能力反推。
	// 别名 Status 就是广场可见开关：禁用别名不进入定价列表。
	var profiles []ModelAliasProfile
	if err := dbx.DB.Find(&profiles).Error; err != nil {
		common.SysLog(fmt.Sprintf("load model_alias_profiles error: %v", err))
	}
	aliasGroups := make(map[string][]string, len(profiles))
	for i := range profiles {
		if !aliasStatusEnabled(profiles[i].Status) {
			continue
		}
		aliasGroups[profiles[i].Alias] = splitAliasGroups(profiles[i].VisibleGroups)
	}

	// 初始化默认供应商映射
	initDefaultVendorMapping(metaMap, vendorMap, enableAbilities)

	// 构建对前端友好的供应商列表
	vendorsList = make([]PricingVendor, 0, len(vendorMap))
	for _, v := range vendorMap {
		vendorsList = append(vendorsList, PricingVendor{
			ID:          v.Id,
			Name:        v.Name,
			Description: v.Description,
			Icon:        v.Icon,
		})
	}

	modelGroupsMap := make(map[string]*types.Set[string])

	for _, ability := range enableAbilities {
		groups, ok := modelGroupsMap[ability.Model]
		if !ok {
			groups = types.NewSet[string]()
			modelGroupsMap[ability.Model] = groups
		}
		groups.Add(ability.Group)
	}

	auditGroupRatioCoverage(modelGroupsMap)

	//这里使用切片而不是Set，因为一个模型可能支持多个端点类型，并且第一个端点是优先使用端点
	modelSupportEndpointsStr := make(map[string][]string)
	advancedCustomConfigs := loadPricingAdvancedCustomConfigs(enableAbilities)

	// 先根据已有能力填充原生端点
	for _, ability := range enableAbilities {
		endpoints := modelSupportEndpointsStr[ability.Model]
		channelTypes := getPricingEndpointTypesForAbility(ability, advancedCustomConfigs)
		for _, channelType := range channelTypes {
			if !common.StringsContains(endpoints, string(channelType)) {
				endpoints = append(endpoints, string(channelType))
			}
		}
		modelSupportEndpointsStr[ability.Model] = endpoints
	}

	// 再补充模型自定义端点：若配置有效则追加到已有推断，不再裁剪渠道真实能力
	for modelName, meta := range metaMap {
		if strings.TrimSpace(meta.Endpoints) == "" {
			continue
		}
		var raw map[string]interface{}
		if err := common.Unmarshal([]byte(meta.Endpoints), &raw); err == nil {
			endpoints := modelSupportEndpointsStr[modelName]
			for k, v := range raw {
				switch v.(type) {
				case string, map[string]interface{}:
					endpoints = appendPricingEndpoint(endpoints, k)
				}
			}
			if len(endpoints) > 0 {
				modelSupportEndpointsStr[modelName] = endpoints
			}
		}
	}

	modelSupportEndpointTypes = make(map[string][]constant.EndpointType)
	for model, endpoints := range modelSupportEndpointsStr {
		supportedEndpoints := make([]constant.EndpointType, 0)
		for _, endpointStr := range endpoints {
			endpointType := constant.EndpointType(endpointStr)
			supportedEndpoints = append(supportedEndpoints, endpointType)
		}
		modelSupportEndpointTypes[model] = supportedEndpoints
	}

	// 构建全局 supportedEndpointMap（默认 + 自定义覆盖）
	supportedEndpointMap = make(map[string]common.EndpointInfo)
	// 1. 默认端点
	for _, endpoints := range modelSupportEndpointTypes {
		for _, et := range endpoints {
			if info, ok := common.GetDefaultEndpointInfo(et); ok {
				if _, exists := supportedEndpointMap[string(et)]; !exists {
					supportedEndpointMap[string(et)] = info
				}
			}
		}
	}
	// 2. 自定义端点（models 表）覆盖默认
	for _, meta := range metaMap {
		if strings.TrimSpace(meta.Endpoints) == "" {
			continue
		}
		var raw map[string]interface{}
		if err := common.Unmarshal([]byte(meta.Endpoints), &raw); err == nil {
			for k, v := range raw {
				switch val := v.(type) {
				case string:
					supportedEndpointMap[k] = common.EndpointInfo{Path: val, Method: "POST"}
				case map[string]interface{}:
					ep := common.EndpointInfo{Method: "POST"}
					if p, ok := val["path"].(string); ok {
						ep.Path = p
					}
					if m, ok := val["method"].(string); ok {
						ep.Method = strings.ToUpper(m)
					}
					supportedEndpointMap[k] = ep
				default:
					// ignore unsupported types
				}
			}
		}
	}

	pricingMap = make([]Pricing, 0)
	for model := range modelGroupsMap {
		visibleGroups, ok := aliasGroups[model]
		// 无别名档案的模型不可路由，不能出现在模型广场。
		if !ok {
			continue
		}
		// 分组成员关系只由别名决定。档案没有声明分组时该别名无人可见，
		// 不能回退到渠道能力推导的分组——那会把渠道分组重新带回广场。
		if len(visibleGroups) == 0 {
			continue
		}
		pricing := Pricing{
			ModelName:              model,
			EnableGroup:            visibleGroups,
			SupportedEndpointTypes: modelSupportEndpointTypes[model],
		}

		// 补充模型元数据（描述、标签、供应商）。广场可见性只由别名档案的 Status
		// 决定，models 行的 status 仅作为元数据，不再二次拦截。
		if meta, ok := metaMap[model]; ok {
			pricing.Description = meta.Description
			pricing.Icon = meta.Icon
			pricing.Tags = meta.Tags
			pricing.VendorID = meta.VendorID
		}
		modelPrice, findPrice := ratio_setting.GetModelPrice(model, false)
		if findPrice {
			pricing.ModelPrice = modelPrice
			pricing.QuotaType = 1
		} else {
			modelRatio, _, _ := ratio_setting.GetModelRatio(model)
			pricing.ModelRatio = modelRatio
			pricing.CompletionRatio = ratio_setting.GetCompletionRatio(model)
			pricing.QuotaType = 0
		}
		if cacheRatio, ok := ratio_setting.GetCacheRatio(model); ok {
			pricing.CacheRatio = &cacheRatio
		}
		if createCacheRatio, ok := ratio_setting.GetCreateCacheRatio(model); ok {
			pricing.CreateCacheRatio = &createCacheRatio
		}
		if imageRatio, ok := ratio_setting.GetImageRatio(model); ok {
			pricing.ImageRatio = &imageRatio
		}
		if ratio_setting.ContainsAudioRatio(model) {
			audioRatio := ratio_setting.GetAudioRatio(model)
			pricing.AudioRatio = &audioRatio
		}
		if ratio_setting.ContainsAudioCompletionRatio(model) {
			audioCompletionRatio := ratio_setting.GetAudioCompletionRatio(model)
			pricing.AudioCompletionRatio = &audioCompletionRatio
		}
		if OnResolveTieredBilling != nil {
			if mode, expr, ok := OnResolveTieredBilling(model); ok && strings.TrimSpace(expr) != "" {
				pricing.BillingMode = mode
				pricing.BillingExpr = expr
			}
			if OnResolveContextTier != nil {
				if tiers, ok := OnResolveContextTier(model); ok {
					pricing.BillingContextTier = tiers
				}
			}
			if OnResolveContextTierPerCall != nil {
				if tiers, ok := OnResolveContextTierPerCall(model); ok {
					pricing.BillingContextTierPerCall = tiers
				}
			}
		}
		pricingMap = append(pricingMap, pricing)
	}

	// 防止大更新后数据不通用
	if len(pricingMap) > 0 {
		pricingMap[0].PricingVersion = "5a90f2b86c08bd983a9a2e6d66c255f4eaef9c4bc934386d2b6ae84ef0ff1f1f"
	}

	// 刷新缓存映射，供高并发快速查询
	modelEnableGroupsLock.Lock()
	modelEnableGroups = make(map[string][]string)
	modelQuotaTypeMap = make(map[string]int)
	for _, p := range pricingMap {
		modelEnableGroups[p.ModelName] = p.EnableGroup
		modelQuotaTypeMap[p.ModelName] = p.QuotaType
	}
	modelEnableGroupsLock.Unlock()

	lastGetPricingTime = time.Now()
}

// GetSupportedEndpointMap 返回全局端点到路径的映射。
// 返回的 map 在 updatePricing 中整体替换，调用方拿到的是某一时刻的完整快照。
func GetSupportedEndpointMap() map[string]common.EndpointInfo {
	updatePricingLock.RLock()
	defer updatePricingLock.RUnlock()
	return supportedEndpointMap
}

// groupRatioCoverageGaps reports ability-referenced groups that have no
// explicit entry in GroupRatio / TopupGroupRatio. Missing entries silently
// fall back to 1.0 at billing time (GetGroupRatio / GetTopupGroupRatio), so a
// drifted config would otherwise over/under-charge unnoticed.
func groupRatioCoverageGaps(modelGroupsMap map[string]*types.Set[string]) (missingRatio, missingTopup []string) {
	groups := make(map[string]struct{})
	for _, set := range modelGroupsMap {
		for _, g := range set.Items() {
			groups[g] = struct{}{}
		}
	}
	for g := range groups {
		if !ratio_setting.ContainsGroupRatio(g) {
			missingRatio = append(missingRatio, g)
		}
		if !common.ContainsTopupGroupRatio(g) {
			missingTopup = append(missingTopup, g)
		}
	}
	sort.Strings(missingRatio)
	sort.Strings(missingTopup)
	return missingRatio, missingTopup
}

var lastGroupRatioGapAudit string

// auditGroupRatioCoverage logs a GroupRatio/TopupGroupRatio coverage gap once
// per distinct missing-set, so a persistent misconfig stays visible in the
// logs without spamming every pricing rebuild. Caller holds updatePricingLock.
func auditGroupRatioCoverage(modelGroupsMap map[string]*types.Set[string]) {
	missingRatio, missingTopup := groupRatioCoverageGaps(modelGroupsMap)
	key := fmt.Sprintf("%v|%v", missingRatio, missingTopup)
	if key == lastGroupRatioGapAudit {
		return
	}
	lastGroupRatioGapAudit = key
	if len(missingRatio) == 0 && len(missingTopup) == 0 {
		return
	}
	common.SysError(fmt.Sprintf("group ratio coverage gap: GroupRatio missing %v, TopupGroupRatio missing %v (these groups silently bill/credit at ratio 1)", missingRatio, missingTopup))
}
