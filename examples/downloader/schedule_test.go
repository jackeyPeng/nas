package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeScheduleSettings(t *testing.T, s Settings) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := saveSettings(path, s); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSyncLimitsAppliesInitiallyAndSkipsUnchanged(t *testing.T) {
	fb := newFakeBackend()
	path := writeScheduleSettings(t, Settings{MaxDownloadKiB: 500, MaxUploadKiB: 100})
	last := &limitsPair{}
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	if err := syncLimits(context.Background(), fb, path, last, now); err != nil {
		t.Fatal(err)
	}
	if len(fb.limitsCalls) != 1 || fb.limitsCalls[0] != (limitsCall{downKiB: 500, upKiB: 100}) {
		t.Fatalf("首次同步应下发基础限速，got %+v", fb.limitsCalls)
	}
	if err := syncLimits(context.Background(), fb, path, last, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if len(fb.limitsCalls) != 1 {
		t.Fatalf("未变化限速不应重复下发，got %d 次", len(fb.limitsCalls))
	}
}

func TestSyncLimitsSwitchesAtScheduleBoundaries(t *testing.T) {
	fb := newFakeBackend()
	path := writeScheduleSettings(t, Settings{MaxDownloadKiB: 500, MaxUploadKiB: 100, ScheduleEnabled: true, ScheduleStart: "09:00", ScheduleEnd: "23:00", ScheduleDownloadKiB: 50, ScheduleUploadKiB: 10})
	last := &limitsPair{}
	for _, now := range []time.Time{
		time.Date(2026, 1, 1, 8, 59, 0, 0, time.UTC),
		time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 1, 23, 0, 0, 0, time.UTC),
	} {
		if err := syncLimits(context.Background(), fb, path, last, now); err != nil {
			t.Fatal(err)
		}
	}
	want := []limitsCall{{500, 100}, {50, 10}, {500, 100}}
	if len(fb.limitsCalls) != len(want) {
		t.Fatalf("下发次数 = %d, want %d", len(fb.limitsCalls), len(want))
	}
	for i := range want {
		if fb.limitsCalls[i] != want[i] {
			t.Errorf("第 %d 次下发 = %+v, want %+v", i, fb.limitsCalls[i], want[i])
		}
	}
}

func TestSyncLimitsHandlesCrossMidnightAndInvalidSettings(t *testing.T) {
	fb := newFakeBackend()
	path := writeScheduleSettings(t, Settings{MaxDownloadKiB: 500, MaxUploadKiB: 100, ScheduleEnabled: true, ScheduleStart: "22:00", ScheduleEnd: "06:00", ScheduleDownloadKiB: 50, ScheduleUploadKiB: 10})
	last := &limitsPair{}
	if err := syncLimits(context.Background(), fb, path, last, time.Date(2026, 1, 2, 1, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if fb.limitsCalls[0] != (limitsCall{downKiB: 50, upKiB: 10}) {
		t.Fatalf("跨午夜时段内应下发限速，got %+v", fb.limitsCalls[0])
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := syncLimits(context.Background(), fb, path, last, time.Date(2026, 1, 2, 7, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("损坏 settings 应返回错误而非崩溃")
	}
}
