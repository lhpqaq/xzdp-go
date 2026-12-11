package voucher

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestSeckillVoucherService_RunRejectsSoldOut(t *testing.T) {
	mock := setupVoucherSQLMock(t)
	voucherID := int64(17)
	now := time.Now().In(time.FixedZone("UTC+8", 8*60*60))
	begin := now.Add(-24 * time.Hour).Format(time.RFC3339)
	end := now.Add(24 * time.Hour).Format(time.RFC3339)

	mock.ExpectQuery("SELECT * FROM `tb_seckill_voucher` WHERE voucher_id = ? ORDER BY create_time desc LIMIT ?").
		WithArgs(voucherID, 1).
		WillReturnRows(sqlmock.NewRows([]string{"voucher_id", "stock", "begin_time", "end_time"}).
			AddRow(voucherID, 0, begin, end))

	service := NewSeckillVoucherService(context.Background(), nil)
	orderID, err := service.Run(&voucherID)

	if err == nil || err.Error() != "已抢空" {
		t.Fatalf("seckill error = %v, want 已抢空", err)
	}
	if orderID != nil {
		t.Errorf("sold-out seckill returned order ID %d", *orderID)
	}
}
