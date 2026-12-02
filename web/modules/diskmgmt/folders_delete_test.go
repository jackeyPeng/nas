package diskmgmt

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// TestHandleDeleteFolder_EnqueueFailure_ReportsErrorNotFakeSuccess 是 item 4
// 的核心回归：此前 handleDeleteFolder 先向客户端返回「已加入待应用队列」的
// 成功响应，然后才调用 AddPendingOp(...) 且完全丢弃其返回的 error——如果
// 入队本身失败（如元数据库不可用），用户已经收到"删除已排队"的假成功提示，
// 但队列里其实什么都没有，这个删除请求从此不知不觉地丢失。现在必须先确认
// 入队成功，再对外报告成功；入队失败要如实把错误返回给用户。
func TestHandleDeleteFolder_EnqueueFailure_ReportsErrorNotFakeSuccess(t *testing.T) {
	DiscardPendingOps()
	withBrokenConfigDB(t)

	form := strings.NewReader("path=%2Fdata%2FpoolX%2Fdelqfail1&confirm=yes")
	req := httptest.NewRequest("POST", "/api/folder/delete", form)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handleDeleteFolder(rec, req)

	if !strings.Contains(rec.Body.String(), "error") {
		t.Fatalf("入队失败时响应应包含 error 字段，而不是假成功，body=%s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "已加入待应用队列") {
		t.Errorf("入队失败后不应再对外报告「已加入待应用队列」的假成功，body=%s", rec.Body.String())
	}
}

// TestHandleDeleteFolder_Success_StillReportsQueued 验证正常入队成功时响应
// 不受本次修复影响，仍然是「已加入待应用队列」。
func TestHandleDeleteFolder_Success_StillReportsQueued(t *testing.T) {
	DiscardPendingOps()

	form := strings.NewReader("path=%2Fdata%2FpoolX%2Fdelqok1&confirm=yes")
	req := httptest.NewRequest("POST", "/api/folder/delete", form)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handleDeleteFolder(rec, req)

	if !strings.Contains(rec.Body.String(), "已加入待应用队列") {
		t.Fatalf("入队成功时应报告已加入待应用队列，body=%s", rec.Body.String())
	}

	found := false
	for _, op := range GetPendingOps() {
		if op.FolderPath == "/data/poolX/delqok1" {
			found = true
		}
	}
	if !found {
		t.Error("入队成功后队列里应能查到对应的 delete op")
	}
}
