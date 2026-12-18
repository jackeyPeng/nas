package hardware

import (
	"reflect"
	"testing"

	"nas-panel/common"
)

func TestModule_MetadataAndLifecycle(t *testing.T) {
	m := New()

	if got := m.Name(); got != "hardware" {
		t.Errorf("Name() = %q, want %q", got, "hardware")
	}
	if got, want := m.Meta(), (common.ModuleMeta{Page: "hardware"}); !reflect.DeepEqual(got, want) {
		t.Errorf("Meta() = %#v, want %#v", got, want)
	}
	if err := m.Init(common.InitContext{}); err != nil {
		t.Errorf("Init() = %v, want nil", err)
	}
	if got := m.Health().Status; got != common.HealthUnknown {
		t.Errorf("Health().Status = %q, want %q", got, common.HealthUnknown)
	}
	if got := m.Capabilities().Level; got != common.CapReadSystem {
		t.Errorf("Capabilities().Level = %v, want %v", got, common.CapReadSystem)
	}
	if got := len(m.Migrations()); got != 0 {
		t.Errorf("len(Migrations()) = %d, want 0", got)
	}
}
