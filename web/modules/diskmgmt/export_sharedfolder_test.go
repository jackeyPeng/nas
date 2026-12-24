package diskmgmt

import (
	"os"
	"path/filepath"
	"testing"

	"nas-panel/common"
)

func TestLookupSharedFolder(t *testing.T) {
	// 用临时目录隔离 folders.db，避免触碰宿主 /opt/nas/data。
	t.Setenv("NAS_DATA_DIR", t.TempDir())

	// 建库、建表，然后插入一行——先有数据才不会触发 seedFromFileSystem 扫 /data。
	db, err := common.OpenSQLite(configDBPath())
	if err != nil {
		t.Fatalf("建临时库失败: %v", err)
	}
	ensureFoldersSchema(db)
	_, err = db.Exec("INSERT INTO folders(name,path,pool,permission) VALUES('downloads','/data/nas9/downloads','nas9','readwrite')")
	if err != nil {
		t.Fatalf("插入测试行失败: %v", err)
	}
	db.Close()

	// (a) 精确命中。
	meta, ok, err := LookupSharedFolder("/data/nas9/downloads")
	if err != nil {
		t.Fatalf("(a) 期望 err==nil，got: %v", err)
	}
	if !ok {
		t.Fatal("(a) 期望 ok=true")
	}
	if meta.Name != "downloads" {
		t.Fatalf("(a) 期望 meta.Name==\"downloads\"，got %q", meta.Name)
	}

	// (b) 尾斜杠输入，path.Clean 后应等同精确路径。
	_, ok, err = LookupSharedFolder("/data/nas9/downloads/")
	if err != nil {
		t.Fatalf("(b) 期望 err==nil，got: %v", err)
	}
	if !ok {
		t.Fatal("(b) 尾斜杠输入应命中（path.Clean 后与精确路径等值）")
	}

	// (c) 不存在的路径，未命中但无错误。
	_, ok, err = LookupSharedFolder("/data/nas9/other")
	if err != nil {
		t.Fatalf("(c) 期望 err==nil，got: %v", err)
	}
	if ok {
		t.Fatal("(c) 期望 ok=false（路径不存在）")
	}
}

// TestLookupSharedFolder_DBOpenFailure 验证 fail-closed 语义：
// NAS_DATA_DIR 指向一个普通文件的子路径（无法建库）→ 返回 err!=nil。
func TestLookupSharedFolder_DBOpenFailure(t *testing.T) {
	f := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(f, []byte("x"), 0600); err != nil {
		t.Fatalf("写临时文件失败: %v", err)
	}
	t.Setenv("NAS_DATA_DIR", filepath.Join(f, "sub"))

	_, ok, err := LookupSharedFolder("/data/nas9/downloads")
	if err == nil {
		t.Fatal("期望 err!=nil（NAS_DATA_DIR 不可用时必须 fail-closed），got nil")
	}
	if ok {
		t.Fatal("期望 ok=false（打开失败不应命中）")
	}
}
