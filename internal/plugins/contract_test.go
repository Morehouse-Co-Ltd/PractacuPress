package plugins

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/practacu/practacu-press/internal/packages/contracts/openapi"
)

// The plugin-aware endpoint serves this composed document instead of
// openapi.JSON directly, so it must keep the contract's version metadata.
//
// The version now comes from the shipped OpenAPI document (the beta release
// scheme stamps it there); the merge must not drop or rewrite it.
func TestComposeContractKeepsContractVersion(t *testing.T) {
	document, err := composeContract(nil, nil)
	require.NoError(t, err)

	info, ok := document["info"].(map[string]any)
	require.True(t, ok)

	base, err := openapi.JSON()
	require.NoError(t, err)
	var spec struct {
		Info struct {
			Version string `json:"version"`
		} `json:"info"`
	}
	require.NoError(t, json.Unmarshal(base, &spec))
	require.NotEmpty(t, spec.Info.Version)
	require.Equal(t, spec.Info.Version, info["version"])
}
