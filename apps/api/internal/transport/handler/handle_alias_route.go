package handler

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	catalogpkg "github.com/QuantumNous/new-api/internal/catalog"
	"github.com/QuantumNous/new-api/internal/common"
	"github.com/QuantumNous/new-api/internal/transport/contract"
)

func ListAliasRoutes(c contract.Context) {
	items, err := catalogpkg.ListAliasRouteSummaries()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, items)
}

// aliasParam decodes the alias from the matched path. Fiber exposes the raw
// segment, so names with brackets or non-ASCII characters arrive escaped and
// would otherwise miss their rows.
func aliasParam(c contract.Context) string {
	return decodeAliasPath(c.Params()["alias"])
}

func decodeAliasPath(raw string) string {
	decoded, err := url.PathUnescape(raw)
	if err != nil {
		return raw
	}
	return decoded
}

func GetAliasRoute(c contract.Context) {
	alias := aliasParam(c)
	if alias == "" {
		c.JSON(http.StatusBadRequest, common.H{"success": false, "message": "alias is required"})
		return
	}
	detail, err := catalogpkg.GetAliasRouteDetail(alias)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, detail)
}

func SaveAliasRoute(c contract.Context) {
	var input catalogpkg.AliasRouteConfigInput
	if err := c.BindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, common.H{"success": false, "message": "invalid request"})
		return
	}
	if err := catalogpkg.SaveAliasRouteConfig(input); err != nil {
		c.JSON(http.StatusBadRequest, common.H{"success": false, "message": err.Error()})
		return
	}
	common.ApiSuccess(c, common.H{"success": true})
}

// GetAliasRouteMeta returns the plaza metadata stored on the alias's models row.
func GetAliasRouteMeta(c contract.Context) {
	meta, err := catalogpkg.GetAliasRouteMeta(aliasParam(c))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, meta)
}

// SaveAliasRouteMeta upserts that models row; the alias comes from the path.
func SaveAliasRouteMeta(c contract.Context) {
	var input catalogpkg.AliasRouteMetaInput
	if err := c.BindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, common.H{"success": false, "message": "invalid request"})
		return
	}
	input.Alias = aliasParam(c)
	if err := catalogpkg.SaveAliasRouteMeta(input); err != nil {
		c.JSON(http.StatusBadRequest, common.H{"success": false, "message": err.Error()})
		return
	}
	common.ApiSuccess(c, common.H{"success": true})
}

// CreateAliasRoute provisions an alias shell from the admin UI.
func CreateAliasRoute(c contract.Context) {
	var input catalogpkg.AliasRouteCreateInput
	if err := c.BindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, common.H{"success": false, "message": "invalid request"})
		return
	}
	// CreateAliasRoute trims the alias before storing it; the detail lookup must
	// use the same spelling or a padded request 404s right after creating.
	alias := strings.TrimSpace(input.Alias)
	input.Alias = alias
	if err := catalogpkg.CreateAliasRoute(input); err != nil {
		c.JSON(http.StatusBadRequest, common.H{"success": false, "message": err.Error()})
		return
	}
	detail, err := catalogpkg.GetAliasRouteDetail(alias)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, detail)
}

// DeleteAliasRoute removes an alias route tree. The alias comes from the path so
// names with brackets or non-ASCII characters resolve to their rows.
func DeleteAliasRoute(c contract.Context) {
	alias := aliasParam(c)
	if alias == "" {
		c.JSON(http.StatusBadRequest, common.H{"success": false, "message": "alias is required"})
		return
	}
	if err := catalogpkg.DeleteAliasRoute(alias); err != nil {
		if errors.Is(err, catalogpkg.ErrAliasRouteNotFound) {
			c.JSON(http.StatusNotFound, common.H{"success": false, "message": err.Error()})
			return
		}
		c.JSON(http.StatusBadRequest, common.H{"success": false, "message": err.Error()})
		return
	}
	common.ApiSuccess(c, common.H{"success": true})
}

// SyncAliasRoutes reprovisions every channel's alias side and replays every
// alias ability set; it returns the aliases replayed and member rows seen.
func SyncAliasRoutes(c contract.Context) {
	aliases, members, err := catalogpkg.SyncAliasRoutesFromChannels()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, common.H{"aliases": aliases, "members": members})
}
