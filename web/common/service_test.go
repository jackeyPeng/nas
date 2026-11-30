package common

import "testing"

// ============================================================
// service_test.go — ManagedService / ServiceRegistry 测试
// ============================================================

// fakeManagedService 是测试用的 ManagedService 实现，不调用任何真实
// 系统命令。
type fakeManagedService struct {
	name   string
	unit   string
	health HealthStatus
}

func (s *fakeManagedService) Name() string              { return s.name }
func (s *fakeManagedService) UnitName() string          { return s.unit }
func (s *fakeManagedService) Installed() bool           { return true }
func (s *fakeManagedService) Install() error            { return nil }
func (s *fakeManagedService) Uninstall() error          { return nil }
func (s *fakeManagedService) Enable() error             { return nil }
func (s *fakeManagedService) Disable() error            { return nil }
func (s *fakeManagedService) Ready() bool               { return true }
func (s *fakeManagedService) HealthCheck() HealthStatus { return s.health }
func (s *fakeManagedService) ConfigPaths() []string     { return []string{"/etc/fake/fake.conf"} }

func TestServiceRegistry_RegisterDuplicatePanics(t *testing.T) {
	r := NewServiceRegistry()
	r.Register(&fakeManagedService{name: "dup", unit: "dup.service"})

	defer func() {
		if recover() == nil {
			t.Error("Register() with duplicate name did not panic")
		}
	}()
	r.Register(&fakeManagedService{name: "dup", unit: "dup.service"})
}

// TestServiceRegistry_RegisterNilServicePanics 与 Registry（模块注册表）
// 的 nil 校验保持一致：nil 服务是编程错误，必须在注册期显式 panic。
func TestServiceRegistry_RegisterNilServicePanics(t *testing.T) {
	r := NewServiceRegistry()
	defer func() {
		if recover() == nil {
			t.Error("Register(nil) did not panic")
		}
	}()
	r.Register(nil)
}

// TestServiceRegistry_RegisterInvalidNamePanics 校验服务名格式
// （^[a-z][a-z0-9_-]{1,31}$，与 Registry.Register 的模块名格式共用
// validateIdentifier 但额外允许连字符），覆盖非法/空/过长名字。注意
// 连字符本身对服务名是合法的（见 TestServiceRegistry_RegisterValidNameBoundaries），
// 不在这里的非法用例列表中。
func TestServiceRegistry_RegisterInvalidNamePanics(t *testing.T) {
	cases := []struct {
		name string
		id   string
	}{
		{"empty", ""},
		{"too short (1 char)", "a"},
		{"uppercase", "Svc"},
		{"starts with digit", "1svc"},
		{"starts with hyphen", "-svc"},
		{"contains space", "svc a"},
		{"too long (33 chars)", "abcdefghijklmnopqrstuvwxyzabcdefg"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := NewServiceRegistry()
			defer func() {
				if recover() == nil {
					t.Errorf("Register() with name %q did not panic", c.id)
				}
			}()
			r.Register(&fakeManagedService{name: c.id, unit: "x.service"})
		})
	}
}

// TestServiceRegistry_RegisterValidNameBoundaries 验证服务名格式比模块名
// 格式多放宽的部分：连字符允许出现在首字符之后。真实服务命名习惯如
// "examplemodule-demo"、"rclone-s3" 必须能注册成功，这是本次修复的核心
// 回归用例——服务名校验此前误用了模块名的正则，会把这类合法服务名
// panic 掉。
func TestServiceRegistry_RegisterValidNameBoundaries(t *testing.T) {
	cases := []string{
		"examplemodule-demo", // 真实场景：示例服务的实际名字
		"rclone-s3",          // 真实场景：常见的服务命名习惯
		"a-b",                // 连字符出现在最短合法长度附近
		"svc_a",              // 下划线仍然合法（与模块名格式一致的部分）
	}
	for _, name := range cases {
		t.Run(name, func(t *testing.T) {
			r := NewServiceRegistry()
			r.Register(&fakeManagedService{name: name, unit: "x.service"})
			if _, ok := r.Get(name); !ok {
				t.Errorf("Register() with valid service name %q was not registered", name)
			}
		})
	}
}

// TestServiceRegistry_List_SortedByName 验证 List() 返回按 Name 排序的
// 确定性列表——map 遍历顺序不保证稳定，消费者（如健康检查汇总、未来的
// 管理页面列表）需要可重复的输出顺序，不应该每次调用结果乱序。
func TestServiceRegistry_List_SortedByName(t *testing.T) {
	r := NewServiceRegistry()
	r.Register(&fakeManagedService{name: "svc_c", unit: "c.service"})
	r.Register(&fakeManagedService{name: "svc_a", unit: "a.service"})
	r.Register(&fakeManagedService{name: "svc_b", unit: "b.service"})

	all := r.List()
	if len(all) != 3 {
		t.Fatalf("List() returned %d services, want 3", len(all))
	}
	want := []string{"svc_a", "svc_b", "svc_c"}
	for i, w := range want {
		if all[i].Name() != w {
			t.Errorf("List()[%d].Name() = %q, want %q (order = %v)", i, all[i].Name(), w, namesOf(all))
		}
	}
}

func namesOf(services []ManagedService) []string {
	names := make([]string, len(services))
	for i, s := range services {
		names[i] = s.Name()
	}
	return names
}

func TestServiceRegistry_GetListHealthSnapshot(t *testing.T) {
	r := NewServiceRegistry()
	a := &fakeManagedService{name: "svc_a", unit: "svc-a.service", health: HealthStatus{Status: HealthHealthy}}
	b := &fakeManagedService{name: "svc_b", unit: "svc-b.service", health: HealthStatus{Status: HealthUnhealthy}}
	r.Register(a)
	r.Register(b)

	got, ok := r.Get("svc_a")
	if !ok {
		t.Fatal("Get(svc_a) ok = false, want true")
	}
	if got.Name() != "svc_a" {
		t.Errorf("Get(svc_a).Name() = %q, want svc_a", got.Name())
	}

	if _, ok := r.Get("missing"); ok {
		t.Error("Get(missing) ok = true, want false")
	}

	all := r.List()
	if len(all) != 2 {
		t.Fatalf("List() returned %d services, want 2", len(all))
	}

	snap := r.HealthSnapshot()
	if len(snap) != 2 {
		t.Fatalf("HealthSnapshot() returned %d entries, want 2", len(snap))
	}
	if snap["svc_a"].Status != HealthHealthy {
		t.Errorf("HealthSnapshot()[svc_a].Status = %q, want %q", snap["svc_a"].Status, HealthHealthy)
	}
	if snap["svc_b"].Status != HealthUnhealthy {
		t.Errorf("HealthSnapshot()[svc_b].Status = %q, want %q", snap["svc_b"].Status, HealthUnhealthy)
	}
}
