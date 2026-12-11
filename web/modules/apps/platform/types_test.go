package platform

import (
	"errors"
	"strings"
	"testing"
)

func TestProviderAndRuntimeKindsRejectUnknownValues(t *testing.T) {
	if _, err := ParseProviderKind("unknown-provider"); !errors.Is(err, ErrUnknownProvider) {
		t.Fatalf("ParseProviderKind() error = %v, want ErrUnknownProvider", err)
	}
	if _, err := ParseRuntimeKind("unknown-runtime"); !errors.Is(err, ErrUnknownRuntime) {
		t.Fatalf("ParseRuntimeKind() error = %v, want ErrUnknownRuntime", err)
	}
	if got, err := ParseProviderKind(string(ProviderManagedPackage)); err != nil || got != ProviderManagedPackage {
		t.Fatalf("ParseProviderKind(managed-package) = %q, %v", got, err)
	}
	if got, err := ParseRuntimeKind(string(RuntimeNativeSystemd)); err != nil || got != RuntimeNativeSystemd {
		t.Fatalf("ParseRuntimeKind(native-systemd) = %q, %v", got, err)
	}
}

func TestOperationStateRejectsUnknownTransition(t *testing.T) {
	if err := ValidateOperationTransition(StateResolved, OperationState("unknown")); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("ValidateOperationTransition() error = %v, want ErrInvalidTransition", err)
	}
	if err := ValidateOperationTransition(StateHealthy, StatePrepared); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("invalid backwards transition error = %v, want ErrInvalidTransition", err)
	}
	if err := ValidateOperationTransition(StateResolved, StatePermissionPending); err != nil {
		t.Fatalf("valid transition rejected: %v", err)
	}
}

func TestErrorDoesNotExposeSecret(t *testing.T) {
	secret := "top-secret-token"
	err := NewError(ErrorCodePrepareFailed, errors.New("backend said "+secret))

	if !errors.Is(err, ErrPrepareFailed) {
		t.Fatalf("wrapped error = %v, want ErrPrepareFailed", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("error leaks secret: %q", err)
	}
	if strings.Contains(err.Error(), "backend said") {
		t.Fatalf("error leaks internal cause: %q", err)
	}
}
