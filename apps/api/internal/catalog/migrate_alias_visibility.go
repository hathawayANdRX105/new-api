package channel

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/internal/common"
	"github.com/QuantumNous/new-api/internal/common/dbx"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// MigrateAliasVisibleGroupsFromMembers makes the alias the public model entity
// on databases that predate it. It unions every profile's visible groups with
// the groups of the channels its members route through, provisions the all
// layer and the members that channel_model_routes already declares, and replays
// every alias's ability rows.
//
// The union is the point: profiles created from the legacy ability table only
// listed the groups that happened to survive the old intersection filter, so
// without it a channel group added later would never become visible through the
// alias. Additive only — it never narrows visible groups and never rewrites an
// existing member (an operator's layer tree and flags win). The marker commits
// with the data, so a restart cannot replay it.
func MigrateAliasVisibleGroupsFromMembers() error {
	return dbx.DB.Transaction(func(tx *gorm.DB) error {
		var marker ModelAliasRouteMigrationMarker
		err := tx.Where("id = ?", 3).Take(&marker).Error
		if err == nil {
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var profiles []ModelAliasProfile
		if err := tx.Find(&profiles).Error; err != nil {
			return err
		}
		var layers []ModelAliasRouteLayer
		if err := tx.Find(&layers).Error; err != nil {
			return err
		}
		aliasByLayer := make(map[int]string, len(layers))
		for _, layer := range layers {
			aliasByLayer[layer.Id] = layer.Alias
		}
		var members []ModelAliasRouteMember
		if err := tx.Find(&members).Error; err != nil {
			return err
		}
		var channels []Channel
		if err := tx.Find(&channels).Error; err != nil {
			return err
		}
		groupsByChannel := make(map[int][]string, len(channels))
		for _, channel := range channels {
			groupsByChannel[channel.Id] = channel.GetGroups()
		}
		groupsByAlias := make(map[string][]string)
		for _, member := range members {
			alias := aliasByLayer[member.LayerId]
			if alias == "" {
				continue
			}
			groupsByAlias[alias] = append(groupsByAlias[alias], groupsByChannel[member.ChannelId]...)
		}

		unionCount := 0
		aliases := make([]string, 0, len(profiles))
		profiled := make(map[string]struct{}, len(profiles))
		for _, profile := range profiles {
			aliases = append(aliases, profile.Alias)
			profiled[profile.Alias] = struct{}{}
			existing := splitAliasGroups(profile.VisibleGroups)
			merged := unionAliasGroups(existing, groupsByAlias[profile.Alias])
			if len(merged) == len(existing) {
				continue
			}
			if err := tx.Model(&ModelAliasProfile{}).Where("alias = ?", profile.Alias).
				Updates(map[string]any{
					"visible_groups": strings.Join(merged, ","),
					"updated_at":     common.GetTimestamp(),
				}).Error; err != nil {
				return err
			}
			unionCount++
		}
		sort.Strings(aliases)

		var routes []ChannelModelRoute
		if err := tx.Find(&routes).Error; err != nil {
			return err
		}
		membersEnsured := 0
		for _, route := range routes {
			alias := strings.TrimSpace(route.PublicModelAlias)
			if _, ok := profiled[alias]; !ok {
				continue
			}
			layer, err := ensureAliasAllLayerWithTx(tx, alias)
			if err != nil {
				return err
			}
			member := ModelAliasRouteMember{
				LayerId: layer.Id, ChannelId: route.ChannelId, KeyIndex: route.KeyIndex,
				UpstreamModel: route.UpstreamModel, Enabled: route.Enabled, SortOrder: route.Id,
			}
			result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&member)
			if result.Error != nil {
				return result.Error
			}
			membersEnsured += int(result.RowsAffected)
		}

		for _, alias := range aliases {
			if err := rebuildAliasAbilitiesForAliasWithTx(tx, alias); err != nil {
				return err
			}
		}
		common.SysLog(fmt.Sprintf(
			"alias visibility migration: %d aliases, %d visible-group union updates, %d members ensured, %d ability sets rebuilt",
			len(aliases), unionCount, membersEnsured, len(aliases)))
		return tx.Clauses(clause.OnConflict{DoNothing: true}).
			Create(&ModelAliasRouteMigrationMarker{Id: 3, AppliedAt: time.Now().Unix()}).Error
	})
}

// MigrateAliasMemberDefaults fills the routing defaults every member is expected
// to carry: priority 100 and weight 100. Auto-provisioned and legacy rows can
// arrive with NULL (inherit channel defaults); the alias editor and the
// selector treat NULL and 100 identically, but explicit values make the admin
// view and the routing audit unambiguous.
func MigrateAliasMemberDefaults() error {
	return dbx.DB.Transaction(func(tx *gorm.DB) error {
		var marker ModelAliasRouteMigrationMarker
		err := tx.Where("id = ?", 5).Take(&marker).Error
		if err == nil {
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		priority := tx.Model(&ModelAliasRouteMember{}).Where("priority IS NULL").Update("priority", int64(100))
		if priority.Error != nil {
			return priority.Error
		}
		weight := tx.Model(&ModelAliasRouteMember{}).Where("weight IS NULL").Update("weight", 100)
		if weight.Error != nil {
			return weight.Error
		}
		common.SysLog(fmt.Sprintf(
			"alias member defaults migration: %d priority rows, %d weight rows set to 100",
			priority.RowsAffected, weight.RowsAffected))
		return tx.Clauses(clause.OnConflict{DoNothing: true}).
			Create(&ModelAliasRouteMigrationMarker{Id: 5, AppliedAt: time.Now().Unix()}).Error
	})
}

// MigrateAliasMemberDisabledState carries the per-route disabled flag into the
// durable per-(channel, alias) table and the alias member rows. A route row
// that said enabled=false recorded a decision — an operator disable or a model
// the ability table had already retired. Alias abilities are now rebuilt from
// the durable table, so the flag has to live there or the first rebuild would
// resurrect a model the platform had stopped selling.
//
// A channel-status disable is not a decision about the model: the channel
// already stops serving, and a durable row would outlive the re-enable. Those
// routes are skipped. The durable key is the alias, not the upstream model,
// because ability rows are alias-scoped.
func MigrateAliasMemberDisabledState() error {
	return dbx.DB.Transaction(func(tx *gorm.DB) error {
		var marker ModelAliasRouteMigrationMarker
		err := tx.Where("id = ?", 4).Take(&marker).Error
		if err == nil {
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var channels []Channel
		if err := tx.Find(&channels).Error; err != nil {
			return err
		}
		enabledChannels := make(map[int]struct{}, len(channels))
		for _, channel := range channels {
			if channel.Status == common.ChannelStatusEnabled {
				enabledChannels[channel.Id] = struct{}{}
			}
		}
		var routes []ChannelModelRoute
		if err := tx.Where("enabled = ?", false).Find(&routes).Error; err != nil {
			return err
		}
		now := common.GetTimestamp()
		skipped := 0
		disabledCarried := 0
		membersDisabled := 0
		affected := make(map[string]struct{}, len(routes))
		for _, route := range routes {
			alias := strings.TrimSpace(route.PublicModelAlias)
			if alias == "" || route.UpstreamModel == "" {
				continue
			}
			if _, ok := enabledChannels[route.ChannelId]; !ok {
				skipped++
				continue
			}
			row := ChannelModelDisabled{
				ChannelId: route.ChannelId, Model: alias, Auto: false, UpdatedAt: now,
			}
			result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
			if result.Error != nil {
				return result.Error
			}
			disabledCarried += int(result.RowsAffected)
			// Members are matched on the route unit identity so a multi-key
			// channel disables exactly the key whose route row was disabled.
			update := tx.Model(&ModelAliasRouteMember{}).
				Where("channel_id = ? AND key_index = ? AND upstream_model = ? AND layer_id IN (SELECT id FROM model_alias_route_layers WHERE alias = ?)",
					route.ChannelId, route.KeyIndex, route.UpstreamModel, alias).
				Update("enabled", false)
			if update.Error != nil {
				return update.Error
			}
			membersDisabled += int(update.RowsAffected)
			affected[alias] = struct{}{}
		}
		aliases := make([]string, 0, len(affected))
		for alias := range affected {
			aliases = append(aliases, alias)
		}
		sort.Strings(aliases)
		for _, alias := range aliases {
			if err := rebuildAliasAbilitiesForAliasWithTx(tx, alias); err != nil {
				return err
			}
		}
		common.SysLog(fmt.Sprintf(
			"alias disable migration: %d disabled routes, %d skipped (channel not enabled), %d durable disable rows added, %d members disabled, %d ability sets rebuilt",
			len(routes), skipped, disabledCarried, membersDisabled, len(aliases)))
		return tx.Clauses(clause.OnConflict{DoNothing: true}).
			Create(&ModelAliasRouteMigrationMarker{Id: 4, AppliedAt: time.Now().Unix()}).Error
	})
}
