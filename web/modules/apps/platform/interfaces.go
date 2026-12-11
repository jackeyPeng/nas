package platform

import "context"

// Provider resolves and verifies an application source into the normalized
// platform domain. It does not start services or invoke a Runtime directly.
type Provider interface {
	Kind() ProviderKind
	Resolve(ctx context.Context, request ResolveRequest) (ResolvedApplication, error)
	Verify(ctx context.Context, resolved ResolvedApplication) error
}

// Runtime operates only on normalized, authorized platform domain objects.
// Raw HTTP requests, package tarballs, market indexes and registry storage are
// deliberately absent from this boundary.
type Runtime interface {
	Kind() RuntimeKind
	Prepare(ctx context.Context, app AuthorizedApplication) (PreparedRuntime, error)
	Start(ctx context.Context, app PreparedRuntime) (OperationResult, error)
	Stop(ctx context.Context, app PreparedRuntime) (OperationResult, error)
	Restart(ctx context.Context, app PreparedRuntime) (OperationResult, error)
	Upgrade(ctx context.Context, current PreparedRuntime, next AuthorizedApplication) (UpgradeResult, error)
	Remove(ctx context.Context, app PreparedRuntime, opts RemoveOptions) (OperationResult, error)
	Health(ctx context.Context, app PreparedRuntime) (HealthResult, error)
}
