package diskmgmt

import (
	"fmt"
	"sync"
	"testing"
)

// ═══════════════════════════════════════════════════════════
// 批次5-item6 回归测试：ApplyPendingOps 没有任何锁保护。GetPendingOps()
// 先整表查询一次快照，循环结束后才按 succeededIDs 逐条 DELETE——两次并发
// 调用（例如前端用户快速点了两次"应用"按钮，或两个浏览器 tab 同时点）
// 各自拿到的 ops 快照会包含同一批尚未被删除的队列项，于是同一条 op 被
// executeCreateFolder/executeUpdateFolder/executeDeleteFolder 执行两次：
// mkdir -p 对已存在目录是幂等的，不会报错，但 chown/ensureFolderUser/
// ApplyHomeACL/setFolderQuota 等副作用都被重复触发一次，且两个协程都会把
// 同一个 op.ID 判定为"成功"并各自执行一次 DELETE（第二次 DELETE 实际上
// 什么也删不到，但没有任何机制阻止第二次的 executeCreateFolder 真正跑一遍）。
//
// 用 sudoExecFn 录制 "mkdir" 调用次数来验证：N 个协程各自提交一条独立的
// create 类 PendingOp 并同时调用 ApplyPendingOps，每条 op 的 mkdir 必须
// 精确执行一次，不能因为两个协程的 GetPendingOps() 快照重叠而被执行两次。
// ═══════════════════════════════════════════════════════════

func TestApplyPendingOps_ConcurrentCalls_EachOpExecutedExactlyOnce(t *testing.T) {
	DiscardPendingOps()
	withStubSyncAllConfigs(t, nil)

	const n = 8
	var mu sync.Mutex
	mkdirCalls := map[string]int{}

	orig := sudoExecFn
	sudoExecFn = func(name string, args ...string) (string, error) {
		if name == "mkdir" && len(args) >= 2 {
			mu.Lock()
			mkdirCalls[args[1]]++
			mu.Unlock()
		}
		return "", nil
	}
	t.Cleanup(func() { sudoExecFn = orig })

	for i := 0; i < n; i++ {
		folderName := fmt.Sprintf("concurfolder%d", i)
		if err := AddPendingOp(PendingOp{
			Action: "create", FolderName: folderName,
			FolderPath: "/data/poolX/" + folderName,
			Pool:       "poolX", Permission: "readwrite", SambaShare: true,
		}); err != nil {
			t.Fatalf("AddPendingOp(%s) 失败: %v", folderName, err)
		}
	}

	var wg sync.WaitGroup
	const callers = 4
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ApplyPendingOps(newApplyRequest(t))
		}()
	}
	wg.Wait()

	// 队列必须彻底清空：所有 op 都应被成功处理且仅处理一次。
	if remaining := GetPendingOps(); len(remaining) != 0 {
		t.Errorf("并发 ApplyPendingOps 结束后队列应清空，got %d 条残留: %+v", len(remaining), remaining)
	}

	for i := 0; i < n; i++ {
		folderName := fmt.Sprintf("concurfolder%d", i)
		path := "/data/poolX/" + folderName
		mu.Lock()
		count := mkdirCalls[path]
		mu.Unlock()
		if count != 1 {
			t.Errorf("folder %s 的 mkdir 应被精确执行 1 次，got %d 次（并发调用间缺乏互斥，op 被重复执行）", folderName, count)
		}
	}
}
