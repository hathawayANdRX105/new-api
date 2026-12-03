package channel

import (
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/internal/common"
	"github.com/QuantumNous/new-api/internal/common/dbx"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// MigrateChannelModelMappingsToAliasRoutes copies upstream renames that live
// only in channel.model_mapping into alias route members. The first legacy
// migration (marker 1) already covered the rows present at rollout; this
// second, additive pass covers mappings added afterwards so alias routing is
// the single source of truth for the upstream model.
//
// It never overwrites an existing member, profile, layer, or ability row:
// operator edits to alias routing always win, and channel.model_mapping stays
// untouched as a rollback fallback.
func MigrateChannelModelMappingsToAliasRoutes() error {
	return dbx.DB.Transaction(func(tx *gorm.DB) error {
		var marker ModelAliasRouteMigrationMarker
		err := tx.Where("id = ?", 2).Take(&marker).Error
		if err == nil {
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}

		var routes []ChannelModelRoute
		if err := tx.Find(&routes).Error; err != nil {
			return err
		}
		var abilities []Ability
		if err := tx.Find(&abilities).Error; err != nil {
			return err
		}
		groupsByAlias := make(map[string]map[string]struct{})
		for _, ability := range abilities {
			if groupsByAlias[ability.Model] == nil {
				groupsByAlias[ability.Model] = make(map[string]struct{})
			}
			groupsByAlias[ability.Model][ability.Group] = struct{}{}
		}

		routesByAlias := make(map[string][]ChannelModelRoute)
		for _, route := range routes {
			alias := strings.TrimSpace(route.PublicModelAlias)
			if alias == "" || route.UpstreamModel == "" || route.UpstreamModel == alias {
				continue
			}
			routesByAlias[alias] = append(routesByAlias[alias], route)
		}
		aliases := make([]string, 0, len(routesByAlias))
		for alias := range routesByAlias {
			aliases = append(aliases, alias)
		}
		sort.Strings(aliases)

		now := common.GetTimestamp()
		for _, alias := range aliases {
			groups := make([]string, 0, len(groupsByAlias[alias]))
			for group := range groupsByAlias[alias] {
				groups = append(groups, group)
			}
			sort.Strings(groups)
			profile := ModelAliasProfile{
				Alias:         alias,
				VisibleGroups: strings.Join(groups, ","),
				Status:        AliasStatusEnabled,
				UpdatedAt:     now,
			}
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&profile).Error; err != nil {
				return err
			}

			var layer ModelAliasRouteLayer
			err := tx.Where("alias = ? AND kind = ?", alias, "all").Order("sort_order").Take(&layer).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				layer = ModelAliasRouteLayer{Alias: alias, Kind: "all", Enabled: true, SortOrder: 0}
				if err := tx.Create(&layer).Error; err != nil {
					return err
				}
			} else if err != nil {
				return err
			}

			for _, route := range routesByAlias[alias] {
				member := ModelAliasRouteMember{
					LayerId:       layer.Id,
					ChannelId:     route.ChannelId,
					KeyIndex:      route.KeyIndex,
					UpstreamModel: route.UpstreamModel,
					Enabled:       route.Enabled,
					SortOrder:     route.Id,
				}
				if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&member).Error; err != nil {
					return err
				}
			}
		}

		return tx.Clauses(clause.OnConflict{DoNothing: true}).
			Create(&ModelAliasRouteMigrationMarker{Id: 2, AppliedAt: time.Now().Unix()}).Error
	})
}
