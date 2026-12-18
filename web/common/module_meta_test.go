package common

import (
	"net/http"
	"reflect"
	"testing"
	"time"
)

// metaModule is a fake LifecycleModule that also implements MetaProvider.
type metaModule struct {
	name string
	meta ModuleMeta
}

func (m *metaModule) Name() string            { return m.name }
func (m *metaModule) Init(InitContext) error  { return nil }
func (m *metaModule) Routes(*http.ServeMux)   {}
func (m *metaModule) Migrations() []Migration { return nil }
func (m *metaModule) Health() HealthStatus {
	return HealthStatus{Status: HealthUnknown, CheckedAt: time.Now()}
}
func (m *metaModule) Capabilities() Capabilities { return Capabilities{Level: CapReadSystem} }
func (m *metaModule) Meta() ModuleMeta           { return m.meta }

// TestModuleInfos_EditionFiltering verifies the four filter cases described in the plan:
// A: Editions nil → visible in both editions
// B: Editions ["hub"] → visible only in hub
// C: Editions ["nas"] → visible only in nas
// unknown edition → treated as nas (fail-closed)
func TestModuleInfos_EditionFiltering(t *testing.T) {
	r := NewRegistry()
	r.Register(&metaModule{name: "moda", meta: ModuleMeta{Page: "moda", Order: 1}})                            // A: nil Editions
	r.Register(&metaModule{name: "modb", meta: ModuleMeta{Page: "modb", Editions: []string{"hub"}, Order: 2}}) // B: hub only
	r.Register(&metaModule{name: "modc", meta: ModuleMeta{Page: "modc", Editions: []string{"nas"}, Order: 3}}) // C: nas only

	nasInfos := r.ModuleInfos("nas")
	if len(nasInfos) != 2 {
		t.Fatalf("ModuleInfos(nas) len = %d, want 2 (A and C)", len(nasInfos))
	}
	nasNames := map[string]bool{}
	for _, i := range nasInfos {
		nasNames[i.Name] = true
	}
	if !nasNames["moda"] || !nasNames["modc"] {
		t.Errorf("ModuleInfos(nas) names = %v, want moda and modc", nasNames)
	}

	hubInfos := r.ModuleInfos("hub")
	if len(hubInfos) != 2 {
		t.Fatalf("ModuleInfos(hub) len = %d, want 2 (A and B)", len(hubInfos))
	}
	hubNames := map[string]bool{}
	for _, i := range hubInfos {
		hubNames[i.Name] = true
	}
	if !hubNames["moda"] || !hubNames["modb"] {
		t.Errorf("ModuleInfos(hub) names = %v, want moda and modb", hubNames)
	}

	// unknown edition → behaves like nas
	unknownInfos := r.ModuleInfos("unknown")
	if len(unknownInfos) != 2 {
		t.Fatalf("ModuleInfos(unknown) len = %d, want 2 (same as nas)", len(unknownInfos))
	}
	unknownNames := map[string]bool{}
	for _, i := range unknownInfos {
		unknownNames[i.Name] = true
	}
	if !unknownNames["moda"] || !unknownNames["modc"] {
		t.Errorf("ModuleInfos(unknown) names = %v, want moda and modc", unknownNames)
	}
}

// TestModuleInfos_PageDefaultsToName verifies that Page falls back to Name() when empty.
func TestModuleInfos_PageDefaultsToName(t *testing.T) {
	r := NewRegistry()
	r.Register(&metaModule{name: "mymod", meta: ModuleMeta{}}) // Page is empty
	infos := r.ModuleInfos("nas")
	if len(infos) != 1 {
		t.Fatalf("ModuleInfos len = %d, want 1", len(infos))
	}
	if infos[0].Page != "mymod" {
		t.Errorf("Page = %q, want %q (Name fallback)", infos[0].Page, "mymod")
	}
}

// TestModuleInfos_GroupDefaultsToMain verifies that Group falls back to "main" when empty.
func TestModuleInfos_GroupDefaultsToMain(t *testing.T) {
	r := NewRegistry()
	r.Register(&metaModule{name: "grpmod", meta: ModuleMeta{}}) // Group is empty
	infos := r.ModuleInfos("nas")
	if len(infos) != 1 {
		t.Fatalf("ModuleInfos len = %d, want 1", len(infos))
	}
	if infos[0].Group != "main" {
		t.Errorf("Group = %q, want \"main\" (default)", infos[0].Group)
	}
}

// TestModuleInfos_SortOrder verifies Group asc → Order asc → Name asc.
func TestModuleInfos_SortOrder(t *testing.T) {
	r := NewRegistry()
	r.Register(&metaModule{name: "bmod", meta: ModuleMeta{Group: "main", Order: 10}})
	r.Register(&metaModule{name: "amod", meta: ModuleMeta{Group: "main", Order: 10}})
	r.Register(&metaModule{name: "cmod", meta: ModuleMeta{Group: "aaa", Order: 99}})
	infos := r.ModuleInfos("nas")
	if len(infos) != 3 {
		t.Fatalf("ModuleInfos len = %d, want 3", len(infos))
	}
	// cmod is in group "aaa" which sorts before "main"
	if infos[0].Name != "cmod" {
		t.Errorf("infos[0].Name = %q, want cmod (group aaa < main)", infos[0].Name)
	}
	// amod sorts before bmod (same group/order, alphabetical name)
	if infos[1].Name != "amod" {
		t.Errorf("infos[1].Name = %q, want amod", infos[1].Name)
	}
	if infos[2].Name != "bmod" {
		t.Errorf("infos[2].Name = %q, want bmod", infos[2].Name)
	}
}

// TestWrapLegacyWithMeta verifies that the returned module satisfies MetaProvider
// and that Health returns HealthUnknown.
func TestWrapLegacyWithMeta(t *testing.T) {
	wantMeta := ModuleMeta{Page: "legacy", LabelKey: "nav.legacy", Icon: "🧪", Group: "toolbox", Order: 5}
	m := WrapLegacyWithMeta("legacymod", func(mux *http.ServeMux) {}, Capabilities{Level: CapReadSystem}, wantMeta)

	mp, ok := m.(MetaProvider)
	if !ok {
		t.Fatal("WrapLegacyWithMeta result does not implement MetaProvider")
	}
	got := mp.Meta()
	if !reflect.DeepEqual(got, wantMeta) {
		t.Errorf("Meta() = %+v, want %+v", got, wantMeta)
	}
	if m.Health().Status != HealthUnknown {
		t.Errorf("Health().Status = %q, want %q", m.Health().Status, HealthUnknown)
	}
}

// TestModuleInfos_CaseInsensitiveEdition ensures "NAS" / "HUB" match correctly.
func TestModuleInfos_CaseInsensitiveEdition(t *testing.T) {
	r := NewRegistry()
	r.Register(&metaModule{name: "nasonly", meta: ModuleMeta{Editions: []string{"nas"}}})
	infos := r.ModuleInfos("NAS")
	if len(infos) != 1 {
		t.Errorf("ModuleInfos(NAS) len = %d, want 1 (case-insensitive)", len(infos))
	}
}
