package types

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRetiredCredentialsRoundTripWithoutDisclosure(t *testing.T) {
	original := []byte(`{"retired_provider":{"app_id":"account","app_secret":"encrypted-value"},"other":{"key":"untouched"}}`)
	var stored CredentialsConfig
	require.NoError(t, stored.Scan(original))
	value, err := stored.Value()
	require.NoError(t, err)
	require.JSONEq(t, string(original), string(value.([]byte)), "tenant updates must preserve opaque retired credentials")
	body, err := json.Marshal(&Tenant{Credentials: &stored})
	require.NoError(t, err)
	require.NotContains(t, string(body), "credentials")
	require.NotContains(t, string(body), "encrypted-value")
	require.NotContains(t, string(body), "account")
}
