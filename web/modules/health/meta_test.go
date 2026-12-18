package health

import (
	"reflect"
	"testing"

	"nas-panel/common"
)

func TestModule_MetadataAndLifecycle(t *testing.T) {
	m := New()

	if got := m.Name(); got != "health" {
		t.Errorf("Name() = %q, want %q", got, "health")
	}
	wantMeta := common.ModuleMeta{Page: "health", LabelKey: "nav.health", Icon: "❤️", Group: "overview", Order: 30}
	if got := m.Meta(); !reflect.DeepEqual(got, wantMeta) {
		t.Errorf("Meta() = %#v, want %#v", got, wantMeta)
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
