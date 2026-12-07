// Command migration-fixture creates and inspects isolated databases for the
// deployment E2E test. It is intentionally outside production packages.
package main

import (
	"database/sql"
	"fmt"
	"os"

	_ "modernc.org/sqlite"

	"s2d/internal/store/sqlite"
)

var migrationFiles = []string{
	"001_initial.sql",
	"002_organization_tenancy.sql",
	"003_work_items.sql",
	"004_work_item_activity.sql",
	"005_project_team_access.sql",
}

func main() {
	if len(os.Args) != 3 {
		panic("usage: go run migration_fixture.go <v5|future|inspect> <database>")
	}
	var err error
	switch os.Args[1] {
	case "v5":
		err = createV5(os.Args[2])
	case "future":
		err = createFuture(os.Args[2])
	case "inspect":
		err = inspect(os.Args[2])
	default:
		panic("unknown fixture mode")
	}
	if err != nil {
		panic(err)
	}
}

func createV5(path string) error {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.Exec("PRAGMA foreign_keys = ON"); err != nil {
		return err
	}
	if _, err := db.Exec("CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at INTEGER NOT NULL)"); err != nil {
		return err
	}
	for i, name := range migrationFiles {
		script, err := os.ReadFile("internal/store/sqlite/migrations/" + name)
		if err != nil {
			return err
		}
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(string(script)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("%s: %w", name, err)
		}
		if _, err := tx.Exec("INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, 1)", i+1, name); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	for _, statement := range []string{
		"INSERT INTO users (id, email, display_name, password_hash, role, created_at) VALUES ('u1', 'fixture@example.test', 'Fixture', 'unused', 'admin', 1)",
		"INSERT INTO organizations (id, name, slug, created_at) VALUES ('o1', 'Fixture org', 'fixture-org', 1)",
		"INSERT INTO organization_members (organization_id, user_id, created_at) VALUES ('o1', 'u1', 1)",
		"INSERT INTO projects (id, organization_id, name, slug, owner_id, created_at) VALUES ('p1', 'o1', 'Fixture project', 'fixture', 'u1', 1)",
		"INSERT INTO project_members (project_id, user_id, role, created_at) VALUES ('p1', 'u1', 'owner', 1)",
		"INSERT INTO work_items (id, project_id, number, title, status, priority, creator_id, created_at, updated_at) VALUES ('i1', 'p1', 1, 'Migration fixture', 'ready', 'high', 'u1', 1, 1)",
	} {
		if _, err := db.Exec(statement); err != nil {
			return err
		}
	}
	return nil
}

func createFuture(path string) error {
	store, err := sqlite.Open(path)
	if err != nil {
		return err
	}
	if err := store.Close(); err != nil {
		return err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.Exec("INSERT INTO schema_migrations (version, name, applied_at) VALUES (999, 'future', 1)")
	return err
}

func inspect(path string) error {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	defer db.Close()
	var version, users, projects, issues int
	for _, item := range []struct {
		query string
		value *int
	}{
		{"SELECT MAX(version) FROM schema_migrations", &version},
		{"SELECT COUNT(*) FROM users", &users},
		{"SELECT COUNT(*) FROM projects", &projects},
		{"SELECT COUNT(*) FROM work_items", &issues},
	} {
		if err := db.QueryRow(item.query).Scan(item.value); err != nil {
			return err
		}
	}
	fmt.Printf("schema=%d users=%d projects=%d issues=%d\n", version, users, projects, issues)
	return nil
}
