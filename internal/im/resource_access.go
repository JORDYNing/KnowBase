package im

import (
	"context"

	"github.com/JORDYNing/KnowBase/internal/application/access"
	"github.com/JORDYNing/KnowBase/internal/types"
	secutils "github.com/JORDYNing/KnowBase/internal/utils"
)

// authorizeOutboundResource checks actual file ownership within the active workspace.
// An answer can echo a user-supplied handle; appearing in that answer never
// grants access to another workspace's storage credentials.
func (s *Service) authorizeOutboundResource(
	ctx context.Context,
	tenant *types.Tenant,
	agent *types.CustomAgent,
	kbIDs []string,
	reference string,
) error {
	if tenant == nil || tenant.ID == 0 || s.resourceCatalog == nil {
		return access.ErrUnauthorized
	}
	caller := types.CallerFromContext(ctx)
	if caller.TenantID != tenant.ID {
		return access.ErrUnauthorized
	}
	physical, resource, err := s.resourceCatalog.ResolvePath(ctx, reference)
	if err != nil {
		return err
	}
	owner := secutils.ParseTenantIDFromStoragePath(physical)
	if resource != nil {
		owner = resource.TenantID
	}
	if owner == 0 {
		return access.ErrForbidden
	}
	if owner == tenant.ID {
		return secutils.ValidateStoragePathTenant(physical, owner)
	}
	return access.ErrForbidden
}
