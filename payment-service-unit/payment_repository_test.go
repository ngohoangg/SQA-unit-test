package repository

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"payment-service/internal/module/payment/entity"
	"payment-service/internal/pkg/db"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

const p2PaymentTestPrefix = "P2_TEST_"

func openPaymentRepositoryTestDB(t *testing.T) *bun.DB {
	t.Helper()

	testDSN := os.Getenv("PAYMENT_SERVICE_TEST_DB_DSN")
	if testDSN == "" {
		testDSN = os.Getenv("DB_DSN")
	}
	if testDSN == "" {
		// Default to the repo's Docker Compose PostgreSQL database so the DB
		// repository tests can run like normal local tests. All rows written by
		// these tests use the P2_TEST_ prefix and are cleaned up in t.Cleanup.
		testDSN = "postgres://postgres@localhost:5432/cinema_app?sslmode=disable"
	}

	testPassword := os.Getenv("PAYMENT_SERVICE_TEST_DB_PASSWORD")
	if testPassword == "" {
		testPassword = os.Getenv("DB_PASSWORD")
	}
	if testPassword == "" {
		testPassword = "postgres"
	}

	testDB, err := db.NewPostgres(&db.PostgresConfig{
		DSN:          testDSN,
		Password:     testPassword,
		MaxOpenConns: 2,
		MaxIdleConns: 2,
	})
	if err != nil {
		t.Fatalf("failed to create test DB connection: %v", err)
	}
	if err := testDB.PingContext(context.Background()); err != nil {
		_ = testDB.Close()
		t.Skipf("payment repository test DB is not available: %v", err)
	}

	t.Cleanup(func() {
		_, _ = testDB.NewDelete().
			Model((*entity.Payment)(nil)).
			Where("id LIKE ?", p2PaymentTestPrefix+"%").
			Exec(context.Background())
		_ = testDB.Close()
	})

	return testDB
}

func findExistingBookingIDForPaymentTest(t *testing.T, testDB *bun.DB) string {
	t.Helper()

	var bookingID string
	err := testDB.NewSelect().
		Table("bookings").
		Column("id").
		Limit(1).
		Scan(context.Background(), &bookingID)
	if err != nil || bookingID == "" {
		t.Skipf("no existing booking found for payment FK; run migrate seed first: %v", err)
	}

	return bookingID
}

func newRepositoryTestPayment(bookingID string) *entity.Payment {
	now := time.Now().UTC().Truncate(time.Second)
	return &entity.Payment{
		Id:            p2PaymentTestPrefix + uuid.NewString(),
		BookingId:     bookingID,
		Amount:        100000,
		PaymentDate:   now,
		PaymentMethod: entity.PaymentMethodBankTransfer,
		Status:        entity.PaymentStatusPending,
		CreatedAt:     now,
	}
}

func insertRepositoryTestPayment(t *testing.T, testDB *bun.DB, bookingID string) *entity.Payment {
	t.Helper()

	payment := newRepositoryTestPayment(bookingID)
	if _, err := testDB.NewInsert().Model(payment).Exec(context.Background()); err != nil {
		t.Fatalf("failed to insert payment fixture: %v", err)
	}

	return payment
}

func countPaymentsByID(t *testing.T, testDB *bun.DB, paymentID string) int {
	t.Helper()

	count, err := testDB.NewSelect().
		Model((*entity.Payment)(nil)).
		Where("id = ?", paymentID).
		Count(context.Background())
	if err != nil {
		t.Fatalf("failed to count payment rows: %v", err)
	}
	return count
}

func uuidNoHyphensFromBookingID(t *testing.T, bookingID string) string {
	t.Helper()

	noHyphens := strings.ReplaceAll(strings.ToUpper(bookingID), "-", "")
	if len(noHyphens) != 32 {
		t.Skipf("booking id %q is not UUID-like; cannot run UUID no-hyphens repository test", bookingID)
	}
	return noHyphens
}

// Test Case ID: P2_090
// Mục tiêu: Create insert payment row thành công.
// CheckDB: Select lại payments theo id để xác minh booking_id, amount và status.
// Rollback: Cleanup xóa row có id prefix P2_TEST_ bằng t.Cleanup sau test.
func TestPaymentRepository_Create_InsertsPaymentAndCanBeReadBack(t *testing.T) {
	testDB := openPaymentRepositoryTestDB(t)
	bookingID := findExistingBookingIDForPaymentTest(t, testDB)
	paymentRepository := NewPaymentRepository(testDB)
	payment := newRepositoryTestPayment(bookingID)

	if err := paymentRepository.Create(context.Background(), payment); err != nil {
		t.Fatalf("expected create payment to succeed, got: %v", err)
	}

	persistedPayment := new(entity.Payment)
	if err := testDB.NewSelect().Model(persistedPayment).Where("id = ?", payment.Id).Scan(context.Background()); err != nil {
		t.Fatalf("expected inserted payment to be readable from DB, got: %v", err)
	}
	if persistedPayment.BookingId != bookingID || persistedPayment.Amount != payment.Amount || persistedPayment.Status != entity.PaymentStatusPending {
		t.Fatalf("persisted payment mismatch: %+v", persistedPayment)
	}
}

// Test Case ID: P2_091
// Mục tiêu: Create với duplicate ID trả unique constraint error và DB chỉ có một row.
// CheckDB: Count theo id sau duplicate insert phải bằng 1.
// Rollback: Cleanup xóa row có id prefix P2_TEST_ bằng t.Cleanup sau test.
func TestPaymentRepository_Create_ReturnsError_WhenPaymentIDIsDuplicate(t *testing.T) {
	testDB := openPaymentRepositoryTestDB(t)
	bookingID := findExistingBookingIDForPaymentTest(t, testDB)
	paymentRepository := NewPaymentRepository(testDB)
	payment := insertRepositoryTestPayment(t, testDB, bookingID)
	duplicatePayment := *payment

	err := paymentRepository.Create(context.Background(), &duplicatePayment)

	if err == nil {
		t.Fatal("expected duplicate payment id to return error")
	}
	if count := countPaymentsByID(t, testDB, payment.Id); count != 1 {
		t.Fatalf("expected exactly one payment row after duplicate insert, got %d", count)
	}
}

// Test Case ID: P2_092
// Mục tiêu: DB connection lỗi thì Create trả err != nil.
// CheckDB: Không áp dụng vì DB connection đã đóng trước khi gọi Create.
// Rollback: Không áp dụng vì không có write thành công.
func TestPaymentRepository_Create_ReturnsError_WhenDBConnectionIsClosed(t *testing.T) {
	testDB := openPaymentRepositoryTestDB(t)
	bookingID := findExistingBookingIDForPaymentTest(t, testDB)
	paymentRepository := NewPaymentRepository(testDB)
	if err := testDB.Close(); err != nil {
		t.Fatalf("failed to close test DB: %v", err)
	}

	err := paymentRepository.Create(context.Background(), newRepositoryTestPayment(bookingID))

	if err == nil {
		t.Fatal("expected create to fail when DB connection is closed")
	}
}

// Test Case ID: P2_093
// Mục tiêu: GetById trả Payment entity đúng id khi tồn tại.
// CheckDB: Insert fixture rồi đọc lại qua repository và đối chiếu id/booking_id.
// Rollback: Cleanup xóa row có id prefix P2_TEST_ bằng t.Cleanup sau test.
func TestPaymentRepository_GetByID_ReturnsPayment_WhenPaymentExists(t *testing.T) {
	testDB := openPaymentRepositoryTestDB(t)
	bookingID := findExistingBookingIDForPaymentTest(t, testDB)
	paymentRepository := NewPaymentRepository(testDB)
	payment := insertRepositoryTestPayment(t, testDB, bookingID)

	foundPayment, err := paymentRepository.GetById(context.Background(), payment.Id)

	if err != nil {
		t.Fatalf("expected payment lookup to succeed, got: %v", err)
	}
	if foundPayment == nil || foundPayment.Id != payment.Id || foundPayment.BookingId != bookingID {
		t.Fatalf("unexpected found payment: %+v", foundPayment)
	}
}

// Test Case ID: P2_094
// Mục tiêu: GetById với id không tồn tại trả nil và ErrPaymentNotFound/ErrNotFound theo policy.
// CheckDB: Count theo id missing bằng 0 trước khi gọi repository.
// Rollback: Không áp dụng vì test không ghi DB.
func TestPaymentRepository_GetByID_ReturnsNotFound_WhenPaymentDoesNotExist(t *testing.T) {
	testDB := openPaymentRepositoryTestDB(t)
	paymentRepository := NewPaymentRepository(testDB)
	missingID := p2PaymentTestPrefix + "missing"

	if count := countPaymentsByID(t, testDB, missingID); count != 0 {
		t.Fatalf("expected missing fixture id not to exist, got count=%d", count)
	}
	foundPayment, err := paymentRepository.GetById(context.Background(), missingID)

	if err == nil || foundPayment != nil {
		t.Fatalf("expected nil payment and not found error, got payment=%+v err=%v", foundPayment, err)
	}
}

// Test Case ID: P2_095
// Mục tiêu: FindByBookingId trả Payment entity đúng bookingId khi tồn tại.
// CheckDB: Insert fixture rồi đọc lại theo booking_id.
// Rollback: Cleanup xóa row có id prefix P2_TEST_ bằng t.Cleanup sau test.
func TestPaymentRepository_FindByBookingID_ReturnsPayment_WhenPaymentExists(t *testing.T) {
	testDB := openPaymentRepositoryTestDB(t)
	bookingID := findExistingBookingIDForPaymentTest(t, testDB)
	paymentRepository := NewPaymentRepository(testDB)
	insertRepositoryTestPayment(t, testDB, bookingID)

	foundPayment, err := paymentRepository.FindByBookingId(context.Background(), bookingID)

	if err != nil {
		t.Fatalf("expected payment lookup by booking id to succeed, got: %v", err)
	}
	if foundPayment == nil || foundPayment.BookingId != bookingID {
		t.Fatalf("unexpected found payment: %+v", foundPayment)
	}
}

// Test Case ID: P2_096
// Mục tiêu: FindByBookingId với booking chưa có payment trả nil và ErrPaymentNotFound/ErrNotFound.
// CheckDB: Không insert payment cho booking id giả; repository không được trả payment sai.
// Rollback: Không áp dụng vì test không ghi DB.
func TestPaymentRepository_FindByBookingID_ReturnsNotFound_WhenPaymentDoesNotExist(t *testing.T) {
	testDB := openPaymentRepositoryTestDB(t)
	paymentRepository := NewPaymentRepository(testDB)

	foundPayment, err := paymentRepository.FindByBookingId(context.Background(), p2PaymentTestPrefix+"missing-booking")

	if err == nil || foundPayment != nil {
		t.Fatalf("expected nil payment and not found error, got payment=%+v err=%v", foundPayment, err)
	}
}

// Test Case ID: P2_097
// Mục tiêu: FindByContent trả Payment entity match payment reference/content theo contract chính thức.
// CheckDB: Insert fixture rồi đọc lại bằng content/reference là booking_id.
// Rollback: Cleanup xóa row có id prefix P2_TEST_ bằng t.Cleanup sau test.
func TestPaymentRepository_FindByContent_ReturnsPayment_WhenContentMatchesReference(t *testing.T) {
	testDB := openPaymentRepositoryTestDB(t)
	bookingID := findExistingBookingIDForPaymentTest(t, testDB)
	paymentRepository := NewPaymentRepository(testDB)
	insertRepositoryTestPayment(t, testDB, bookingID)

	foundPayment, err := paymentRepository.FindByContent(context.Background(), bookingID)

	if err != nil {
		t.Fatalf("expected payment lookup by content to succeed, got: %v", err)
	}
	if foundPayment == nil || foundPayment.BookingId != bookingID {
		t.Fatalf("unexpected found payment: %+v", foundPayment)
	}
}

// Test Case ID: P2_098
// Mục tiêu: FindByContent với content không match trả nil và ErrPaymentNotFound/ErrNotFound.
// CheckDB: Không insert payment cho reference giả; repository không được trả payment sai.
// Rollback: Không áp dụng vì test không ghi DB.
func TestPaymentRepository_FindByContent_ReturnsNotFound_WhenContentDoesNotMatch(t *testing.T) {
	testDB := openPaymentRepositoryTestDB(t)
	paymentRepository := NewPaymentRepository(testDB)

	foundPayment, err := paymentRepository.FindByContent(context.Background(), p2PaymentTestPrefix+"unknown-content")

	if err == nil || foundPayment != nil {
		t.Fatalf("expected nil payment and not found error, got payment=%+v err=%v", foundPayment, err)
	}
}

// Test Case ID: P2_099
// Mục tiêu: FindByShortCode trả Payment khi short code là payment reference hợp lệ theo SRS.
// CheckDB: Insert fixture rồi đọc lại bằng 8 ký tự cuối booking_id.
// Rollback: Cleanup xóa row có id prefix P2_TEST_ bằng t.Cleanup sau test.
func TestPaymentRepository_FindByShortCode_ReturnsPayment_WhenShortCodeMatches(t *testing.T) {
	testDB := openPaymentRepositoryTestDB(t)
	bookingID := findExistingBookingIDForPaymentTest(t, testDB)
	paymentRepository := NewPaymentRepository(testDB)
	insertRepositoryTestPayment(t, testDB, bookingID)
	shortCode := strings.ToUpper(bookingID[len(bookingID)-8:])

	foundPayment, err := paymentRepository.FindByShortCode(context.Background(), shortCode)

	if err != nil {
		t.Fatalf("expected payment lookup by short code to succeed, got: %v", err)
	}
	if foundPayment == nil || foundPayment.BookingId != bookingID {
		t.Fatalf("unexpected found payment: %+v", foundPayment)
	}
}

// Test Case ID: P2_100
// Mục tiêu: FindByShortCode với short code lạ trả nil và ErrPaymentNotFound/ErrNotFound.
// CheckDB: Không insert payment cho short code giả; repository không được trả payment sai.
// Rollback: Không áp dụng vì test không ghi DB.
func TestPaymentRepository_FindByShortCode_ReturnsNotFound_WhenShortCodeDoesNotMatch(t *testing.T) {
	testDB := openPaymentRepositoryTestDB(t)
	paymentRepository := NewPaymentRepository(testDB)

	foundPayment, err := paymentRepository.FindByShortCode(context.Background(), "BADCODE1")

	if err == nil || foundPayment != nil {
		t.Fatalf("expected nil payment and not found error, got payment=%+v err=%v", foundPayment, err)
	}
}

// Test Case ID: P2_101
// Mục tiêu: FindByUUIDNoHyphens trả Payment khi UUID booking bỏ dấu gạch nối match.
// CheckDB: Insert fixture rồi đọc lại bằng UUID 32 ký tự không gạch nối.
// Rollback: Cleanup xóa row có id prefix P2_TEST_ bằng t.Cleanup sau test.
func TestPaymentRepository_FindByUUIDNoHyphens_ReturnsPayment_WhenUUIDMatches(t *testing.T) {
	testDB := openPaymentRepositoryTestDB(t)
	bookingID := findExistingBookingIDForPaymentTest(t, testDB)
	uuidNoHyphens := uuidNoHyphensFromBookingID(t, bookingID)
	paymentRepository := NewPaymentRepository(testDB)
	insertRepositoryTestPayment(t, testDB, bookingID)

	foundPayment, err := paymentRepository.FindByUUIDNoHyphens(context.Background(), uuidNoHyphens)

	if err != nil {
		t.Fatalf("expected payment lookup by UUID no hyphens to succeed, got: %v", err)
	}
	if foundPayment == nil || foundPayment.BookingId != bookingID {
		t.Fatalf("unexpected found payment: %+v", foundPayment)
	}
}

// Test Case ID: P2_102
// Mục tiêu: FindByUUIDNoHyphens với UUID không match trả nil và ErrPaymentNotFound/ErrNotFound.
// CheckDB: Không insert payment cho UUID giả; repository không được trả payment sai.
// Rollback: Không áp dụng vì test không ghi DB.
func TestPaymentRepository_FindByUUIDNoHyphens_ReturnsNotFound_WhenUUIDDoesNotMatch(t *testing.T) {
	testDB := openPaymentRepositoryTestDB(t)
	paymentRepository := NewPaymentRepository(testDB)

	foundPayment, err := paymentRepository.FindByUUIDNoHyphens(context.Background(), "ABCDEF1234567890ABCDEF1234567890")

	if err == nil || foundPayment != nil {
		t.Fatalf("expected nil payment and not found error, got payment=%+v err=%v", foundPayment, err)
	}
}

// Test Case ID: P2_103
// Mục tiêu: UpdatePaymentFields update đúng các field được phép.
// CheckDB: Select lại payment sau update để xác minh status và transaction_id đã đổi.
// Rollback: Cleanup xóa row có id prefix P2_TEST_ bằng t.Cleanup sau test.
func TestPaymentRepository_UpdatePaymentFields_UpdatesSelectedFields_WhenFieldsAreValid(t *testing.T) {
	testDB := openPaymentRepositoryTestDB(t)
	bookingID := findExistingBookingIDForPaymentTest(t, testDB)
	paymentRepository := NewPaymentRepository(testDB)
	payment := insertRepositoryTestPayment(t, testDB, bookingID)
	transactionID := "P2_TX_103"

	err := paymentRepository.UpdatePaymentFields(context.Background(), testDB, payment.Id, map[string]interface{}{
		"status":         entity.PaymentStatusCompleted,
		"transaction_id": transactionID,
	})

	if err != nil {
		t.Fatalf("expected update to succeed, got: %v", err)
	}
	updatedPayment, err := paymentRepository.GetById(context.Background(), payment.Id)
	if err != nil {
		t.Fatalf("expected updated payment to be readable, got: %v", err)
	}
	if updatedPayment.Status != entity.PaymentStatusCompleted || updatedPayment.TransactionId == nil || *updatedPayment.TransactionId != transactionID {
		t.Fatalf("payment fields were not updated correctly: %+v", updatedPayment)
	}
}

// Test Case ID: P2_104
// Mục tiêu: UpdatePaymentFields với map rỗng là no-op an toàn, không sinh SQL invalid và DB không đổi.
// CheckDB: Select lại payment sau call để xác minh status giữ nguyên.
// Rollback: Cleanup xóa row có id prefix P2_TEST_ bằng t.Cleanup sau test.
func TestPaymentRepository_UpdatePaymentFields_DoesNothing_WhenFieldsAreEmpty(t *testing.T) {
	testDB := openPaymentRepositoryTestDB(t)
	bookingID := findExistingBookingIDForPaymentTest(t, testDB)
	paymentRepository := NewPaymentRepository(testDB)
	payment := insertRepositoryTestPayment(t, testDB, bookingID)

	defer func() {
		if recovered := recover(); recovered != nil {
			t.Fatalf("expected empty field update to be a safe no-op, got panic: %v", recovered)
		}
	}()

	err := paymentRepository.UpdatePaymentFields(context.Background(), testDB, payment.Id, map[string]interface{}{})

	if err != nil {
		t.Fatalf("expected empty field update to be no-op, got: %v", err)
	}
	unchangedPayment, err := paymentRepository.GetById(context.Background(), payment.Id)
	if err != nil {
		t.Fatalf("expected payment to remain readable, got: %v", err)
	}
	if unchangedPayment.Status != entity.PaymentStatusPending {
		t.Fatalf("expected payment status to remain pending, got %s", unchangedPayment.Status)
	}
}

// Test Case ID: P2_105
// Mục tiêu: UpdatePaymentFields với id không tồn tại trả ErrPaymentNotFound hoặc báo rows affected = 0 theo policy.
// CheckDB: Count theo id missing bằng 0 trước update và sau update vẫn bằng 0.
// Rollback: Không áp dụng vì test không ghi DB.
func TestPaymentRepository_UpdatePaymentFields_ReturnsNotFound_WhenPaymentDoesNotExist(t *testing.T) {
	testDB := openPaymentRepositoryTestDB(t)
	paymentRepository := NewPaymentRepository(testDB)
	missingID := p2PaymentTestPrefix + "missing-update"

	if count := countPaymentsByID(t, testDB, missingID); count != 0 {
		t.Fatalf("expected missing update id not to exist, got count=%d", count)
	}
	err := paymentRepository.UpdatePaymentFields(context.Background(), testDB, missingID, map[string]interface{}{
		"status": entity.PaymentStatusCompleted,
	})

	if err == nil {
		t.Fatal("expected not found error or rows affected error for missing payment update")
	}
	if count := countPaymentsByID(t, testDB, missingID); count != 0 {
		t.Fatalf("expected missing id to remain absent after update, got count=%d", count)
	}
}

// Test Case ID: P2_106
// Mục tiêu: Update trong transaction có thể rollback và dữ liệu quay về trạng thái trước test.
// CheckDB: Select trong transaction thấy status COMPLETED, sau Rollback select ngoài transaction thấy status PENDING.
// Rollback: Gọi tx.Rollback và cleanup row có id prefix P2_TEST_ bằng t.Cleanup.
func TestPaymentRepository_UpdatePaymentFields_RollsBackChange_WhenTransactionRollsBack(t *testing.T) {
	testDB := openPaymentRepositoryTestDB(t)
	bookingID := findExistingBookingIDForPaymentTest(t, testDB)
	paymentRepository := NewPaymentRepository(testDB)
	payment := insertRepositoryTestPayment(t, testDB, bookingID)
	ctx := context.Background()
	tx, err := testDB.BeginTx(ctx, &sql.TxOptions{})
	if err != nil {
		t.Fatalf("failed to begin transaction: %v", err)
	}

	if err := paymentRepository.UpdatePaymentFields(ctx, tx, payment.Id, map[string]interface{}{
		"status": entity.PaymentStatusCompleted,
	}); err != nil {
		_ = tx.Rollback()
		t.Fatalf("expected transactional update to succeed, got: %v", err)
	}
	paymentInsideTx := new(entity.Payment)
	if err := tx.NewSelect().Model(paymentInsideTx).Where("id = ?", payment.Id).Scan(ctx); err != nil {
		_ = tx.Rollback()
		t.Fatalf("expected payment to be readable inside transaction, got: %v", err)
	}
	if paymentInsideTx.Status != entity.PaymentStatusCompleted {
		_ = tx.Rollback()
		t.Fatalf("expected completed status inside transaction, got %s", paymentInsideTx.Status)
	}
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		t.Fatalf("failed to rollback transaction: %v", err)
	}

	paymentAfterRollback, err := paymentRepository.GetById(ctx, payment.Id)
	if err != nil {
		t.Fatalf("expected payment to be readable after rollback, got: %v", err)
	}
	if paymentAfterRollback.Status != entity.PaymentStatusPending {
		t.Fatalf("expected rollback to restore pending status, got %s", paymentAfterRollback.Status)
	}
}
