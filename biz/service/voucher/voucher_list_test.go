package voucher

import (
	"context"
	"testing"
	mysqlDal "xzdp/biz/dal/mysql"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

func TestVoucherListService_Run(t *testing.T) {
	mock := setupVoucherSQLMock(t)
	const shopID int64 = 3
	const voucherID int64 = 17
	const title = "测试秒杀券"
	const stock = 2

	const query = `select v.*,s.stock,s.begin_time,s.end_time
		from tb_voucher v
		left join tb_seckill_voucher s on s.voucher_id = v.id
		where v.shop_id = ?`
	mock.ExpectQuery(query).
		WithArgs(shopID).
		WillReturnRows(sqlmock.NewRows([]string{"id", "shop_id", "title", "stock"}).
			AddRow(voucherID, shopID, title, stock))

	service := NewVoucherListService(context.Background(), nil)
	resp, err := service.Run(shopID)

	if err != nil {
		t.Fatalf("list vouchers for shop %d: %v", shopID, err)
	}
	if resp == nil || len(*resp) != 1 || (*resp)[0] == nil {
		t.Fatalf("got %v, want one voucher for shop %d", resp, shopID)
	}
	voucher := (*resp)[0]
	if voucher.ID != voucherID || voucher.ShopId != shopID || voucher.Title != title || voucher.Stock != stock {
		t.Errorf("got %+v, want voucher %d for shop %d titled %q with stock %d",
			voucher, voucherID, shopID, title, stock)
	}
}

func setupVoucherSQLMock(t *testing.T) sqlmock.Sqlmock {
	t.Helper()

	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("create voucher SQL mock: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	gormDB, err := gorm.Open(mysql.New(mysql.Config{
		Conn:                      db,
		SkipInitializeWithVersion: true,
	}), &gorm.Config{
		NamingStrategy: schema.NamingStrategy{SingularTable: true, TablePrefix: "tb_"},
	})
	if err != nil {
		t.Fatalf("connect GORM to voucher SQL mock: %v", err)
	}
	previousDB := mysqlDal.DB
	mysqlDal.DB = gormDB
	t.Cleanup(func() {
		mysqlDal.DB = previousDB
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet voucher SQL expectations: %v", err)
		}
	})
	return mock
}
