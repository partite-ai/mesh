package migrations

import (
	"context"
	"database/sql"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
)

// linkAssets links each asset a resource is held in to that resource's
// conversation. An asset that is only the content of a resource, such as the
// bytes of a resource a tool embedded or a read returned, has no resource
// naming it and is left unlinked. The ids in resource URIs are encrypted, so
// this runs in Go rather than SQL.
func linkAssets(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT conversation_id, uri FROM conversation_resource WHERE source = ?`, resource.SourceAsset)
	if err != nil {
		return err
	}
	type link struct {
		conversationID int64
		assetID        int64
	}
	var links []link
	for rows.Next() {
		var conversationID int64
		var uri string
		if err := rows.Scan(&conversationID, &uri); err != nil {
			rows.Close()
			return err
		}
		external, ok := resource.AssetOf(&resource.Descriptor{Source: resource.SourceAsset, URI: uri})
		if !ok {
			continue
		}
		assetID, err := common.ParseID[convdb.Asset](external)
		if err != nil {
			continue
		}
		links = append(links, link{conversationID, int64(assetID)})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, l := range links {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO conversation_asset_link (conversation_id, asset_id)
			SELECT ?, id FROM conversation_asset WHERE id = ?
			ON CONFLICT DO NOTHING`, l.conversationID, l.assetID); err != nil {
			return err
		}
	}
	return nil
}
