package services

import (
	"context"
	"errors"
	"testing"

	"booking-service/internal/grpc"
	"booking-service/proto/pb"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// Test helpers shared by service tests. Build a *BookingService with all
// dependencies stubbed via miniredis / sqlmock / hand-rolled fakes.

// newMockBunDB returns a *bun.DB backed by sqlmock.
func newMockBunDB(t *testing.T) (*bun.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	db := bun.NewDB(sqlDB, pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	return db, mock
}

// newMiniRedisClient returns a redis.UniversalClient connected to a fresh
// in-memory miniredis server.
func newMiniRedisClient(t *testing.T) (redis.UniversalClient, *miniredis.Miniredis) {
	t.Helper()
	mr, err := miniredis.Run()
	require.NoError(t, err)
	t.Cleanup(mr.Close)
	rc := redis.NewUniversalClient(&redis.UniversalOptions{Addrs: []string{mr.Addr()}})
	t.Cleanup(func() { _ = rc.Close() })
	return rc, mr
}

// fakeMovieClient is a hand-rolled implementation of grpc.MovieClientI used
// by service tests. Each field controls one method's return.
type fakeMovieClient struct {
	getShowtimeFn       func(ctx context.Context, id string) (*pb.ShowtimeData, error)
	getShowtimesFn      func(ctx context.Context, ids []string) ([]*pb.ShowtimeData, error)
	getSeatsWithPriceFn func(ctx context.Context, showtimeId string, seatIds []string) (*pb.GetSeatsWithPriceResponse, error)
	getSeatDetailsFn    func(ctx context.Context, seatIds []string) ([]*pb.SeatDetailData, error)
}

var _ grpc.MovieClientI = (*fakeMovieClient)(nil)

func (f *fakeMovieClient) GetShowtime(ctx context.Context, id string) (*pb.ShowtimeData, error) {
	if f.getShowtimeFn != nil {
		return f.getShowtimeFn(ctx, id)
	}
	return nil, errors.New("GetShowtime not stubbed")
}

func (f *fakeMovieClient) GetShowtimes(ctx context.Context, ids []string) ([]*pb.ShowtimeData, error) {
	if f.getShowtimesFn != nil {
		return f.getShowtimesFn(ctx, ids)
	}
	// Permissive default: empty list — handlers tolerate missing showtimes.
	return []*pb.ShowtimeData{}, nil
}

func (f *fakeMovieClient) GetSeatsWithPrice(ctx context.Context, showtimeId string, seatIds []string) (*pb.GetSeatsWithPriceResponse, error) {
	if f.getSeatsWithPriceFn != nil {
		return f.getSeatsWithPriceFn(ctx, showtimeId, seatIds)
	}
	return nil, errors.New("GetSeatsWithPrice not stubbed")
}

func (f *fakeMovieClient) GetSeatDetails(ctx context.Context, seatIds []string) ([]*pb.SeatDetailData, error) {
	if f.getSeatDetailsFn != nil {
		return f.getSeatDetailsFn(ctx, seatIds)
	}
	return []*pb.SeatDetailData{}, nil
}

// fakeOutboxClient implements grpc.OutboxClientI.
type fakeOutboxClient struct {
	createFn func(ctx context.Context, eventType string, eventData interface{}) error
	calls    []struct {
		EventType string
		EventData interface{}
	}
}

var _ grpc.OutboxClientI = (*fakeOutboxClient)(nil)

func (f *fakeOutboxClient) CreateOutboxEvent(ctx context.Context, eventType string, eventData interface{}) error {
	f.calls = append(f.calls, struct {
		EventType string
		EventData interface{}
	}{eventType, eventData})
	if f.createFn != nil {
		return f.createFn(ctx, eventType, eventData)
	}
	return nil
}
