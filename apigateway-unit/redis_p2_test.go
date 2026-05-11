package limiter

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/go-redis/redis_rate/v10"
	"github.com/redis/go-redis/v9"
)

func newTestRedisClientForP2(t *testing.T) *redis.Client {
	t.Helper()

	redisClient := redis.NewClient(&redis.Options{
		Addr: "localhost:6379",
		DB:   15,
	})

	if err := redisClient.Ping(context.Background()).Err(); err != nil {
		_ = redisClient.Close()
		t.Skipf("Redis is not available, skipping Redis limiter tests: %v", err)
	}

	t.Cleanup(func() {
		_ = redisClient.Del(context.Background(), "P2_TEST_REDIS_LIMITER").Err()
		_ = redisClient.Del(context.Background(), "P2_TEST_REDIS_LIMITER_EXCEEDED").Err()
		_ = redisClient.Close()
	})

	return redisClient
}

// Test Case ID: P2_027
// Mục tiêu: NewRedisLimiter khởi tạo limiter thành công từ Redis client.
// CheckDB: Không áp dụng DB SQL; CheckRedis bằng Ping Redis test DB trước khi tạo limiter.
// Rollback: Xóa key prefix P2_TEST trong Redis DB 15 sau test.
func TestNewRedisLimiter_ReturnsLimiter_WhenRedisClientIsValid(t *testing.T) {
	redisClient := newTestRedisClientForP2(t)

	redisLimiter, err := NewRedisLimiter(redisClient)
	if err != nil {
		t.Fatalf("expected Redis limiter to be created, got: %v", err)
	}
	if redisLimiter == nil {
		t.Fatal("expected Redis limiter, got nil")
	}
}

// Test Case ID: P2_028
// Mục tiêu: Allow trả Allowed=true/không lỗi khi request còn trong giới hạn.
// CheckDB: Không áp dụng DB SQL; CheckRedis xác minh limiter tạo state cho key test.
// Rollback: Xóa key test khỏi Redis DB 15 bằng t.Cleanup.
func TestRedisLimiter_Allow_ReturnsResult_WhenRequestIsWithinLimit(t *testing.T) {
	redisClient := newTestRedisClientForP2(t)
	redisLimiter, err := NewRedisLimiter(redisClient)
	if err != nil {
		t.Fatalf("failed to create Redis limiter: %v", err)
	}

	result, err := redisLimiter.Allow(context.Background(), "P2_TEST_REDIS_LIMITER", Limit{
		Rate:   10,
		Burst:  10,
		Period: time.Minute,
	})

	if err != nil {
		t.Fatalf("expected request within limit to pass, got: %v", err)
	}
	if result == nil || result.Allowed <= 0 || result.Remaining < 0 {
		t.Fatalf("expected non-empty limiter result, got %+v", result)
	}
	if ttl := redisClient.TTL(context.Background(), "P2_TEST_REDIS_LIMITER").Val(); ttl == 0 {
		t.Fatal("expected Redis limiter key to have TTL/state after Allow")
	}
}

// Test Case ID: P2_029
// Mục tiêu: Allow trả ErrRateLimited và Remaining=0 khi request vượt giới hạn.
// CheckDB: Không áp dụng DB SQL; CheckRedis xác minh key test bị đếm đến ngưỡng.
// Rollback: Xóa key test khỏi Redis DB 15 bằng t.Cleanup.
func TestRedisLimiter_Allow_ReturnsRateLimited_WhenRequestExceedsLimit(t *testing.T) {
	redisClient := newTestRedisClientForP2(t)
	redisLimiter, err := NewRedisLimiter(redisClient)
	if err != nil {
		t.Fatalf("failed to create Redis limiter: %v", err)
	}
	limit := Limit{Rate: 2, Burst: 2, Period: time.Minute}

	for i := 0; i < 2; i++ {
		if _, err := redisLimiter.Allow(context.Background(), "P2_TEST_REDIS_LIMITER_EXCEEDED", limit); err != nil {
			t.Fatalf("expected warm-up request %d to pass, got: %v", i+1, err)
		}
	}
	result, err := redisLimiter.Allow(context.Background(), "P2_TEST_REDIS_LIMITER_EXCEEDED", limit)

	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited, got result=%+v err=%v", result, err)
	}
	if result == nil || result.Remaining != 0 {
		t.Fatalf("expected remaining=0 when rate limited, got %+v", result)
	}
}

// Test Case ID: P2_030
// Mục tiêu: Skip set flag để Allow bỏ qua limiter và không tăng counter.
// CheckDB: Không áp dụng DB SQL; CheckRedis không tạo counter mới cho skipped request.
// Rollback: Xóa key test khỏi Redis DB 15 bằng t.Cleanup.
func TestRedisLimiter_Skip_BypassesRedisCounter_WhenContextHasSkipFlag(t *testing.T) {
	redisClient := newTestRedisClientForP2(t)
	redisLimiter, err := NewRedisLimiter(redisClient)
	if err != nil {
		t.Fatalf("failed to create Redis limiter: %v", err)
	}
	skippedContext := Skip(context.Background())

	result, err := redisLimiter.Allow(skippedContext, "P2_TEST_REDIS_LIMITER", Limit{
		Rate:   1,
		Burst:  1,
		Period: time.Minute,
	})

	if err != nil {
		t.Fatalf("expected skipped limiter call to return no error, got: %v", err)
	}
	if result != nil {
		t.Fatalf("expected nil result for skipped limiter call, got %+v", result)
	}
	if exists := redisClient.Exists(context.Background(), "P2_TEST_REDIS_LIMITER").Val(); exists != 0 {
		t.Fatalf("expected skipped request not to create Redis state, exists=%d", exists)
	}
}

// Test Case ID: P2_031
// Mục tiêu: toRedisLimit chuyển Limit domain sang redis_rate.Limit đúng Rate/Burst/Period.
// CheckDB: Không áp dụng vì test chỉ kiểm tra conversion in-memory.
// Rollback: Không áp dụng vì test không ghi DB.
func TestToRedisLimit_MapsDomainLimit_WhenConvertingToRedisRateLimit(t *testing.T) {
	domainLimit := Limit{Rate: 10, Burst: 20, Period: time.Minute}

	redisLimit := toRedisLimit(domainLimit)

	if redisLimit.Rate != domainLimit.Rate || redisLimit.Burst != domainLimit.Burst || redisLimit.Period != domainLimit.Period {
		t.Fatalf("expected redis limit to match domain limit, got %+v", redisLimit)
	}
}

// Test Case ID: P2_032
// Mục tiêu: fromRedisResult chuyển redis_rate.Result sang Result domain đúng toàn bộ field.
// CheckDB: Không áp dụng vì test chỉ kiểm tra conversion in-memory.
// Rollback: Không áp dụng vì test không ghi DB.
func TestFromRedisResult_MapsRedisResult_WhenConvertingToDomainResult(t *testing.T) {
	redisResult := &redis_rate.Result{
		Limit:      redis_rate.Limit{Rate: 10, Burst: 20, Period: time.Minute},
		Allowed:    1,
		Remaining:  9,
		RetryAfter: -1,
		ResetAfter: time.Minute,
	}

	domainResult := fromRedisResult(redisResult)

	if domainResult.Allowed != redisResult.Allowed ||
		domainResult.Remaining != redisResult.Remaining ||
		domainResult.RetryAfter != redisResult.RetryAfter ||
		domainResult.ResetAfter != redisResult.ResetAfter ||
		domainResult.Limit.Rate != redisResult.Limit.Rate ||
		domainResult.Limit.Burst != redisResult.Limit.Burst ||
		domainResult.Limit.Period != redisResult.Limit.Period {
		t.Fatalf("expected domain result to match redis result, got %+v", domainResult)
	}
}
