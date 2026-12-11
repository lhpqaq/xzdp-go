package voucher

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"xzdp/biz/model/user"
	"xzdp/biz/utils"

	"gorm.io/gorm"
)

func TestSeckillConcurrentBuyersDoNotOversell(t *testing.T) {
	db := setupSeckillIntegration(t)
	const voucherID int64 = 90002
	const initialStock = 10
	const buyers = 100
	seedSeckillVoucher(t, db, voucherID, initialStock)

	userIDs := make([]int64, buyers)
	for i := range userIDs {
		userIDs[i] = 90001 + int64(i)
	}
	results := runConcurrentSeckill(voucherID, userIDs)

	assertSeckillOrderCount(t, db, voucherID, initialStock)
	assertSeckillStock(t, db, voucherID, 0)
	assertSeckillResponses(t, db, voucherID, results, initialStock, "已抢空", "库存不足，扣减失败")
}

func TestSeckillConcurrentRequestsFromOneBuyerCreateOneOrder(t *testing.T) {
	db := setupSeckillIntegration(t)
	const voucherID int64 = 90002
	const userID int64 = 90001
	const requests = 20
	const initialStock = requests
	seedSeckillVoucher(t, db, voucherID, initialStock)

	userIDs := make([]int64, requests)
	for i := range userIDs {
		userIDs[i] = userID
	}
	results := runConcurrentSeckill(voucherID, userIDs)

	assertSeckillOrderCount(t, db, voucherID, 1)
	assertSeckillStock(t, db, voucherID, initialStock-1)
	assertSeckillResponses(t, db, voucherID, results, 1, "重复下单", "获取分布式锁失败")
}

func TestSeckillRollsBackStockWhenOrderInsertFails(t *testing.T) {
	db := setupSeckillIntegration(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db = db.WithContext(ctx)

	voucherID := int64(90002)
	const initialStock = 2
	seedSeckillVoucher(t, db, voucherID, initialStock)

	// Reject this voucher's orders at the INSERT, after stock has been updated.
	const constraint = "test_reject_seckill_order"
	rejectOrder := fmt.Sprintf(
		"ALTER TABLE tb_voucher_order ADD CONSTRAINT %s CHECK (voucher_id <> %d)",
		constraint, voucherID,
	)
	if err := db.Exec(rejectOrder).Error; err != nil {
		t.Fatalf("install order rejection constraint: %v", err)
	}

	service := NewSeckillVoucherService(utils.SaveUser(ctx, &user.UserDTO{ID: 90001}), nil)
	orderID, err := service.Run(&voucherID)
	if err == nil || !strings.Contains(err.Error(), constraint) {
		t.Fatalf("create order error = %v, want rejection by %s", err, constraint)
	}
	if orderID != nil {
		t.Errorf("create order returned ID %d after the insert failed", *orderID)
	}
	assertSeckillOrderCount(t, db, voucherID, 0)
	assertSeckillStock(t, db, voucherID, initialStock)
}

type seckillAttempt struct {
	userID  int64
	orderID *int64
	err     error
}

func runConcurrentSeckill(voucherID int64, userIDs []int64) []seckillAttempt {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	start := make(chan struct{})
	results := make([]seckillAttempt, len(userIDs))
	var requests sync.WaitGroup
	requests.Add(len(userIDs))
	for i, userID := range userIDs {
		go func() {
			defer requests.Done()
			buyer := &user.UserDTO{ID: userID, NickName: fmt.Sprintf("test-buyer-%d", userID)}
			service := NewSeckillVoucherService(utils.SaveUser(ctx, buyer), nil)
			<-start
			orderID, err := service.Run(&voucherID)
			results[i] = seckillAttempt{userID: userID, orderID: orderID, err: err}
		}()
	}
	close(start)
	requests.Wait()
	return results
}

func assertSeckillOrderCount(t *testing.T, db *gorm.DB, voucherID int64, want int) {
	t.Helper()

	var count int
	if err := db.Raw("SELECT COUNT(*) FROM tb_voucher_order WHERE voucher_id = ?", voucherID).Scan(&count).Error; err != nil {
		t.Fatalf("count orders for voucher %d: %v", voucherID, err)
	}
	if count != want {
		t.Errorf("orders for voucher %d = %d, want %d", voucherID, count, want)
	}
}

func assertSeckillResponses(t *testing.T, db *gorm.DB, voucherID int64, results []seckillAttempt, wantSuccesses int, allowedFailures ...string) {
	t.Helper()

	var successes []seckillAttempt
	unexpectedFailures := make(map[string]int)
	for _, result := range results {
		if result.err == nil {
			successes = append(successes, result)
		} else if !slices.Contains(allowedFailures, result.err.Error()) {
			unexpectedFailures[result.err.Error()]++
		}
	}
	if len(unexpectedFailures) != 0 {
		t.Errorf("unexpected seckill failures: %v", unexpectedFailures)
	}
	if len(successes) != wantSuccesses {
		t.Errorf("successful seckill requests = %d, want %d", len(successes), wantSuccesses)
	}
	for _, result := range successes {
		assertSeckillOrder(t, db, result.orderID, result.userID, voucherID)
	}
}

func seedSeckillVoucher(t *testing.T, db *gorm.DB, voucherID int64, stock int) {
	t.Helper()

	if err := db.Exec(`INSERT INTO tb_voucher (id, shop_id, title, pay_value, actual_value, type)
		VALUES (?, 1, 'Seckill test voucher', 100, 200, 1)`, voucherID).Error; err != nil {
		t.Fatalf("seed test voucher: %v", err)
	}
	if err := db.Exec(`INSERT INTO tb_seckill_voucher (voucher_id, stock, begin_time, end_time)
		VALUES (?, ?, DATE_SUB(CURRENT_TIMESTAMP, INTERVAL 1 DAY), DATE_ADD(CURRENT_TIMESTAMP, INTERVAL 1 DAY))`,
		voucherID, stock).Error; err != nil {
		t.Fatalf("seed test stock: %v", err)
	}
}

func assertSeckillOrder(t *testing.T, db *gorm.DB, orderID *int64, userID, voucherID int64) {
	t.Helper()

	if orderID == nil {
		t.Fatal("expected an order ID, got nil")
	}
	if *orderID <= 0 {
		t.Fatalf("order ID = %d, want a positive ID", *orderID)
	}

	var order struct {
		UserID    int64
		VoucherID int64
	}
	result := db.Raw("SELECT user_id, voucher_id FROM tb_voucher_order WHERE id = ?", *orderID).Scan(&order)
	if result.Error != nil {
		t.Fatalf("read order %d: %v", *orderID, result.Error)
	}
	if result.RowsAffected != 1 {
		t.Fatalf("found %d rows for order ID %d, want 1", result.RowsAffected, *orderID)
	}
	if order.UserID != userID || order.VoucherID != voucherID {
		t.Fatalf("order %d has user %d and voucher %d, want user %d and voucher %d",
			*orderID, order.UserID, order.VoucherID, userID, voucherID)
	}
}

func assertSeckillStock(t *testing.T, db *gorm.DB, voucherID int64, wantStock int) {
	t.Helper()

	var stock int
	result := db.Raw("SELECT stock FROM tb_seckill_voucher WHERE voucher_id = ?", voucherID).Scan(&stock)
	if result.Error != nil {
		t.Fatalf("read remaining stock: %v", result.Error)
	}
	if result.RowsAffected != 1 {
		t.Fatalf("found %d stock rows for voucher %d, want 1", result.RowsAffected, voucherID)
	}
	if stock != wantStock {
		t.Errorf("remaining stock = %d, want %d", stock, wantStock)
	}
}
