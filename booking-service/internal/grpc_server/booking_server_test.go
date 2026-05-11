package grpc_server

import (
	"context"
	"errors"
	"testing"

	"booking-service/internal/models"
	"booking-service/internal/services"
	"booking-service/internal/types"
	"booking-service/proto/pb"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// Tests for the booking gRPC server (P4_048-052 in spec).
//
// IMPORTANT: spec P4_048-052 references RPCs `GetBookingInfo` and
// `ValidateTicket`, but the production gRPC server in
// booking_server.go does NOT implement those RPCs (they are not in
// pb.BookingServiceServer either). The actual surface is:
//   - UpdateBookingStatus
//   - CreateTickets
//   - GetRevenueByTime / GetRevenueByShowtime / GetRevenueByBookingType
//   - GetTotalRevenue
//
// The spec rows are therefore marked Skipped with a documented reason and
// real tests are added for the methods that do exist, so the gRPC layer is
// covered. Test names retain the P4_NNN prefix where the semantics align.

// ---------------------------------------------------------------------------
// fake BookingServiceI used by these tests
// ---------------------------------------------------------------------------

type fakeBookingService struct {
	updateBookingStatusFn      func(ctx context.Context, id, status string) (string, error)
	createTicketsWithDetailsFn func(ctx context.Context, bookingId string, seatIds []string) (*services.BookingDetailsResult, int, error)
}

var _ services.BookingServiceI = (*fakeBookingService)(nil)

func (f *fakeBookingService) GetUserBookings(_ context.Context, _ string, _, _ int, _ string) ([]*types.BookingHistory, int, error) {
	return nil, 0, errors.New("not stubbed")
}
func (f *fakeBookingService) CreateBooking(_ context.Context, _ string, _ string, _ []string, _ int, _ models.BookingType) (*models.Booking, error) {
	return nil, errors.New("not stubbed")
}
func (f *fakeBookingService) GetBookingByID(_ context.Context, _ string) (*models.Booking, error) {
	return nil, errors.New("not stubbed")
}
func (f *fakeBookingService) UpdateBookingStatus(ctx context.Context, id, status string) (string, error) {
	if f.updateBookingStatusFn != nil {
		return f.updateBookingStatusFn(ctx, id, status)
	}
	return "", errors.New("not stubbed")
}
func (f *fakeBookingService) CreateTicketsForBooking(_ context.Context, _, _ string, _ []string) (int, error) {
	return 0, errors.New("not stubbed")
}
func (f *fakeBookingService) CreateTicketsWithDetails(ctx context.Context, bookingId string, seatIds []string) (*services.BookingDetailsResult, int, error) {
	if f.createTicketsWithDetailsFn != nil {
		return f.createTicketsWithDetailsFn(ctx, bookingId, seatIds)
	}
	return nil, 0, errors.New("not stubbed")
}
func (f *fakeBookingService) SearchTickets(_ context.Context, _, _ string) ([]*types.TicketWithBookingInfo, error) {
	return nil, errors.New("not stubbed")
}
func (f *fakeBookingService) MarkTicketAsUsed(_ context.Context, _ string) error {
	return errors.New("not stubbed")
}

func newMockBunDB(t *testing.T) (*bun.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	db := bun.NewDB(sqlDB, pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	return db, mock
}

// ---------------------------------------------------------------------------
// Skipped spec-cases: methods not implemented by the production server.
// ---------------------------------------------------------------------------

func TestGRPCServer_SkippedSpecCases(t *testing.T) {
	t.Run("P4_048_GetBookingInfo_Success", func(t *testing.T) {
		t.Skip("RPC GetBookingInfo is not declared on pb.BookingServiceServer; see booking.proto")
	})
	t.Run("P4_049_GetBookingInfo_NotFound", func(t *testing.T) {
		t.Skip("RPC GetBookingInfo is not declared on pb.BookingServiceServer")
	})
	t.Run("P4_050_ValidateTicket_Valid", func(t *testing.T) {
		t.Skip("RPC ValidateTicket is not declared on pb.BookingServiceServer")
	})
	t.Run("P4_051_ValidateTicket_AlreadyUsed", func(t *testing.T) {
		t.Skip("RPC ValidateTicket is not declared on pb.BookingServiceServer")
	})
	t.Run("P4_052_ValidateTicket_Expired", func(t *testing.T) {
		t.Skip("RPC ValidateTicket is not declared on pb.BookingServiceServer")
	})
}

// ---------------------------------------------------------------------------
// Real tests for the methods that DO exist on the gRPC server.
// ---------------------------------------------------------------------------

// UpdateBookingStatus — semantic equivalent of P4_048 (lookup-style success +
// not-found behaviour).
func TestGRPCServer_UpdateBookingStatus(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		fake := &fakeBookingService{
			updateBookingStatusFn: func(_ context.Context, id, status string) (string, error) {
				return "u1", nil
			},
		}
		s := &BookingServer{bookingService: fake}

		resp, err := s.UpdateBookingStatus(context.Background(), &pb.UpdateBookingStatusRequest{
			BookingId: "b1",
			Status:    "CONFIRMED",
		})
		require.NoError(t, err)
		assert.True(t, resp.Success)
		assert.Equal(t, "u1", resp.UserId)
		assert.Equal(t, "b1", resp.BookingId)
	})

	t.Run("ServiceError_propagatesAsFailure", func(t *testing.T) {
		fake := &fakeBookingService{
			updateBookingStatusFn: func(_ context.Context, _, _ string) (string, error) {
				return "", errors.New("invalid booking status: WEIRD")
			},
		}
		s := &BookingServer{bookingService: fake}

		resp, err := s.UpdateBookingStatus(context.Background(), &pb.UpdateBookingStatusRequest{
			BookingId: "b1",
			Status:    "WEIRD",
		})
		assert.Error(t, err)
		assert.False(t, resp.Success)
		assert.Equal(t, "b1", resp.BookingId)
	})
}

// CreateTickets — verifies that the seat/showtime payload returned by the
// service is mapped into pb.BookingDetails correctly.
func TestGRPCServer_CreateTickets(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		fake := &fakeBookingService{
			createTicketsWithDetailsFn: func(_ context.Context, bookingId string, seatIds []string) (*services.BookingDetailsResult, int, error) {
				return &services.BookingDetailsResult{
					BookingId: bookingId,
					Seats: []services.SeatDetail{
						{SeatRow: "A", SeatNumber: 1, SeatType: "STANDARD"},
					},
					Showtime: services.ShowtimeDetail{
						ShowtimeId: "s1",
						StartTime:  "2026-05-08 19:00",
						MovieName:  "Inception",
						RoomName:   "Hall 1",
					},
				}, len(seatIds), nil
			},
		}
		s := &BookingServer{bookingService: fake}

		resp, err := s.CreateTickets(context.Background(), &pb.CreateTicketsRequest{
			BookingId: "b1",
			SeatIds:   []string{"seat-1"},
		})
		require.NoError(t, err)
		assert.True(t, resp.Success)
		assert.Equal(t, int32(1), resp.TicketsCreated)
		require.NotNil(t, resp.BookingDetails)
		assert.Equal(t, "Inception", resp.BookingDetails.Showtime.MovieName)
		require.Len(t, resp.BookingDetails.Seats, 1)
		assert.Equal(t, "A", resp.BookingDetails.Seats[0].SeatRow)
	})

	t.Run("ServiceError", func(t *testing.T) {
		fake := &fakeBookingService{
			createTicketsWithDetailsFn: func(_ context.Context, _ string, _ []string) (*services.BookingDetailsResult, int, error) {
				return nil, 0, errors.New("booking not found")
			},
		}
		s := &BookingServer{bookingService: fake}

		resp, err := s.CreateTickets(context.Background(), &pb.CreateTicketsRequest{BookingId: "bad", SeatIds: []string{"x"}})
		assert.Error(t, err)
		assert.False(t, resp.Success)
	})
}

// Revenue RPCs — light coverage to exercise the SQL paths through bun.
func TestGRPCServer_RevenueRPCs(t *testing.T) {
	t.Run("GetTotalRevenue_Success", func(t *testing.T) {
		db, mock := newMockBunDB(t)
		mock.ExpectQuery(`SELECT.*COALESCE.*FROM bookings`).
			WillReturnRows(sqlmock.NewRows([]string{"sum"}).AddRow(1500.0))

		s := &BookingServer{db: db}
		resp, err := s.GetTotalRevenue(context.Background(), &pb.GetTotalRevenueRequest{
			StartDate: "2026-01-01",
			EndDate:   "2026-12-31",
		})
		require.NoError(t, err)
		assert.True(t, resp.Success)
		assert.Equal(t, 1500.0, resp.TotalRevenue)
	})

	t.Run("GetRevenueByTime_Success", func(t *testing.T) {
		db, mock := newMockBunDB(t)
		mock.ExpectQuery(`SELECT.*DATE_TRUNC.*FROM bookings`).
			WillReturnRows(sqlmock.NewRows([]string{"time_period", "total_revenue", "total_bookings", "avg_booking_value"}))

		s := &BookingServer{db: db}
		resp, err := s.GetRevenueByTime(context.Background(), &pb.GetRevenueByTimeRequest{
			StartDate: "2026-01-01",
			EndDate:   "2026-12-31",
			Limit:     0, // exercise the "limit<=0" default branch
		})
		require.NoError(t, err)
		assert.True(t, resp.Success)
	})
}
