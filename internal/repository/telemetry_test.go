package repository

import (
	"context"
	"errors"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/swiftlead/backend-swiftlet/internal/models"
	"testing"
	"time"
)

func TestReadingPersistence(t *testing.T) {
	db, m, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	repo := NewTelemetryRepository(db)
	now := time.Now().UTC().Truncate(time.Second)
	r := &models.SensorReading{SensorID: "s", Value: 0, RecordedAt: now, IsAnomaly: true}
	m.ExpectQuery("INSERT INTO sensor_readings").WithArgs("s", now, 0.0, true).WillReturnRows(sqlmock.NewRows([]string{"id", "created_at"}).AddRow(9, now))
	if err := repo.CreateReading(ctx, r); err != nil || r.ID != 9 || !r.CreatedAt.Equal(now) {
		t.Fatalf("write: %+v %v", r, err)
	}
	columns := []string{"id", "sensor_id", "recorded_at", "value", "is_anomaly", "created_at"}
	m.ExpectQuery("FROM sensor_readings .* ORDER BY recorded_at DESC").WithArgs("s", now, now, 1).WillReturnRows(sqlmock.NewRows(columns).AddRow(9, "s", now, 0.0, true, now)).RowsWillBeClosed()
	rows, err := repo.GetReadings(ctx, "s", now, now, 1)
	if err != nil || len(rows) != 1 || *rows[0] != *r {
		t.Fatalf("read: %v %v", rows, err)
	}
	m.ExpectQuery("FROM sensor_readings").WithArgs("s").WillReturnRows(sqlmock.NewRows(columns))
	latest, err := repo.GetLatestReading(ctx, "s")
	if latest != nil || err != nil {
		t.Fatal("missing reading must not become zero datum")
	}
	failure := errors.New("cursor error")
	m.ExpectQuery("FROM sensor_readings").WillReturnRows(sqlmock.NewRows(columns).AddRow(9, "s", now, 0, true, now).RowError(0, failure))
	if _, err := repo.GetReadings(ctx, "s", now, now, 1); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if err = m.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
func TestDuplicateIdentityAndMissingNode(t *testing.T) {
	db, m, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := NewNodeRepository(db)
	ctx := context.Background()
	m.ExpectQuery("INSERT INTO nodes").WillReturnError(&pq.Error{Code: "23505"})
	if err := repo.Create(ctx, &models.Node{}); err != ErrNodeConflict {
		t.Fatal(err)
	}
	m.ExpectQuery("UPDATE nodes").WillReturnError(&pq.Error{Code: "23505"})
	if err := repo.Update(ctx, &models.Node{}); err != ErrNodeConflict {
		t.Fatal(err)
	}
	m.ExpectQuery("UPPER.*REPLACE.*uninstalled_at IS NULL").WithArgs("020000000001").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	if _, err := repo.GetByESP32UID(ctx, "02:00:00:00:00:01"); err != ErrNodeNotFound {
		t.Fatal(err)
	}
	if err = m.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
