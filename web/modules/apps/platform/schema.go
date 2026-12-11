package platform

import (
	"database/sql"
	"fmt"
	"sort"
)

// CompatibilityBinding projects legacy registry rows onto the provider/runtime
// model without mutating legacy data.
type CompatibilityBinding struct {
	AppID    string
	Provider ProviderKind
	Runtime  RuntimeKind
}

// MigrateSchema creates the provider/runtime persistence tables atomically.
// Every statement is idempotent; any failure rolls the entire migration back.
func MigrateSchema(db *sql.DB) error {
	return migrateSchemaStatements(db, []string{
		`CREATE TABLE IF NOT EXISTS app_operations (
			operation_id  TEXT PRIMARY KEY,
			app_id        TEXT NOT NULL,
			kind          TEXT NOT NULL,
			provider_kind TEXT NOT NULL,
			runtime_kind  TEXT NOT NULL,
			state         TEXT NOT NULL,
			error_code    TEXT NOT NULL DEFAULT '',
			error_message TEXT NOT NULL DEFAULT '',
			started_at    TEXT NOT NULL,
			updated_at    TEXT NOT NULL,
			grant_digest  TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS app_grants (
			app_id          TEXT PRIMARY KEY,
			requested_json  TEXT NOT NULL,
			approved_json   TEXT NOT NULL,
			effective_json  TEXT NOT NULL,
			digest          TEXT NOT NULL,
			revision        INTEGER NOT NULL,
			updated_at      TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS app_secret_refs (
			app_id      TEXT NOT NULL,
			secret_ref  TEXT NOT NULL,
			version     INTEGER NOT NULL,
			status      TEXT NOT NULL,
			created_at  TEXT NOT NULL,
			updated_at  TEXT NOT NULL,
			PRIMARY KEY (app_id, secret_ref, version)
		)`,
	})
}

func migrateSchemaStatements(db *sql.DB, statements []string) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin apps platform schema migration: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, statement := range statements {
		if _, err := tx.Exec(statement); err != nil {
			return fmt.Errorf("apply apps platform schema migration: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit apps platform schema migration: %w", err)
	}
	return nil
}

// LegacyCompatibilityBindings returns a deterministic compatibility projection
// for existing installed/external_apps rows. It does not create or update rows.
func LegacyCompatibilityBindings(db *sql.DB) ([]CompatibilityBinding, error) {
	bindings := make([]CompatibilityBinding, 0)

	appendRows := func(query string, provider ProviderKind, runtime RuntimeKind) error {
		rows, err := db.Query(query)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			bindings = append(bindings, CompatibilityBinding{AppID: id, Provider: provider, Runtime: runtime})
		}
		return rows.Err()
	}

	if err := appendRows(`SELECT id FROM installed`, ProviderManagedPackage, RuntimeNativeSystemd); err != nil {
		return nil, fmt.Errorf("read installed compatibility rows: %w", err)
	}
	if err := appendRows(`SELECT id FROM external_apps`, ProviderExternalRegistry, RuntimeExternalService); err != nil {
		return nil, fmt.Errorf("read external compatibility rows: %w", err)
	}

	sort.Slice(bindings, func(i, j int) bool {
		if bindings[i].AppID != bindings[j].AppID {
			return bindings[i].AppID < bindings[j].AppID
		}
		if bindings[i].Provider != bindings[j].Provider {
			return bindings[i].Provider < bindings[j].Provider
		}
		return bindings[i].Runtime < bindings[j].Runtime
	})
	return bindings, nil
}
