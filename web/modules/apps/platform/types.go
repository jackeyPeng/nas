package platform

import (
	"errors"
	"fmt"
)

type ProviderKind string

const (
	ProviderManagedPackage   ProviderKind = "managed-package"
	ProviderMarket           ProviderKind = "market"
	ProviderExternalRegistry ProviderKind = "external-registry"
)

func ParseProviderKind(value string) (ProviderKind, error) {
	kind := ProviderKind(value)
	switch kind {
	case ProviderManagedPackage, ProviderMarket, ProviderExternalRegistry:
		return kind, nil
	default:
		return "", NewError(ErrorCodeUnknownProvider, nil)
	}
}

type RuntimeKind string

const (
	RuntimeNativeSystemd   RuntimeKind = "native-systemd"
	RuntimeExternalService RuntimeKind = "external-service"
	RuntimeWrapperSystemd  RuntimeKind = "wrapper-systemd"
)

func ParseRuntimeKind(value string) (RuntimeKind, error) {
	kind := RuntimeKind(value)
	switch kind {
	case RuntimeNativeSystemd, RuntimeExternalService, RuntimeWrapperSystemd:
		return kind, nil
	default:
		return "", NewError(ErrorCodeUnknownRuntime, nil)
	}
}

type OperationState string

const (
	StateResolved          OperationState = "resolved"
	StatePermissionPending OperationState = "permission_pending"
	StatePrepared          OperationState = "prepared"
	StateStarting          OperationState = "starting"
	StateHealthy           OperationState = "healthy"
	StateFailed            OperationState = "failed"
	StateStopped           OperationState = "stopped"
	StateUpgrading         OperationState = "upgrading"
	StateRollback          OperationState = "rollback"
	StateRemoving          OperationState = "removing"
	StateRemoved           OperationState = "removed"
	StateRemoveFailed      OperationState = "remove_failed"
)

func ValidateOperationTransition(from, to OperationState) error {
	allowed := map[OperationState]map[OperationState]bool{
		StateResolved:          {StatePermissionPending: true},
		StatePermissionPending: {StatePrepared: true, StateFailed: true},
		StatePrepared:          {StateStarting: true, StateFailed: true},
		StateStarting:          {StateHealthy: true, StateFailed: true},
		StateHealthy:           {StateStopped: true, StateUpgrading: true, StateRemoving: true},
		StateStopped:           {StateStarting: true, StateRemoving: true},
		StateUpgrading:         {StateHealthy: true, StateRollback: true, StateFailed: true},
		StateRollback:          {StateHealthy: true, StateFailed: true},
		StateRemoving:          {StateRemoved: true, StateRemoveFailed: true},
	}
	if allowed[from][to] {
		return nil
	}
	return NewError(ErrorCodeInvalidTransition, nil)
}

type ApplicationSpec struct {
	ID                   string
	Name                 string
	Version              string
	SpecVersion          string
	ProviderKind         ProviderKind
	RuntimeKind          RuntimeKind
	Entry                string
	Healthz              string
	RequestedPort        int
	UnitTemplate         string
	UnitName             string
	RequestedResources   []string
	RequestedPermissions []string
	UpgradePolicy        string
	SourceDigest         string
	SourceReference      string
}

type ResolvedApplication struct {
	Spec ApplicationSpec
}

type RequestedGrant struct {
	Storage       []string
	Database      string
	Cache         bool
	MQTTSubscribe []string
	MQTTPublish   []string
	Notifications bool
}

type ApprovedGrant struct {
	Requested RequestedGrant
}

type EffectiveGrant struct {
	Storage       []string
	Database      string
	Cache         bool
	MQTTSubscribe []string
	MQTTPublish   []string
	Notifications bool
	Port          int
	UnitName      string
	SecretRefs    []string
}

type AuthorizedApplication struct {
	Spec  ApplicationSpec
	Grant EffectiveGrant
}

type PreparedRuntime struct {
	App       AuthorizedApplication
	RuntimeID string
}

type HealthResult struct {
	Healthy bool
	Message string
}

type OperationResult struct {
	State   OperationState
	Message string
}

type UpgradeResult struct {
	OperationResult
}

type RemoveOptions struct {
	KeepData bool
}

type ResolveRequest struct {
	Reference string
}

type ErrorCode string

const (
	ErrorCodeUnknownProvider   ErrorCode = "unknown_provider"
	ErrorCodeUnknownRuntime    ErrorCode = "unknown_runtime"
	ErrorCodeInvalidTransition ErrorCode = "invalid_transition"
	ErrorCodeDuplicateProvider ErrorCode = "duplicate_provider"
	ErrorCodeDuplicateRuntime  ErrorCode = "duplicate_runtime"
	ErrorCodeCombinationDenied ErrorCode = "combination_not_allowed"
	ErrorCodePrepareFailed     ErrorCode = "prepare_failed"
)

var (
	ErrUnknownProvider   = errors.New(string(ErrorCodeUnknownProvider))
	ErrUnknownRuntime    = errors.New(string(ErrorCodeUnknownRuntime))
	ErrInvalidTransition = errors.New(string(ErrorCodeInvalidTransition))
	ErrDuplicateProvider = errors.New(string(ErrorCodeDuplicateProvider))
	ErrDuplicateRuntime  = errors.New(string(ErrorCodeDuplicateRuntime))
	ErrCombinationDenied = errors.New(string(ErrorCodeCombinationDenied))
	ErrPrepareFailed     = errors.New(string(ErrorCodePrepareFailed))
)

type PlatformError struct {
	Code  ErrorCode
	cause error
}

func NewError(code ErrorCode, cause error) *PlatformError {
	return &PlatformError{Code: code, cause: cause}
}

func (e *PlatformError) Error() string {
	return string(e.Code)
}

func (e *PlatformError) Unwrap() error {
	switch e.Code {
	case ErrorCodeUnknownProvider:
		return ErrUnknownProvider
	case ErrorCodeUnknownRuntime:
		return ErrUnknownRuntime
	case ErrorCodeInvalidTransition:
		return ErrInvalidTransition
	case ErrorCodeDuplicateProvider:
		return ErrDuplicateProvider
	case ErrorCodeDuplicateRuntime:
		return ErrDuplicateRuntime
	case ErrorCodeCombinationDenied:
		return ErrCombinationDenied
	case ErrorCodePrepareFailed:
		return ErrPrepareFailed
	default:
		return nil
	}
}

func (e *PlatformError) Cause() error {
	return e.cause
}

func (e *PlatformError) Format(state fmt.State, verb rune) {
	_, _ = fmt.Fprint(state, e.Error())
}
