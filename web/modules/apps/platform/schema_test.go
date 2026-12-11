package platform

import (
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
)

func openSchemaTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func tableExists(t *testing.T, db *sql.DB, name string) bool {
	t.Helper()
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&count); err != nil {
		t.Fatalf("query sqlite_master for %s: %v", name, err)
	}
	return count == 1
}

func TestMigrateSchemaCreatesOperationGrantAndSecretRefTables(t *testing.T) {
	db := openSchemaTestDB(t)

	if err := MigrateSchema(db); err != nil {
		t.Fatalf("MigrateSchema: %v", err)
	}

	for _, name := range []string{"app_operations", "app_grants", "app_secret_refs"} {
		if !tableExists(t, db, name) {
			t.Fatalf("table %s was not created", name)
		}
	}

	if _, err := db.Exec(`INSERT INTO app_operations
		(operation_id, app_id, kind, provider_kind, runtime_kind, state, error_code, error_message, started_at, updated_at, grant_digest)
		VALUES ('op-1', 'photos', 'install', 'managed-package', 'native-systemd', 'resolved', '', '', '2026-12-11T00:00:00Z', '2026-12-11T00:00:00Z', 'digest-1')`); err != nil {
		t.Fatalf("insert app_operations row: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO app_grants
		(app_id, requested_json, approved_json, effective_json, digest, revision, updated_at)
		VALUES ('photos', '{"storage":[]}', '{"storage":[]}', '{"storage":[]}', 'digest-1', 1, '2026-12-11T00:00:00Z')`); err != nil {
		t.Fatalf("insert app_grants row: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO app_secret_refs
		(app_id, secret_ref, version, status, created_at, updated_at)
		VALUES ('photos', 'apps/photos/db', 2, 'active', '2026-12-11T00:00:00Z', '2026-12-11T00:00:00Z')`); err != nil {
		t.Fatalf("insert app_secret_refs row: %v", err)
	}

	var secretRef string
	var version int
	var status string
	if err := db.QueryRow(`SELECT secret_ref, version, status FROM app_secret_refs WHERE app_id = 'photos'`).Scan(&secretRef, &version, &status); err != nil {
		t.Fatalf("read secret ref metadata: %v", err)
	}
	if secretRef != "apps/photos/db" || version != 2 || status != "active" {
		t.Fatalf("secret metadata = (%q, %d, %q), want (apps/photos/db, 2, active)", secretRef, version, status)
	}

	rows, err := db.Query(`PRAGMA table_info(app_secret_refs)`)
	if err != nil {
		t.Fatalf("PRAGMA table_info(app_secret_refs): %v", err)
	}
	defer rows.Close()
	var columns []string
	for rows.Next() {
		var cid int
		var name, columnType string
		var notNull, primaryKey int
		var defaultValue any
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			t.Fatalf("scan app_secret_refs column: %v", err)
		}
		columns = append(columns, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate app_secret_refs columns: %v", err)
	}
	wantColumns := []string{"app_id", "secret_ref", "version", "status", "created_at", "updated_at"}
	if len(columns) != len(wantColumns) {
		t.Fatalf("app_secret_refs columns = %v, want %v", columns, wantColumns)
	}
	for i := range wantColumns {
		if columns[i] != wantColumns[i] {
			t.Fatalf("app_secret_refs columns = %v, want %v", columns, wantColumns)
		}
	}
}

func TestMigrateSchemaIsIdempotentAndPreservesData(t *testing.T) {
	db := openSchemaTestDB(t)
	if err := MigrateSchema(db); err != nil {
		t.Fatalf("first MigrateSchema: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO app_grants
		(app_id, requested_json, approved_json, effective_json, digest, revision, updated_at)
		VALUES ('photos', '{}', '{}', '{}', 'digest-1', 7, '2026-12-11T00:00:00Z')`); err != nil {
		t.Fatalf("insert grant: %v", err)
	}

	if err := MigrateSchema(db); err != nil {
		t.Fatalf("second MigrateSchema: %v", err)
	}

	var revision int
	if err := db.QueryRow(`SELECT revision FROM app_grants WHERE app_id = 'photos'`).Scan(&revision); err != nil {
		t.Fatalf("read preserved grant: %v", err)
	}
	if revision != 7 {
		t.Fatalf("revision = %d, want preserved value 7", revision)
	}
}

func TestMigrateSchemaRollsBackAllDDLWhenAnyStatementFails(t *testing.T) {
	db := openSchemaTestDB(t)
	statements := []string{
		`CREATE TABLE app_operations (operation_id TEXT PRIMARY KEY)`,
		`THIS IS NOT VALID SQL`,
		`CREATE TABLE app_secret_refs (app_id TEXT PRIMARY KEY)`,
	}

	if err := migrateSchemaStatements(db, statements); err == nil {
		t.Fatal("migrateSchemaStatements unexpectedly succeeded with invalid SQL")
	}

	if tableExists(t, db, "app_operations") {
		t.Fatal("app_operations survived failed migration; DDL was not rolled back atomically")
	}
	if tableExists(t, db, "app_secret_refs") {
		t.Fatal("app_secret_refs survived failed migration; DDL was not rolled back atomically")
	}
}

func TestLegacyCompatibilityBindingsMapInstalledAndExternalDeterministically(t *testing.T) {
	db := openSchemaTestDB(t)
	if _, err := db.Exec(`
		CREATE TABLE installed (id TEXT PRIMARY KEY);
		CREATE TABLE external_apps (id TEXT PRIMARY KEY);
		INSERT INTO installed (id) VALUES ('zeta'), ('alpha');
		INSERT INTO external_apps (id) VALUES ('omega'), ('beta');
	`); err != nil {
		t.Fatalf("create legacy fixture: %v", err)
	}
	if err := MigrateSchema(db); err != nil {
		t.Fatalf("MigrateSchema legacy DB: %v", err)
	}

	got, err := LegacyCompatibilityBindings(db)
	if err != nil {
		t.Fatalf("LegacyCompatibilityBindings: %v", err)
	}
	want := []CompatibilityBinding{
		{AppID: "alpha", Provider: ProviderManagedPackage, Runtime: RuntimeNativeSystemd},
		{AppID: "beta", Provider: ProviderExternalRegistry, Runtime: RuntimeExternalService},
		{AppID: "omega", Provider: ProviderExternalRegistry, Runtime: RuntimeExternalService},
		{AppID: "zeta", Provider: ProviderManagedPackage, Runtime: RuntimeNativeSystemd},
	}
	if len(got) != len(want) {
		t.Fatalf("bindings len = %d, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("binding[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestLegacyCompatibilityBindingsDoNotMutateLegacyRows(t *testing.T) {
	db := openSchemaTestDB(t)
	if _, err := db.Exec(`
		CREATE TABLE installed (id TEXT PRIMARY KEY, secret TEXT NOT NULL);
		CREATE TABLE external_apps (id TEXT PRIMARY KEY, url TEXT NOT NULL);
		INSERT INTO installed (id, secret) VALUES ('photos', 'legacy-secret');
		INSERT INTO external_apps (id, url) VALUES ('camera', 'https://camera.invalid');
	`); err != nil {
		t.Fatalf("create legacy fixture: %v", err)
	}

	if err := MigrateSchema(db); err != nil {
		t.Fatalf("MigrateSchema: %v", err)
	}
	if _, err := LegacyCompatibilityBindings(db); err != nil {
		t.Fatalf("LegacyCompatibilityBindings: %v", err)
	}

	var secret string
	if err := db.QueryRow(`SELECT secret FROM installed WHERE id = 'photos'`).Scan(&secret); err != nil {
		t.Fatalf("read installed row: %v", err)
	}
	if secret != "legacy-secret" {
		t.Fatalf("legacy installed secret changed to %q", secret)
	}
	var rawURL string
	if err := db.QueryRow(`SELECT url FROM external_apps WHERE id = 'camera'`).Scan(&rawURL); err != nil {
		t.Fatalf("read external row: %v", err)
	}
	if rawURL != "https://camera.invalid" {
		t.Fatalf("legacy external URL changed to %q", rawURL)
	}
}
