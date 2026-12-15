package platform

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// OperationRequest carries everything Execute needs to run one install
// operation: which app, through which provider/runtime pairing, under which
// approved grant.
type OperationRequest struct {
	OperationID  string
	AppID        string
	Kind         string
	ProviderKind ProviderKind
	RuntimeKind  RuntimeKind
	Approved     ApprovedGrant
}

// Orchestrator drives the app_operations state machine. It depends only on
// *sql.DB and *Registry plus an injectable clock/ID source; it never performs
// a side effect itself — those are delegated to the Provider/Runtime pair the
// Registry resolves for the request.
type Orchestrator struct {
	db    *sql.DB
	reg   *Registry
	now   func() time.Time
	newID func() string
}

// NewOrchestrator wires an Orchestrator to its persistence and registry. The
// clock and ID source default to time.Now and a random hex ID; production
// code leaves them as-is, tests override them via SetClock/SetIDSource.
func NewOrchestrator(db *sql.DB, reg *Registry) *Orchestrator {
	return &Orchestrator{db: db, reg: reg, now: time.Now, newID: randomID}
}

// SetClock overrides the orchestrator's time source. Tests only; production
// code leaves the default time.Now in place.
func (o *Orchestrator) SetClock(now func() time.Time) { o.now = now }

// SetIDSource overrides the orchestrator's ID generator. Tests only;
// production code leaves the default random generator in place.
func (o *Orchestrator) SetIDSource(fn func() string) { o.newID = fn }

func randomID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("fallback-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// Execute drives one operation through the state machine: resolved ->
// permission_pending -> prepared -> starting -> healthy. Every transition is
// validated by ValidateOperationTransition before a single UPDATE persists
// it. Side effects are delegated to the Provider/Runtime pair the Registry
// resolves for req.ProviderKind/req.RuntimeKind (provider.Resolve ->
// runtime.Prepare -> runtime.Start); the real implementations land in later
// tasks, this orchestrator only sequences and persists. Any failure writes
// StateFailed with a sanitized error code and returns immediately — no
// later state is attempted.
func (o *Orchestrator) Execute(ctx context.Context, req OperationRequest) (OperationResult, error) {
	provider, runtime, err := o.reg.Resolve(req.ProviderKind, req.RuntimeKind)
	if err != nil {
		return OperationResult{}, err
	}

	digest := GrantDigest(req.Approved)
	if err := o.insert(ctx, req, digest); err != nil {
		return OperationResult{}, err
	}

	fail := func(err error) (OperationResult, error) {
		_ = o.recordFailure(ctx, req.OperationID, req.AppID, errorCodeOf(err))
		return OperationResult{}, err
	}

	if err := o.transition(ctx, req.OperationID, StatePermissionPending); err != nil {
		return fail(err)
	}
	if err := o.transition(ctx, req.OperationID, StatePrepared); err != nil {
		return fail(err)
	}

	app, err := provider.Resolve(ctx, ResolveRequest{Reference: req.AppID})
	if err != nil {
		return fail(err)
	}
	authorized := AuthorizedApplication{
		Spec: app.Spec,
		Grant: EffectiveGrant{
			Storage: NormalizeRequested(req.Approved.Requested).Storage,
		},
	}
	prepared, err := runtime.Prepare(ctx, authorized)
	if err != nil {
		return fail(err)
	}

	if err := o.transition(ctx, req.OperationID, StateStarting); err != nil {
		return fail(err)
	}

	result, err := runtime.Start(ctx, prepared)
	if err != nil {
		return fail(err)
	}

	if err := o.transition(ctx, req.OperationID, StateHealthy); err != nil {
		return fail(err)
	}

	return OperationResult{State: StateHealthy, Message: result.Message}, nil
}

// State reads back the current persisted state for an operation.
func (o *Orchestrator) State(ctx context.Context, operationID string) (OperationState, error) {
	var state string
	err := o.db.QueryRowContext(ctx,
		`SELECT state FROM app_operations WHERE operation_id=?`, operationID).Scan(&state)
	if err != nil {
		return "", err
	}
	return OperationState(state), nil
}

func (o *Orchestrator) insert(ctx context.Context, req OperationRequest, digest string) error {
	ts := o.now().UTC().Format(time.RFC3339)
	_, err := o.db.ExecContext(ctx,
		`INSERT INTO app_operations
		 (operation_id, app_id, kind, provider_kind, runtime_kind, state, started_at, updated_at, grant_digest)
		 VALUES (?,?,?,?,?,?,?,?,?)`,
		req.OperationID, req.AppID, req.Kind, string(req.ProviderKind), string(req.RuntimeKind),
		string(StateResolved), ts, ts, digest)
	return err
}

func (o *Orchestrator) transition(ctx context.Context, operationID string, to OperationState) error {
	from, err := o.State(ctx, operationID)
	if err != nil {
		return err
	}
	if err := ValidateOperationTransition(from, to); err != nil {
		return err
	}
	_, err = o.db.ExecContext(ctx,
		`UPDATE app_operations SET state=?, updated_at=? WHERE operation_id=?`,
		string(to), o.now().UTC().Format(time.RFC3339), operationID)
	return err
}

// recordFailure marks an operation failed with a sanitized error code. It
// upserts so it also works as the sole write for an operation that never
// made it through insert (e.g. registry resolution failed before any row
// existed).
func (o *Orchestrator) recordFailure(ctx context.Context, operationID, appID string, code ErrorCode) error {
	ts := o.now().UTC().Format(time.RFC3339)
	_, err := o.db.ExecContext(ctx,
		`INSERT INTO app_operations
		 (operation_id, app_id, kind, provider_kind, runtime_kind, state, error_code, started_at, updated_at)
		 VALUES (?,?,?,?,?,?,?,?,?)
		 ON CONFLICT(operation_id) DO UPDATE SET state=excluded.state, error_code=excluded.error_code, updated_at=excluded.updated_at`,
		operationID, appID, "install", "", "", string(StateFailed), string(code), ts, ts)
	return err
}

// errorCodeOf extracts the sanitized ErrorCode carried by a *PlatformError.
// Any other error (one that did not go through NewError, and therefore may
// carry unsanitized detail) is mapped to the generic prepare-failed code
// rather than exposed.
func errorCodeOf(err error) ErrorCode {
	var pe *PlatformError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ErrorCodePrepareFailed
}
