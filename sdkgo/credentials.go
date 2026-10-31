package sdk

import (
	"context"
	"errors"
)

const CredentialsCASMethod = "credentials.compare_and_swap"

// PersistCredentials requires the original credential snapshot. A concurrent
// rotation or revocation never gets overwritten by a stale plugin process.
func PersistCredentials(ctx context.Context, plugin PluginContext, accountID int64, previous, next map[string]string) error {
	aware, ok := plugin.(HostAware)
	if !ok || aware.Host() == nil {
		return errors.New("credential persistence unavailable")
	}
	r, err := aware.Host().Invoke(ctx, HostInvokeRequest{Method: CredentialsCASMethod, Payload: map[string]interface{}{"account_id": accountID, "previous": previous, "next": next}})
	if err != nil {
		return err
	}
	if r == nil || r.Payload["updated"] != true {
		return errors.New("credential snapshot changed; execution forbidden")
	}
	return nil
}
