package migrations

import (
	"context"
	"database/sql"
	"net/url"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
)

// fillResourceAssets names, on each resource held in an asset, the asset that
// holds it. The ids in the resources' asset:// URIs are encrypted, so this runs
// in Go rather than SQL.
func fillResourceAssets(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, uri FROM conversation_resource WHERE source = 'asset'`)
	if err != nil {
		return err
	}
	type resourceAsset struct {
		resourceID int64
		assetID    int64
	}
	var found []resourceAsset
	for rows.Next() {
		var resourceID int64
		var uri string
		if err := rows.Scan(&resourceID, &uri); err != nil {
			rows.Close()
			return err
		}
		// The id in an asset://<id> URI is the asset's encrypted external id.
		u, err := url.Parse(uri)
		if err != nil || u.Scheme != "asset" || u.Host == "" {
			continue
		}
		assetID, err := common.ParseID[convdb.Asset](u.Host)
		if err != nil {
			continue
		}
		found = append(found, resourceAsset{resourceID, int64(assetID)})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, r := range found {
		if _, err := tx.ExecContext(ctx, `UPDATE conversation_resource SET asset_id = ? WHERE id = ?`, r.assetID, r.resourceID); err != nil {
			return err
		}
	}
	return nil
}
