package datastore

import (
	"context"
	"testing"

	"booking-service/internal/models"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Tests for internal/datastore/outbox.go (P4_076-077).

// P4_076 — CreateOutboxEvent stores a JSON-marshalled payload.
func TestDatastore_CreateOutboxEvent(t *testing.T) {
	t.Run("P4_076_Success", func(t *testing.T) {
		db, mock := newMockDB(t)
		// Payload is the JSON-encoded event_data; use a flexible regex.
		mock.ExpectQuery(`INSERT INTO "outbox_events".*BOOKING_CREATED.*PENDING`).
			WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(1)))

		err := CreateOutboxEvent(context.Background(), db,
			models.EventTypeBookingCreated,
			map[string]string{"booking_id": "b1"},
		)
		require.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("P4_077_WithComplexData", func(t *testing.T) {
		db, mock := newMockDB(t)
		// Nested struct is marshalled to JSON; the SQL must contain the JSON.
		// The JSON-encoded payload contains escaped quotes when embedded in SQL.
		mock.ExpectQuery(`INSERT INTO "outbox_events".*nested.*value`).
			WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(2)))

		type nested struct {
			Value string `json:"nested"`
			Inner struct {
				X int `json:"x"`
			} `json:"inner"`
		}
		data := nested{Value: "value"}
		data.Inner.X = 42

		err := CreateOutboxEvent(context.Background(), db,
			models.EventTypePaymentCompleted,
			data,
		)
		require.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}
