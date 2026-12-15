package platform

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func newOrchestratorTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := MigrateSchema(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// orchestratorFakeProvider and orchestratorFakeRuntime are named distinctly
// from registry_test.go's fakeProvider/fakeRuntime (same package, same test
// binary): those return zero values throughout, but this suite needs
// Resolve/Prepare/Start to return specific values to exercise Execute's
// sequencing, so they cannot be reused as-is and a second declaration under
// the same name would not compile.
type orchestratorFakeProvider struct{ kind ProviderKind }

func (f orchestratorFakeProvider) Kind() ProviderKind { return f.kind }
func (f orchestratorFakeProvider) Resolve(context.Context, ResolveRequest) (ResolvedApplication, error) {
	return ResolvedApplication{Spec: ApplicationSpec{ID: "app-1", Name: "demo", Version: "0.1.0", ProviderKind: f.kind}}, nil
}
func (f orchestratorFakeProvider) Verify(context.Context, ResolvedApplication) error { return nil }

type orchestratorFakeRuntime struct{ kind RuntimeKind }

func (f orchestratorFakeRuntime) Kind() RuntimeKind { return f.kind }
func (f orchestratorFakeRuntime) Prepare(context.Context, AuthorizedApplication) (PreparedRuntime, error) {
	return PreparedRuntime{RuntimeID: "rt-1"}, nil
}
func (f orchestratorFakeRuntime) Start(context.Context, PreparedRuntime) (OperationResult, error) {
	return OperationResult{State: StateHealthy}, nil
}
func (f orchestratorFakeRuntime) Stop(context.Context, PreparedRuntime) (OperationResult, error) {
	return OperationResult{State: StateStopped}, nil
}
func (f orchestratorFakeRuntime) Restart(context.Context, PreparedRuntime) (OperationResult, error) {
	return OperationResult{State: StateHealthy}, nil
}
func (f orchestratorFakeRuntime) Upgrade(context.Context, PreparedRuntime, AuthorizedApplication) (UpgradeResult, error) {
	return UpgradeResult{OperationResult{State: StateHealthy}}, nil
}
func (f orchestratorFakeRuntime) Remove(context.Context, PreparedRuntime, RemoveOptions) (OperationResult, error) {
	return OperationResult{State: StateRemoved}, nil
}
func (f orchestratorFakeRuntime) Health(context.Context, PreparedRuntime) (HealthResult, error) {
	return HealthResult{Healthy: true}, nil
}

func TestExecuteWalksThroughStatesAndPersistsDigest(t *testing.T) {
	db := newOrchestratorTestDB(t)
	reg := NewRegistry()
	if err := reg.RegisterProvider(orchestratorFakeProvider{kind: ProviderManagedPackage}); err != nil {
		t.Fatalf("register provider: %v", err)
	}
	if err := reg.RegisterRuntime(orchestratorFakeRuntime{kind: RuntimeNativeSystemd}); err != nil {
		t.Fatalf("register runtime: %v", err)
	}
	if err := reg.Allow(ProviderManagedPackage, RuntimeNativeSystemd); err != nil {
		t.Fatalf("allow combination: %v", err)
	}
	o := NewOrchestrator(db, reg)
	o.SetClock(func() time.Time { return time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC) })

	req := OperationRequest{
		OperationID: "op-1", AppID: "app-1", Kind: "install",
		ProviderKind: ProviderManagedPackage, RuntimeKind: RuntimeNativeSystemd,
		Approved: ApprovedGrant{Requested: RequestedGrant{Storage: []string{"/data/nas1/A"}}},
	}
	res, err := o.Execute(context.Background(), req)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if res.State != StateHealthy {
		t.Fatalf("final state = %s, want healthy", res.State)
	}
	state, err := o.State(context.Background(), "op-1")
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if state != StateHealthy {
		t.Fatalf("persisted state = %s", state)
	}
	var digest string
	if err := db.QueryRow(`SELECT grant_digest FROM app_operations WHERE operation_id='op-1'`).Scan(&digest); err != nil {
		t.Fatalf("read digest: %v", err)
	}
	if digest != GrantDigest(req.Approved) {
		t.Fatalf("grant_digest mismatch: %q vs %q", digest, GrantDigest(req.Approved))
	}
}

func TestExecuteRejectsUnregisteredCombination(t *testing.T) {
	reg := NewRegistry()
	if err := reg.RegisterProvider(orchestratorFakeProvider{kind: ProviderMarket}); err != nil {
		t.Fatalf("register provider: %v", err)
	}
	o := NewOrchestrator(newOrchestratorTestDB(t), reg)
	_, err := o.Execute(context.Background(), OperationRequest{
		OperationID: "op-2", AppID: "app-2", Kind: "install",
		ProviderKind: ProviderMarket, RuntimeKind: RuntimeNativeSystemd,
	})
	if !errors.Is(err, ErrUnknownRuntime) {
		t.Fatalf("want ErrUnknownRuntime, got %v", err)
	}
}

func TestTransitionToFailedRecordsErrorCode(t *testing.T) {
	db := newOrchestratorTestDB(t)
	o := NewOrchestrator(db, NewRegistry())
	if err := o.recordFailure(context.Background(), "op-3", "app-3", ErrorCodePrepareFailed); err != nil {
		t.Fatalf("record failure: %v", err)
	}
	var code string
	if err := db.QueryRow(`SELECT error_code FROM app_operations WHERE operation_id='op-3'`).Scan(&code); err != nil {
		t.Fatalf("read error_code: %v", err)
	}
	if code != string(ErrorCodePrepareFailed) {
		t.Fatalf("error_code = %q", code)
	}
}
