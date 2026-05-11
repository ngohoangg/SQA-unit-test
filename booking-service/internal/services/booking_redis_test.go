package services

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Tests covering BookingService methods that interact ONLY with Redis (no
// DB / no gRPC). Maps to P4_012-013 (Redis-fail paths of
// checkSeatAvailability) and P4_020-024 (acquire/releaseDistributedSeatLocks).

// startMiniRedis spins up an in-memory redis-compatible server and returns a
// connected redis client + a teardown.
func startMiniRedis(t *testing.T) (redis.UniversalClient, *miniredis.Miniredis) {
	t.Helper()
	mr, err := miniredis.Run()
	require.NoError(t, err)
	t.Cleanup(mr.Close)

	rc := redis.NewUniversalClient(&redis.UniversalOptions{
		Addrs: []string{mr.Addr()},
	})
	t.Cleanup(func() { _ = rc.Close() })
	return rc, mr
}

func TestBookingService_acquireDistributedSeatLocks(t *testing.T) {
	ctx := context.Background()
	const showtimeId = "show-1"
	const userId = "user-1"
	seats := []string{"seat-1", "seat-2", "seat-3"}

	// P4_020: Success — all seats are free; all locks are acquired.
	t.Run("P4_020_Success", func(t *testing.T) {
		rc, _ := startMiniRedis(t)
		s := &BookingService{redisClient: rc}

		keys, err := s.acquireDistributedSeatLocks(ctx, showtimeId, seats, userId, 5*time.Minute)
		require.NoError(t, err)
		assert.Len(t, keys, 3)
		for _, seatId := range seats {
			expectedKey := fmt.Sprintf("seat:concurrent_lock:%s:%s", showtimeId, seatId)
			val, err := rc.Get(ctx, expectedKey).Result()
			assert.NoError(t, err)
			assert.Equal(t, userId, val)
		}
	})

	// P4_021: PartialFail — first seat is free but second is locked; the
	// already-acquired first lock must be rolled back.
	t.Run("P4_021_PartialFail_rollback", func(t *testing.T) {
		rc, _ := startMiniRedis(t)
		s := &BookingService{redisClient: rc}

		// Pre-lock seat-2 by a different user.
		preKey := fmt.Sprintf("seat:concurrent_lock:%s:%s", showtimeId, "seat-2")
		require.NoError(t, rc.Set(ctx, preKey, "other-user", 0).Err())

		keys, err := s.acquireDistributedSeatLocks(ctx, showtimeId, seats, userId, 5*time.Minute)
		require.Error(t, err)
		assert.Nil(t, keys)
		assert.True(t, errors.Is(err, ErrSeatAlreadyLocked), "must wrap ErrSeatAlreadyLocked")

		// Seat-1 lock that was acquired must have been rolled back, and
		// seat-3 must never have been touched.
		seat1Key := fmt.Sprintf("seat:concurrent_lock:%s:%s", showtimeId, "seat-1")
		_, err = rc.Get(ctx, seat1Key).Result()
		assert.ErrorIs(t, err, redis.Nil, "seat-1 lock should be rolled back")

		seat3Key := fmt.Sprintf("seat:concurrent_lock:%s:%s", showtimeId, "seat-3")
		_, err = rc.Get(ctx, seat3Key).Result()
		assert.ErrorIs(t, err, redis.Nil, "seat-3 lock should not be acquired")
	})

	// P4_022: AllFail — every seat is already locked by someone else; we
	// must not acquire any lock.
	t.Run("P4_022_AllFail", func(t *testing.T) {
		rc, _ := startMiniRedis(t)
		s := &BookingService{redisClient: rc}

		for _, seatId := range seats {
			k := fmt.Sprintf("seat:concurrent_lock:%s:%s", showtimeId, seatId)
			require.NoError(t, rc.Set(ctx, k, "other-user", 0).Err())
		}

		keys, err := s.acquireDistributedSeatLocks(ctx, showtimeId, seats, userId, 5*time.Minute)
		require.Error(t, err)
		assert.Nil(t, keys)

		// Pre-existing locks must remain owned by other-user.
		for _, seatId := range seats {
			k := fmt.Sprintf("seat:concurrent_lock:%s:%s", showtimeId, seatId)
			val, _ := rc.Get(ctx, k).Result()
			assert.Equal(t, "other-user", val, "pre-existing lock must not be overwritten")
		}
	})
}

func TestBookingService_releaseDistributedSeatLocks(t *testing.T) {
	ctx := context.Background()

	// P4_023: Success — given a list of keys, all are deleted.
	t.Run("P4_023_Success", func(t *testing.T) {
		rc, _ := startMiniRedis(t)
		s := &BookingService{redisClient: rc}

		keys := []string{"k1", "k2", "k3"}
		for _, k := range keys {
			require.NoError(t, rc.Set(ctx, k, "v", 0).Err())
		}

		s.releaseDistributedSeatLocks(ctx, keys)

		for _, k := range keys {
			_, err := rc.Get(ctx, k).Result()
			assert.ErrorIs(t, err, redis.Nil, "key %s should be deleted", k)
		}
	})

	// P4_024: EmptyKeys — no-op, no error.
	t.Run("P4_024_EmptyKeys", func(t *testing.T) {
		rc, _ := startMiniRedis(t)
		s := &BookingService{redisClient: rc}
		assert.NotPanics(t, func() {
			s.releaseDistributedSeatLocks(ctx, nil)
			s.releaseDistributedSeatLocks(ctx, []string{})
		})
	})
}

// checkSeatAvailability has 4 cases in spec; only the two Redis-fail paths
// (P4_012, P4_013) are testable without a database. The "AllAvailable" and
// "LockedBySelf" cases fall through to a DB call and are covered in the
// service tests that mock the DB.
func TestBookingService_checkSeatAvailability_redisPaths(t *testing.T) {
	ctx := context.Background()
	const showtimeId = "show-x"
	const userId = "user-1"
	seats := []string{"seat-1"}

	// P4_013: LockedByOther — concurrent_lock owned by a different user.
	t.Run("P4_013_LockedByOther", func(t *testing.T) {
		rc, _ := startMiniRedis(t)
		s := &BookingService{redisClient: rc}

		k := fmt.Sprintf("seat:concurrent_lock:%s:%s", showtimeId, "seat-1")
		require.NoError(t, rc.Set(ctx, k, "other-user", 0).Err())

		err := s.checkSeatAvailability(ctx, showtimeId, seats, userId)
		assert.ErrorIs(t, err, ErrSeatAlreadyLocked)
	})

	// P4_012: SomeBooked — finalised seat_lock present, returns AlreadyBooked.
	t.Run("P4_012_SomeBooked_via_seat_lock", func(t *testing.T) {
		rc, _ := startMiniRedis(t)
		s := &BookingService{redisClient: rc}

		// No concurrent_lock — falls through to seat_lock check.
		k := fmt.Sprintf("seat_lock:%s:%s", showtimeId, "seat-1")
		require.NoError(t, rc.Set(ctx, k, "1", 0).Err())

		err := s.checkSeatAvailability(ctx, showtimeId, seats, userId)
		assert.ErrorIs(t, err, ErrSeatAlreadyBooked)
	})
}
