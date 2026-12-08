package im

import (
	"context"
	"errors"
	"testing"

	"github.com/JORDYNing/KnowBase/internal/types"
	"github.com/JORDYNing/KnowBase/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

type failingIMResourceCatalog struct{ interfaces.ResourceCatalog }

func (s failingIMResourceCatalog) ResolvePath(context.Context, string) (string, *types.StoredResource, error) {
	return "", nil, errors.New("catalog unavailable")
}

func TestIMResourceAccessFailsClosed(t *testing.T) {
	cases := []string{"foreign tenant", "catalog failure", "missing identity", "other selected KB", "no KBs", "explicit KB restriction"}
	for _, externalURL := range []string{"", "https://gamelib.example"} {
		for _, scenario := range cases {
			t.Run(scenario+externalURL, func(t *testing.T) {
				f := newIMResourceStorageFixture(t)
				t.Setenv("APP_EXTERNAL_URL", externalURL)
				s, _, _, _ := newFullOutputHarness("")
				f.wire(s)
				ctx := f.context()
				var agent *types.CustomAgent
				var kbIDs []string
				switch scenario {
				case "catalog failure":
					s.resourceCatalog = failingIMResourceCatalog{ResourceCatalog: f.catalog}
				case "missing identity":
					ctx = context.Background()
				case "other selected KB":
					agent = &types.CustomAgent{Config: types.CustomAgentConfig{
						KBSelectionMode: "selected", KnowledgeBases: []string{"other-kb"},
					}}
				case "no KBs":
					agent = &types.CustomAgent{Config: types.CustomAgentConfig{KBSelectionMode: "none"}}
				case "explicit KB restriction":
					kbIDs = []string{"other-kb"}
				}
				resource, err := f.catalog.Resolve(ctx, f.refs[2])
				require.NoError(t, err)
				for _, reference := range []string{f.refs[2], resource.PhysicalPath} {
					content := "![private](" + reference + ")"
					out := cleanIMContent(ctx, content, s.newOutboundFileServiceResolver(f.tenant, agent, kbIDs))
					require.Equal(t, content, out, "an answer mentioning a resource cannot authorize access")
				}
				var grants int64
				require.NoError(t, f.db.Model(&types.ResourceAccessGrant{}).Count(&grants).Error)
				require.Zero(t, grants, "denied resources must not mint short-link capabilities")
			})
		}
	}
}
