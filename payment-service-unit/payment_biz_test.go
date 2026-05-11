package business

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"payment-service/internal/module/payment/entity"
	grpcRepo "payment-service/internal/module/payment/repository/grpc"
	"payment-service/proto/pb"

	"github.com/uptrace/bun"
	googlegrpc "google.golang.org/grpc"
)

type fakePaymentRepository struct {
	paymentByID        map[string]*entity.Payment
	paymentByBookingID map[string]*entity.Payment
	paymentByUUID      map[string]*entity.Payment
	findBookingError   error
	getByIDError       error
	createError        error
	updateError        error

	createCalled  bool
	updateCalled  bool
	created       *entity.Payment
	updatedID     string
	updatedFields map[string]interface{}
}

func newFakePaymentRepository() *fakePaymentRepository {
	return &fakePaymentRepository{
		paymentByID:        map[string]*entity.Payment{},
		paymentByBookingID: map[string]*entity.Payment{},
		paymentByUUID:      map[string]*entity.Payment{},
	}
}

func (f *fakePaymentRepository) FindByContent(context.Context, string) (*entity.Payment, error) {
	return nil, errors.New("payment not found")
}

func (f *fakePaymentRepository) FindByBookingId(_ context.Context, bookingID string) (*entity.Payment, error) {
	if f.findBookingError != nil {
		return nil, f.findBookingError
	}
	if payment := f.paymentByBookingID[bookingID]; payment != nil {
		return payment, nil
	}
	return nil, errors.New("payment not found")
}

func (f *fakePaymentRepository) FindByShortCode(context.Context, string) (*entity.Payment, error) {
	return nil, errors.New("payment not found")
}

func (f *fakePaymentRepository) FindByUUIDNoHyphens(_ context.Context, uuidNoHyphens string) (*entity.Payment, error) {
	if payment := f.paymentByUUID[strings.ToUpper(uuidNoHyphens)]; payment != nil {
		return payment, nil
	}
	return nil, errors.New("payment not found")
}

func (f *fakePaymentRepository) UpdatePaymentFields(_ context.Context, _ bun.IDB, id string, fields map[string]interface{}) error {
	f.updateCalled = true
	f.updatedID = id
	f.updatedFields = fields
	return f.updateError
}

func (f *fakePaymentRepository) Create(_ context.Context, payment *entity.Payment) error {
	f.createCalled = true
	f.created = payment
	return f.createError
}

func (f *fakePaymentRepository) GetById(_ context.Context, id string) (*entity.Payment, error) {
	if f.getByIDError != nil {
		return nil, f.getByIDError
	}
	if payment := f.paymentByID[id]; payment != nil {
		return payment, nil
	}
	return nil, errors.New("payment not found")
}

type fakeBlockchainVerifier struct {
	err error
}

func (f fakeBlockchainVerifier) VerifyTransaction(context.Context, string, string, string, string) error {
	return f.err
}

func newPaymentBizForUnitTest(repository *fakePaymentRepository) *paymentBiz {
	return &paymentBiz{
		repo:              repository,
		blockchainService: fakeBlockchainVerifier{},
	}
}

type fakeBusinessOutboxServer struct {
	pb.UnimplementedOutboxServiceServer

	createFunc func(context.Context, *pb.CreateOutboxEventRequest) (*pb.CreateOutboxEventResponse, error)
}

func (f fakeBusinessOutboxServer) CreateOutboxEvent(ctx context.Context, req *pb.CreateOutboxEventRequest) (*pb.CreateOutboxEventResponse, error) {
	return f.createFunc(ctx, req)
}

func startBusinessOutboxServer(t *testing.T, createFunc func(context.Context, *pb.CreateOutboxEventRequest) (*pb.CreateOutboxEventResponse, error)) *grpcRepo.OutboxClient {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen for fake outbox server: %v", err)
	}
	grpcServer := googlegrpc.NewServer()
	pb.RegisterOutboxServiceServer(grpcServer, fakeBusinessOutboxServer{createFunc: createFunc})

	go func() {
		_ = grpcServer.Serve(listener)
	}()

	t.Cleanup(func() {
		grpcServer.Stop()
		_ = listener.Close()
	})
	t.Setenv("WORKER_SERVICE_GRPC_URL", listener.Addr().String())

	outboxClient, err := grpcRepo.NewOutboxClient()
	if err != nil {
		t.Fatalf("failed to create outbox client for business test: %v", err)
	}
	t.Cleanup(func() {
		_ = outboxClient.Close()
	})

	return outboxClient
}

func newPaymentEntityForBusinessTest(id string, bookingID string, status entity.PaymentStatus) *entity.Payment {
	return &entity.Payment{
		Id:          id,
		BookingId:   bookingID,
		Amount:      100000,
		PaymentDate: time.Now(),
		Status:      status,
		CreatedAt:   time.Now(),
	}
}

// Test Case ID: P2_047
// Mục tiêu: SePay webhook match UUID trong content thì update payment COMPLETED và tạo outbox PAYMENT_COMPLETED đúng một lần.
// CheckDB: Không áp dụng vì business layer dùng fake repository; xác minh updateFields và outbox payload thay cho DB thật.
// Rollback: Không áp dụng vì test không ghi DB thật.
func TestPaymentBiz_ProcessSePayWebhook_UpdatesPaymentAndCreatesOutbox_WhenContentUUIDMatches(t *testing.T) {
	fakeRepo := newFakePaymentRepository()
	existingPayment := newPaymentEntityForBusinessTest("payment-p2-047", "abcdef12-3456-7890-abcd-ef1234567890", entity.PaymentStatusPending)
	fakeRepo.paymentByUUID["ABCDEF1234567890ABCDEF1234567890"] = existingPayment
	outboxCallCount := 0
	outboxClient := startBusinessOutboxServer(t, func(_ context.Context, req *pb.CreateOutboxEventRequest) (*pb.CreateOutboxEventResponse, error) {
		outboxCallCount++
		if req.EventType != string(entity.EventTypePaymentCompleted) || !strings.Contains(req.Payload, "payment-p2-047") {
			t.Fatalf("unexpected outbox request: %+v", req)
		}
		return &pb.CreateOutboxEventResponse{Success: true, Message: "ok", EventId: 47}, nil
	})
	paymentBizUnderTest := newPaymentBizForUnitTest(fakeRepo)
	paymentBizUnderTest.outboxClient = outboxClient
	webhook := &entity.SePayWebhook{
		Id:             47,
		Content:        "QHABCDEF1234567890ABCDEF1234567890",
		TransferAmount: existingPayment.Amount,
	}

	err := paymentBizUnderTest.ProcessSePayWebhook(context.Background(), webhook)

	if err != nil {
		t.Fatalf("expected webhook processing to succeed, got: %v", err)
	}
	if !fakeRepo.updateCalled || fakeRepo.updatedFields["status"] != entity.PaymentStatusCompleted {
		t.Fatalf("expected payment to be updated to completed, fields=%+v", fakeRepo.updatedFields)
	}
	if outboxCallCount != 1 {
		t.Fatalf("expected exactly one outbox event, got %d", outboxCallCount)
	}
}

// Test Case ID: P2_048
// Mục tiêu: SePay webhook match UUID trong description thì update đúng payment và tạo outbox PAYMENT_COMPLETED.
// CheckDB: Không áp dụng vì business layer dùng fake repository; xác minh updateFields và outbox payload thay cho DB thật.
// Rollback: Không áp dụng vì test không ghi DB thật.
func TestPaymentBiz_ProcessSePayWebhook_UpdatesPaymentAndCreatesOutbox_WhenDescriptionUUIDMatches(t *testing.T) {
	fakeRepo := newFakePaymentRepository()
	existingPayment := newPaymentEntityForBusinessTest("payment-p2-048", "abcdef12-3456-7890-abcd-ef1234567890", entity.PaymentStatusPending)
	fakeRepo.paymentByUUID["ABCDEF1234567890ABCDEF1234567890"] = existingPayment
	outboxCallCount := 0
	outboxClient := startBusinessOutboxServer(t, func(context.Context, *pb.CreateOutboxEventRequest) (*pb.CreateOutboxEventResponse, error) {
		outboxCallCount++
		return &pb.CreateOutboxEventResponse{Success: true, Message: "ok", EventId: 48}, nil
	})
	paymentBizUnderTest := newPaymentBizForUnitTest(fakeRepo)
	paymentBizUnderTest.outboxClient = outboxClient
	webhook := &entity.SePayWebhook{
		Id:             48,
		Content:        "no uuid here",
		Description:    "booking ABCDEF1234567890ABCDEF1234567890 paid",
		TransferAmount: existingPayment.Amount,
	}

	err := paymentBizUnderTest.ProcessSePayWebhook(context.Background(), webhook)

	if err != nil {
		t.Fatalf("expected webhook processing to succeed, got: %v", err)
	}
	if !fakeRepo.updateCalled || fakeRepo.updatedID != existingPayment.Id {
		t.Fatalf("expected payment %q to be updated, got id=%q fields=%+v", existingPayment.Id, fakeRepo.updatedID, fakeRepo.updatedFields)
	}
	if outboxCallCount != 1 {
		t.Fatalf("expected exactly one outbox event, got %d", outboxCallCount)
	}
}

// Test Case ID: P2_049
// Mục tiêu: SePay webhook match UUID không gạch nối thì tìm đúng payment, update COMPLETED và tạo outbox.
// CheckDB: Không áp dụng vì business layer dùng fake repository; xác minh updateFields và outbox call thay cho DB thật.
// Rollback: Không áp dụng vì test không ghi DB thật.
func TestPaymentBiz_ProcessSePayWebhook_UpdatesPaymentAndCreatesOutbox_WhenUUIDWithoutHyphensMatches(t *testing.T) {
	fakeRepo := newFakePaymentRepository()
	existingPayment := newPaymentEntityForBusinessTest("payment-p2-049", "abcdef12-3456-7890-abcd-ef1234567890", entity.PaymentStatusPending)
	fakeRepo.paymentByUUID["ABCDEF1234567890ABCDEF1234567890"] = existingPayment
	outboxCallCount := 0
	outboxClient := startBusinessOutboxServer(t, func(context.Context, *pb.CreateOutboxEventRequest) (*pb.CreateOutboxEventResponse, error) {
		outboxCallCount++
		return &pb.CreateOutboxEventResponse{Success: true, Message: "ok", EventId: 49}, nil
	})
	paymentBizUnderTest := newPaymentBizForUnitTest(fakeRepo)
	paymentBizUnderTest.outboxClient = outboxClient
	webhook := &entity.SePayWebhook{
		Id:             49,
		Content:        "prefix ABCDEF1234567890ABCDEF1234567890 suffix",
		TransferAmount: existingPayment.Amount,
	}

	err := paymentBizUnderTest.ProcessSePayWebhook(context.Background(), webhook)

	if err != nil {
		t.Fatalf("expected webhook processing to succeed, got: %v", err)
	}
	if fakeRepo.updatedFields["status"] != entity.PaymentStatusCompleted {
		t.Fatalf("expected status completed update, got fields=%+v", fakeRepo.updatedFields)
	}
	if outboxCallCount != 1 {
		t.Fatalf("expected exactly one outbox event, got %d", outboxCallCount)
	}
}

// Test Case ID: P2_038
// Mục tiêu: Tạo payment mới cho booking chưa có payment, status PENDING và gọi repo.Create đúng một lần.
// CheckDB: Không áp dụng vì business layer dùng fake repository.
// Rollback: Không áp dụng vì test không ghi DB thật.
func TestPaymentBiz_CreatePayment_ReturnsPendingPayment_WhenBookingHasNoExistingPayment(t *testing.T) {
	fakeRepo := newFakePaymentRepository()
	paymentBizUnderTest := newPaymentBizForUnitTest(fakeRepo)

	createdPayment, err := paymentBizUnderTest.CreatePayment(context.Background(), "booking-p2-038", 100000)

	if err != nil {
		t.Fatalf("expected create payment to succeed, got: %v", err)
	}
	if !fakeRepo.createCalled {
		t.Fatal("expected repository Create to be called")
	}
	if createdPayment == nil || createdPayment.Id == "" || createdPayment.BookingId != "booking-p2-038" || createdPayment.Status != entity.PaymentStatusPending {
		t.Fatalf("unexpected created payment: %+v", createdPayment)
	}
}

// Test Case ID: P2_039
// Mục tiêu: Booking đã có payment thì trả payment hiện có và không tạo duplicate.
// CheckDB: Không áp dụng vì business layer dùng fake repository.
// Rollback: Không áp dụng vì test không ghi DB thật.
func TestPaymentBiz_CreatePayment_ReturnsExistingPayment_WhenBookingAlreadyHasPayment(t *testing.T) {
	fakeRepo := newFakePaymentRepository()
	existingPayment := newPaymentEntityForBusinessTest("payment-existing", "booking-p2-039", entity.PaymentStatusPending)
	fakeRepo.paymentByBookingID["booking-p2-039"] = existingPayment
	paymentBizUnderTest := newPaymentBizForUnitTest(fakeRepo)

	payment, err := paymentBizUnderTest.CreatePayment(context.Background(), "booking-p2-039", 100000)

	if err != nil {
		t.Fatalf("expected existing payment to be returned without error, got: %v", err)
	}
	if payment != existingPayment {
		t.Fatalf("expected existing payment pointer, got %+v", payment)
	}
	if fakeRepo.createCalled {
		t.Fatal("expected repository Create not to be called for idempotent create")
	}
}

// Test Case ID: P2_040
// Mục tiêu: Amount âm bị validation error và không gọi repo.Create.
// CheckDB: Không áp dụng vì business layer dùng fake repository.
// Rollback: Không áp dụng vì test không ghi DB thật.
func TestPaymentBiz_CreatePayment_ReturnsValidationError_WhenAmountIsNegative(t *testing.T) {
	fakeRepo := newFakePaymentRepository()
	paymentBizUnderTest := newPaymentBizForUnitTest(fakeRepo)

	payment, err := paymentBizUnderTest.CreatePayment(context.Background(), "booking-p2-040", -100)

	if err == nil || payment != nil {
		t.Fatalf("expected negative amount validation error, got payment=%+v err=%v", payment, err)
	}
	if fakeRepo.createCalled {
		t.Fatal("expected repository Create not to be called for negative amount")
	}
}

// Test Case ID: P2_041
// Mục tiêu: Amount bằng 0 bị validation error và không gọi repo.Create.
// CheckDB: Không áp dụng vì business layer dùng fake repository.
// Rollback: Không áp dụng vì test không ghi DB thật.
func TestPaymentBiz_CreatePayment_ReturnsValidationError_WhenAmountIsZero(t *testing.T) {
	fakeRepo := newFakePaymentRepository()
	paymentBizUnderTest := newPaymentBizForUnitTest(fakeRepo)

	payment, err := paymentBizUnderTest.CreatePayment(context.Background(), "booking-p2-041", 0)

	if err == nil || payment != nil {
		t.Fatalf("expected zero amount validation error, got payment=%+v err=%v", payment, err)
	}
	if fakeRepo.createCalled {
		t.Fatal("expected repository Create not to be called for zero amount")
	}
}

// Test Case ID: P2_042
// Mục tiêu: bookingId rỗng bị validation error và không gọi repo.Create.
// CheckDB: Không áp dụng vì business layer dùng fake repository.
// Rollback: Không áp dụng vì test không ghi DB thật.
func TestPaymentBiz_CreatePayment_ReturnsValidationError_WhenBookingIDIsEmpty(t *testing.T) {
	fakeRepo := newFakePaymentRepository()
	paymentBizUnderTest := newPaymentBizForUnitTest(fakeRepo)

	payment, err := paymentBizUnderTest.CreatePayment(context.Background(), "", 100000)

	if err == nil || payment != nil {
		t.Fatalf("expected empty booking id validation error, got payment=%+v err=%v", payment, err)
	}
	if fakeRepo.createCalled {
		t.Fatal("expected repository Create not to be called for empty booking id")
	}
}

// Test Case ID: P2_043
// Mục tiêu: Repo Create fail trả error và không tạo outbox/event.
// CheckDB: Không áp dụng vì business layer dùng fake repository.
// Rollback: Không áp dụng vì test không ghi DB thật.
func TestPaymentBiz_CreatePayment_ReturnsError_WhenRepositoryCreateFails(t *testing.T) {
	fakeRepo := newFakePaymentRepository()
	fakeRepo.createError = errors.New("insert failed")
	paymentBizUnderTest := newPaymentBizForUnitTest(fakeRepo)

	payment, err := paymentBizUnderTest.CreatePayment(context.Background(), "booking-p2-043", 100000)

	if err == nil || payment != nil {
		t.Fatalf("expected repository create error, got payment=%+v err=%v", payment, err)
	}
	if !fakeRepo.createCalled {
		t.Fatal("expected repository Create to be called")
	}
}

// Test Case ID: P2_044
// Mục tiêu: GetPaymentByBookingId trả payment đúng bookingId khi tồn tại.
// CheckDB: Không áp dụng vì business layer dùng fake repository.
// Rollback: Không áp dụng vì test không ghi DB thật.
func TestPaymentBiz_GetPaymentByBookingID_ReturnsPayment_WhenPaymentExists(t *testing.T) {
	fakeRepo := newFakePaymentRepository()
	expectedPayment := newPaymentEntityForBusinessTest("payment-p2-044", "booking-p2-044", entity.PaymentStatusPending)
	fakeRepo.paymentByBookingID["booking-p2-044"] = expectedPayment
	paymentBizUnderTest := newPaymentBizForUnitTest(fakeRepo)

	payment, err := paymentBizUnderTest.GetPaymentByBookingId(context.Background(), "booking-p2-044")

	if err != nil {
		t.Fatalf("expected payment lookup to succeed, got: %v", err)
	}
	if payment != expectedPayment {
		t.Fatalf("expected payment %+v, got %+v", expectedPayment, payment)
	}
}

// Test Case ID: P2_045
// Mục tiêu: GetPaymentByBookingId trả not found domain error khi booking chưa có payment.
// CheckDB: Không áp dụng vì business layer dùng fake repository.
// Rollback: Không áp dụng vì test không ghi DB thật.
func TestPaymentBiz_GetPaymentByBookingID_ReturnsNotFound_WhenPaymentDoesNotExist(t *testing.T) {
	fakeRepo := newFakePaymentRepository()
	paymentBizUnderTest := newPaymentBizForUnitTest(fakeRepo)

	payment, err := paymentBizUnderTest.GetPaymentByBookingId(context.Background(), "missing-booking")

	if err == nil || payment != nil {
		t.Fatalf("expected not found error, got payment=%+v err=%v", payment, err)
	}
}

// Test Case ID: P2_046
// Mục tiêu: GetPaymentByBookingId trả DB error, không che giấu lỗi hạ tầng thành success.
// CheckDB: Không áp dụng vì business layer dùng fake repository.
// Rollback: Không áp dụng vì test không ghi DB thật.
func TestPaymentBiz_GetPaymentByBookingID_ReturnsError_WhenRepositoryFails(t *testing.T) {
	fakeRepo := newFakePaymentRepository()
	fakeRepo.findBookingError = errors.New("database is down")
	paymentBizUnderTest := newPaymentBizForUnitTest(fakeRepo)

	payment, err := paymentBizUnderTest.GetPaymentByBookingId(context.Background(), "booking-p2-046")

	if err == nil || payment != nil {
		t.Fatalf("expected repository error, got payment=%+v err=%v", payment, err)
	}
}

// Test Case ID: P2_050
// Mục tiêu: SePay webhook không match payment nào trả error và không update payment/outbox.
// CheckDB: Không áp dụng vì business layer dùng fake repository.
// Rollback: Không áp dụng vì test không ghi DB thật.
func TestPaymentBiz_ProcessSePayWebhook_ReturnsError_WhenPaymentReferenceIsNotFound(t *testing.T) {
	fakeRepo := newFakePaymentRepository()
	paymentBizUnderTest := newPaymentBizForUnitTest(fakeRepo)
	webhook := &entity.SePayWebhook{Id: 123, Content: "QHABCDEF1234567890ABCDEF1234567890", TransferAmount: 100000}

	err := paymentBizUnderTest.ProcessSePayWebhook(context.Background(), webhook)

	if err == nil {
		t.Fatal("expected payment not found error")
	}
	if fakeRepo.updateCalled {
		t.Fatal("expected payment not to be updated when reference is not found")
	}
}

// Test Case ID: P2_051
// Mục tiêu: Webhook trùng cùng transaction id là idempotent no-op, không update/outbox duplicate.
// CheckDB: Không áp dụng vì business layer dùng fake repository.
// Rollback: Không áp dụng vì test không ghi DB thật.
func TestPaymentBiz_ProcessSePayWebhook_ReturnsNil_WhenTransactionWasAlreadyProcessed(t *testing.T) {
	fakeRepo := newFakePaymentRepository()
	transactionID := "123"
	existingPayment := newPaymentEntityForBusinessTest("payment-p2-051", "abcdef12-3456-7890-abcd-ef1234567890", entity.PaymentStatusCompleted)
	existingPayment.TransactionId = &transactionID
	fakeRepo.paymentByUUID["ABCDEF1234567890ABCDEF1234567890"] = existingPayment
	paymentBizUnderTest := newPaymentBizForUnitTest(fakeRepo)
	webhook := &entity.SePayWebhook{Id: 123, Content: "QHABCDEF1234567890ABCDEF1234567890", TransferAmount: 100000}

	err := paymentBizUnderTest.ProcessSePayWebhook(context.Background(), webhook)

	if err != nil {
		t.Fatalf("expected duplicate transaction to be idempotent, got: %v", err)
	}
	if fakeRepo.updateCalled {
		t.Fatal("expected duplicate transaction not to update payment")
	}
}

// Test Case ID: P2_052
// Mục tiêu: Amount webhook khác payment amount trả error và không update/outbox.
// CheckDB: Không áp dụng vì business layer dùng fake repository.
// Rollback: Không áp dụng vì test không ghi DB thật.
func TestPaymentBiz_ProcessSePayWebhook_ReturnsError_WhenAmountDoesNotMatch(t *testing.T) {
	fakeRepo := newFakePaymentRepository()
	existingPayment := newPaymentEntityForBusinessTest("payment-p2-052", "abcdef12-3456-7890-abcd-ef1234567890", entity.PaymentStatusPending)
	fakeRepo.paymentByUUID["ABCDEF1234567890ABCDEF1234567890"] = existingPayment
	paymentBizUnderTest := newPaymentBizForUnitTest(fakeRepo)
	webhook := &entity.SePayWebhook{Id: 123, Content: "QHABCDEF1234567890ABCDEF1234567890", TransferAmount: 999}

	err := paymentBizUnderTest.ProcessSePayWebhook(context.Background(), webhook)

	if err == nil {
		t.Fatal("expected amount mismatch error")
	}
	if fakeRepo.updateCalled {
		t.Fatal("expected amount mismatch not to update payment")
	}
}

// Test Case ID: P2_053
// Mục tiêu: VerifyCryptoPayment thành công khi blockchain verifier pass, payment PENDING tồn tại, update COMPLETED và tạo outbox.
// CheckDB: Không áp dụng vì business layer dùng fake repository/blockchain verifier; xác minh updateFields và outbox call thay cho DB thật.
// Rollback: Không áp dụng vì test không ghi DB thật.
func TestPaymentBiz_VerifyCryptoPayment_UpdatesPaymentAndCreatesOutbox_WhenBlockchainVerificationSucceeds(t *testing.T) {
	fakeRepo := newFakePaymentRepository()
	existingPayment := newPaymentEntityForBusinessTest("payment-p2-053", "booking-p2-053", entity.PaymentStatusPending)
	fakeRepo.paymentByBookingID["booking-p2-053"] = existingPayment
	outboxCallCount := 0
	outboxClient := startBusinessOutboxServer(t, func(_ context.Context, req *pb.CreateOutboxEventRequest) (*pb.CreateOutboxEventResponse, error) {
		outboxCallCount++
		if req.EventType != string(entity.EventTypePaymentCompleted) || !strings.Contains(req.Payload, "payment-p2-053") {
			t.Fatalf("unexpected outbox request: %+v", req)
		}
		return &pb.CreateOutboxEventResponse{Success: true, Message: "ok", EventId: 53}, nil
	})
	paymentBizUnderTest := newPaymentBizForUnitTest(fakeRepo)
	paymentBizUnderTest.outboxClient = outboxClient
	paymentBizUnderTest.blockchainService = fakeBlockchainVerifier{}

	err := paymentBizUnderTest.VerifyCryptoPayment(context.Background(), &entity.CryptoVerificationRequest{
		BookingId:   "booking-p2-053",
		TxHash:      "0xP2TX053",
		FromAddress: "0xfrom",
		ToAddress:   "0xto",
		AmountEth:   "0.1",
		AmountVnd:   100000,
		Network:     "sepolia",
	})

	if err != nil {
		t.Fatalf("expected crypto verification to succeed, got: %v", err)
	}
	if !fakeRepo.updateCalled || fakeRepo.updatedFields["status"] != entity.PaymentStatusCompleted {
		t.Fatalf("expected payment to be updated completed, fields=%+v", fakeRepo.updatedFields)
	}
	if outboxCallCount != 1 {
		t.Fatalf("expected exactly one outbox event, got %d", outboxCallCount)
	}
}

// Test Case ID: P2_054
// Mục tiêu: VerifyCryptoPayment trả ErrPaymentNotFound khi bookingId không có payment.
// CheckDB: Không áp dụng vì business layer dùng fake repository/blockchain verifier.
// Rollback: Không áp dụng vì test không ghi DB thật.
func TestPaymentBiz_VerifyCryptoPayment_ReturnsNotFound_WhenPaymentDoesNotExist(t *testing.T) {
	fakeRepo := newFakePaymentRepository()
	paymentBizUnderTest := newPaymentBizForUnitTest(fakeRepo)

	err := paymentBizUnderTest.VerifyCryptoPayment(context.Background(), &entity.CryptoVerificationRequest{
		BookingId: "missing-booking",
		TxHash:    "0xabc",
		AmountEth: "0.1",
		AmountVnd: 100000,
	})

	if err == nil {
		t.Fatal("expected payment not found error")
	}
}

// Test Case ID: P2_055
// Mục tiêu: Blockchain verifier trả TxNotFound thì business trả verification error, không update/outbox.
// CheckDB: Không áp dụng vì business layer dùng fake repository/blockchain verifier.
// Rollback: Không áp dụng vì test không ghi DB thật.
func TestPaymentBiz_VerifyCryptoPayment_ReturnsError_WhenTransactionIsNotFound(t *testing.T) {
	fakeRepo := newFakePaymentRepository()
	paymentBizUnderTest := newPaymentBizForUnitTest(fakeRepo)
	paymentBizUnderTest.blockchainService = fakeBlockchainVerifier{err: errors.New("tx not found")}

	err := paymentBizUnderTest.VerifyCryptoPayment(context.Background(), &entity.CryptoVerificationRequest{BookingId: "booking-p2-055"})

	if err == nil || !strings.Contains(err.Error(), "blockchain verification failed") {
		t.Fatalf("expected blockchain verification error, got: %v", err)
	}
	if fakeRepo.updateCalled {
		t.Fatal("expected tx failure not to update payment")
	}
}

// Test Case ID: P2_056
// Mục tiêu: Sender address không khớp trả error và không update/outbox.
// CheckDB: Không áp dụng vì business layer dùng fake repository/blockchain verifier.
// Rollback: Không áp dụng vì test không ghi DB thật.
func TestPaymentBiz_VerifyCryptoPayment_ReturnsError_WhenSenderDoesNotMatch(t *testing.T) {
	fakeRepo := newFakePaymentRepository()
	paymentBizUnderTest := newPaymentBizForUnitTest(fakeRepo)
	paymentBizUnderTest.blockchainService = fakeBlockchainVerifier{err: errors.New("sender mismatch")}

	err := paymentBizUnderTest.VerifyCryptoPayment(context.Background(), &entity.CryptoVerificationRequest{BookingId: "booking-p2-056"})

	if err == nil || !strings.Contains(err.Error(), "sender mismatch") {
		t.Fatalf("expected sender mismatch error, got: %v", err)
	}
	if fakeRepo.updateCalled {
		t.Fatal("expected sender mismatch not to update payment")
	}
}

// Test Case ID: P2_057
// Mục tiêu: Amount on-chain không khớp trả error và không update/outbox.
// CheckDB: Không áp dụng vì business layer dùng fake repository/blockchain verifier.
// Rollback: Không áp dụng vì test không ghi DB thật.
func TestPaymentBiz_VerifyCryptoPayment_ReturnsError_WhenAmountDoesNotMatch(t *testing.T) {
	fakeRepo := newFakePaymentRepository()
	paymentBizUnderTest := newPaymentBizForUnitTest(fakeRepo)
	paymentBizUnderTest.blockchainService = fakeBlockchainVerifier{err: errors.New("amount mismatch")}

	err := paymentBizUnderTest.VerifyCryptoPayment(context.Background(), &entity.CryptoVerificationRequest{BookingId: "booking-p2-057"})

	if err == nil || !strings.Contains(err.Error(), "amount mismatch") {
		t.Fatalf("expected amount mismatch error, got: %v", err)
	}
	if fakeRepo.updateCalled {
		t.Fatal("expected amount mismatch not to update payment")
	}
}

// Test Case ID: P2_058
// Mục tiêu: VerifyCryptoPayment với payment đã COMPLETED và cùng txHash là idempotent no-op, không update/outbox duplicate.
// CheckDB: Không áp dụng vì business layer dùng fake repository/blockchain verifier.
// Rollback: Không áp dụng vì test không ghi DB thật.
func TestPaymentBiz_VerifyCryptoPayment_DoesNotCreateDuplicateOutbox_WhenPaymentAlreadyVerified(t *testing.T) {
	fakeRepo := newFakePaymentRepository()
	txHash := "0xP2TX058"
	existingPayment := newPaymentEntityForBusinessTest("payment-p2-058", "booking-p2-058", entity.PaymentStatusCompleted)
	existingPayment.TransactionId = &txHash
	fakeRepo.paymentByBookingID["booking-p2-058"] = existingPayment
	outboxCallCount := 0
	outboxClient := startBusinessOutboxServer(t, func(context.Context, *pb.CreateOutboxEventRequest) (*pb.CreateOutboxEventResponse, error) {
		outboxCallCount++
		return &pb.CreateOutboxEventResponse{Success: true, Message: "ok", EventId: 58}, nil
	})
	paymentBizUnderTest := newPaymentBizForUnitTest(fakeRepo)
	paymentBizUnderTest.outboxClient = outboxClient
	paymentBizUnderTest.blockchainService = fakeBlockchainVerifier{}

	err := paymentBizUnderTest.VerifyCryptoPayment(context.Background(), &entity.CryptoVerificationRequest{
		BookingId: "booking-p2-058",
		TxHash:    txHash,
		AmountEth: "0.1",
		AmountVnd: 100000,
	})

	if err != nil {
		t.Fatalf("expected already verified payment to be idempotent, got: %v", err)
	}
	if fakeRepo.updateCalled {
		t.Fatal("expected already verified payment not to update repository")
	}
	if outboxCallCount != 0 {
		t.Fatalf("expected no duplicate outbox event, got %d", outboxCallCount)
	}
}

// Test Case ID: P2_059
// Mục tiêu: ConfirmPayment với payment PENDING update COMPLETED, set method và tạo outbox PAYMENT_COMPLETED.
// CheckDB: Không áp dụng vì business layer dùng fake repository; xác minh updateFields và outbox payload thay cho DB thật.
// Rollback: Không áp dụng vì test không ghi DB thật.
func TestPaymentBiz_ConfirmPayment_UpdatesPaymentAndCreatesOutbox_WhenPaymentIsPending(t *testing.T) {
	fakeRepo := newFakePaymentRepository()
	existingPayment := newPaymentEntityForBusinessTest("payment-p2-059", "booking-p2-059", entity.PaymentStatusPending)
	fakeRepo.paymentByID["payment-p2-059"] = existingPayment
	outboxCallCount := 0
	outboxClient := startBusinessOutboxServer(t, func(_ context.Context, req *pb.CreateOutboxEventRequest) (*pb.CreateOutboxEventResponse, error) {
		outboxCallCount++
		if req.EventType != string(entity.EventTypePaymentCompleted) || !strings.Contains(req.Payload, "payment-p2-059") {
			t.Fatalf("unexpected outbox request: %+v", req)
		}
		return &pb.CreateOutboxEventResponse{Success: true, Message: "ok", EventId: 59}, nil
	})
	paymentBizUnderTest := newPaymentBizForUnitTest(fakeRepo)
	paymentBizUnderTest.outboxClient = outboxClient

	err := paymentBizUnderTest.ConfirmPayment(context.Background(), "payment-p2-059", entity.PaymentMethodCash)

	if err != nil {
		t.Fatalf("expected confirm payment to succeed, got: %v", err)
	}
	if !fakeRepo.updateCalled || fakeRepo.updatedFields["status"] != entity.PaymentStatusCompleted || fakeRepo.updatedFields["payment_method"] != entity.PaymentMethodCash {
		t.Fatalf("expected completed cash update, fields=%+v", fakeRepo.updatedFields)
	}
	if outboxCallCount != 1 {
		t.Fatalf("expected exactly one outbox event, got %d", outboxCallCount)
	}
}

// Test Case ID: P2_060
// Mục tiêu: ConfirmPayment trả ErrPaymentNotFound khi paymentId không tồn tại.
// CheckDB: Không áp dụng vì business layer dùng fake repository.
// Rollback: Không áp dụng vì test không ghi DB thật.
func TestPaymentBiz_ConfirmPayment_ReturnsNotFound_WhenPaymentDoesNotExist(t *testing.T) {
	fakeRepo := newFakePaymentRepository()
	paymentBizUnderTest := newPaymentBizForUnitTest(fakeRepo)

	err := paymentBizUnderTest.ConfirmPayment(context.Background(), "missing-payment", entity.PaymentMethodCash)

	if err == nil {
		t.Fatal("expected payment not found error")
	}
	if fakeRepo.updateCalled {
		t.Fatal("expected missing payment not to update repository")
	}
}

// Test Case ID: P2_061
// Mục tiêu: ConfirmPayment với payment đã COMPLETED là idempotent no-op, không tạo update/outbox duplicate.
// CheckDB: Không áp dụng vì business layer dùng fake repository.
// Rollback: Không áp dụng vì test không ghi DB thật.
func TestPaymentBiz_ConfirmPayment_ReturnsNil_WhenPaymentAlreadyConfirmed(t *testing.T) {
	fakeRepo := newFakePaymentRepository()
	fakeRepo.paymentByID["payment-p2-061"] = newPaymentEntityForBusinessTest("payment-p2-061", "booking-p2-061", entity.PaymentStatusCompleted)
	paymentBizUnderTest := newPaymentBizForUnitTest(fakeRepo)

	err := paymentBizUnderTest.ConfirmPayment(context.Background(), "payment-p2-061", entity.PaymentMethodCash)

	if err != nil {
		t.Fatalf("expected already confirmed payment to be idempotent, got: %v", err)
	}
	if fakeRepo.updateCalled {
		t.Fatal("expected already confirmed payment not to update repository")
	}
}

// Test Case ID: P2_062
// Mục tiêu: Nếu tạo outbox fail thì rollback toàn bộ transaction; payment vẫn PENDING và không có event thành công.
// CheckDB: Không áp dụng vì business layer dùng fake repository; xác minh fake repo không được update khi outbox fail theo contract rollback.
// Rollback: Không áp dụng vì test không ghi DB thật.
func TestPaymentBiz_ConfirmPayment_RollsBackPaymentUpdate_WhenOutboxCreationFails(t *testing.T) {
	fakeRepo := newFakePaymentRepository()
	existingPayment := newPaymentEntityForBusinessTest("payment-p2-062", "booking-p2-062", entity.PaymentStatusPending)
	fakeRepo.paymentByID["payment-p2-062"] = existingPayment
	outboxClient := startBusinessOutboxServer(t, func(context.Context, *pb.CreateOutboxEventRequest) (*pb.CreateOutboxEventResponse, error) {
		return nil, errors.New("outbox unavailable")
	})
	paymentBizUnderTest := newPaymentBizForUnitTest(fakeRepo)
	paymentBizUnderTest.outboxClient = outboxClient

	err := paymentBizUnderTest.ConfirmPayment(context.Background(), "payment-p2-062", entity.PaymentMethodCash)

	if err == nil {
		t.Fatal("expected confirm payment to fail when outbox creation fails")
	}
	if fakeRepo.updateCalled {
		t.Fatalf("expected payment update to be rolled back/not persisted when outbox fails, fields=%+v", fakeRepo.updatedFields)
	}
}

// Test Case ID: P2_063
// Mục tiêu: extractUUIDNoHyphens trả UUID 32 ký tự hex từ content.
// CheckDB: Không áp dụng vì test chỉ kiểm tra helper xử lý chuỗi.
// Rollback: Không áp dụng vì test không ghi DB.
func TestPaymentBiz_ExtractUUIDNoHyphens_ReturnsUUID_WhenFoundInContent(t *testing.T) {
	paymentBizUnderTest := newPaymentBizForUnitTest(newFakePaymentRepository())

	uuidNoHyphens := paymentBizUnderTest.extractUUIDNoHyphens("QHABCDEF1234567890ABCDEF1234567890", "")

	if uuidNoHyphens != "ABCDEF1234567890ABCDEF1234567890" {
		t.Fatalf("expected UUID from content, got %q", uuidNoHyphens)
	}
}

// Test Case ID: P2_064
// Mục tiêu: extractUUIDNoHyphens trả UUID 32 ký tự hex từ description khi content không có.
// CheckDB: Không áp dụng vì test chỉ kiểm tra helper xử lý chuỗi.
// Rollback: Không áp dụng vì test không ghi DB.
func TestPaymentBiz_ExtractUUIDNoHyphens_ReturnsUUID_WhenFoundInDescription(t *testing.T) {
	paymentBizUnderTest := newPaymentBizForUnitTest(newFakePaymentRepository())

	uuidNoHyphens := paymentBizUnderTest.extractUUIDNoHyphens("no-reference", "booking ABCDEF1234567890ABCDEF1234567890 paid")

	if uuidNoHyphens != "ABCDEF1234567890ABCDEF1234567890" {
		t.Fatalf("expected UUID from description, got %q", uuidNoHyphens)
	}
}

// Test Case ID: P2_065
// Mục tiêu: extractUUIDNoHyphens trả chuỗi rỗng khi content/description không có UUID hợp lệ.
// CheckDB: Không áp dụng vì test chỉ kiểm tra helper xử lý chuỗi.
// Rollback: Không áp dụng vì test không ghi DB.
func TestPaymentBiz_ExtractUUIDNoHyphens_ReturnsEmptyString_WhenNoUUIDExists(t *testing.T) {
	paymentBizUnderTest := newPaymentBizForUnitTest(newFakePaymentRepository())

	uuidNoHyphens := paymentBizUnderTest.extractUUIDNoHyphens("unknown content", "unknown description")

	if uuidNoHyphens != "" {
		t.Fatalf("expected no UUID, got %q", uuidNoHyphens)
	}
}
