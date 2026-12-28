package main

import (
	"context"
	"fmt"
	"log"
	"time"
)

// limitsPair 是最近一次成功下发给 aria2 的实际限速值。
type limitsPair struct {
	downKiB int
	upKiB   int
	set     bool
}

// syncLimits 读取当前设置，并且只在实际限速变化时才下发给 aria2。
func syncLimits(ctx context.Context, backend aria2Backend, settingsPath string, last *limitsPair, now time.Time) error {
	settings, err := loadSettings(settingsPath)
	if err != nil {
		return fmt.Errorf("读取 settings.json 失败: %w", err)
	}
	downKiB, upKiB, _ := effectiveLimits(settings, now)
	if last.set && last.downKiB == downKiB && last.upKiB == upKiB {
		return nil
	}
	if err := backend.applyLimits(ctx, downKiB, upKiB); err != nil {
		return err
	}
	last.downKiB = downKiB
	last.upKiB = upKiB
	last.set = true
	return nil
}

// runLimitScheduler 在启动时及每个 interval 同步生效限速，ctx 取消后退出。
func runLimitScheduler(ctx context.Context, backend aria2Backend, settingsPath string, interval time.Duration, now func() time.Time) {
	last := &limitsPair{}
	sync := func() {
		if err := syncLimits(ctx, backend, settingsPath, last, now()); err != nil {
			log.Printf("同步时段限速失败，已跳过本轮: %v", err)
		}
	}
	sync()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			sync()
		}
	}
}
