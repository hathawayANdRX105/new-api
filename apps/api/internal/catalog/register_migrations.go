package channel

import "github.com/QuantumNous/new-api/internal/common/dbx"

// Records owned by this domain register themselves for AutoMigrate: a record
// moving into its own domain takes its registration with it (see the same
// contract in internal/common/dbx). Order matches the previous literal list.
func init() {
	dbx.RegisterMigrations(
		dbx.Migration{Model: &Ability{}, Name: "Ability"},
		dbx.Migration{Model: &Channel{}, Name: "Channel"},
		dbx.Migration{Model: &ChannelModelHealth{}, Name: "ChannelModelHealth"},
		dbx.Migration{Model: &ChannelModelRoute{}, Name: "ChannelModelRoute"},
		dbx.Migration{Model: &ChannelModelDisabled{}, Name: "ChannelModelDisabled"},
		dbx.Migration{Model: &ChannelModelRouting{}, Name: "ChannelModelRouting"},
		dbx.Migration{Model: &ModelAliasDispatchPolicy{}, Name: "ModelAliasDispatchPolicy"},
		dbx.Migration{Model: &ModelAliasContextRoute{}, Name: "ModelAliasContextRoute"},
		dbx.Migration{Model: &ModelAliasProfile{}, Name: "ModelAliasProfile"},
		dbx.Migration{Model: &ModelAliasRouteLayer{}, Name: "ModelAliasRouteLayer"},
		dbx.Migration{Model: &ModelAliasRouteMember{}, Name: "ModelAliasRouteMember"},
		dbx.Migration{Model: &ModelAliasRoutePricing{}, Name: "ModelAliasRoutePricing"},
		dbx.Migration{Model: &ModelAliasRouteMigrationMarker{}, Name: "ModelAliasRouteMigrationMarker"},
		dbx.Migration{Model: &GatewayConfigOutbox{}, Name: "GatewayConfigOutbox"},
		dbx.Migration{Model: &GatewayConfigRevision{}, Name: "GatewayConfigRevision"},
		dbx.Migration{Model: &Model{}, Name: "Model"},
		dbx.Migration{Model: &JailbreakProfile{}, Name: "JailbreakProfile"},
		dbx.Migration{Model: &JailbreakBinding{}, Name: "JailbreakBinding"},
		dbx.Migration{Model: &PrefillGroup{}, Name: "PrefillGroup"},
		dbx.Migration{Model: &Vendor{}, Name: "Vendor"},
	)
}
