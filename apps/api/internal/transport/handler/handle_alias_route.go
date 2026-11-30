package handler

import (
	"net/http"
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

func GetAliasRoute(c contract.Context) {
	alias := c.Params()["alias"]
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
	meta, err := catalogpkg.GetAliasRouteMeta(c.Params()["alias"])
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
	input.Alias = c.Params()["alias"]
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
