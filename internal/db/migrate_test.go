package db

import (
	"errors"
	"github.com/DATA-DOG/go-sqlmock"
	"testing"
)

func TestMigrationLedger(t *testing.T) {
	for _, step := range []string{"applied", "new", "invalid SQL", "ledger failure", "commit failure"} {
		t.Run(step, func(t *testing.T) {
			db, m, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			name := "012_unique_active_uid.sql"
			count := 0
			if step == "applied" {
				count = 1
			}
			m.ExpectQuery("SELECT COUNT.*schema_migrations").WithArgs(name).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(count))
			failure := errors.New("db failure")
			if count == 0 {
				m.ExpectBegin()
				ddl := m.ExpectExec("CREATE UNIQUE INDEX IF NOT EXISTS nodes_active_uid_unique")
				if step == "invalid SQL" {
					ddl.WillReturnError(failure)
					m.ExpectRollback()
				} else {
					ddl.WillReturnResult(sqlmock.NewResult(0, 0))
					ledger := m.ExpectExec("INSERT INTO schema_migrations").WithArgs(name)
					if step == "ledger failure" {
						ledger.WillReturnError(failure)
						m.ExpectRollback()
					} else {
						ledger.WillReturnResult(sqlmock.NewResult(0, 1))
						commit := m.ExpectCommit()
						if step == "commit failure" {
							commit.WillReturnError(failure)
						}
					}
				}
			}
			err = runMigration(db, name)
			if step == "new" || step == "applied" {
				if err != nil {
					t.Fatal(err)
				}
			} else if !errors.Is(err, failure) {
				t.Fatalf("lost error %v", err)
			}
			if err := m.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
func TestMigrateTwice(t *testing.T) {
	db, m, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	files, err := migrationsFS.ReadDir("migrations")
	if err != nil || len(files) < 12 {
		t.Fatal("embedded migration missing")
	}
	for run := 0; run < 2; run++ {
		m.ExpectExec("CREATE TABLE IF NOT EXISTS schema_migrations").WillReturnResult(sqlmock.NewResult(0, 0))
		for _, entry := range files {
			m.ExpectQuery("SELECT COUNT").WithArgs(entry.Name()).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(run))
			if run == 0 {
				m.ExpectBegin()
				m.ExpectExec(".+").WillReturnResult(sqlmock.NewResult(0, 1))
				m.ExpectExec("INSERT INTO schema_migrations").WithArgs(entry.Name()).WillReturnResult(sqlmock.NewResult(0, 1))
				m.ExpectCommit()
			}
		}
		if err = Migrate(db); err != nil {
			t.Fatal(err)
		}
	}
	if err = m.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
