package mysql

import (
	"context"
	"errors"
	"xzdp/biz/model/voucher"

	"gorm.io/gorm"
)

func QueryShopVoucherByShopID(ctx context.Context, id int64) ([]*voucher.SeckillVoucher, error) {
	var voucherList []*voucher.SeckillVoucher

	err = DB.WithContext(ctx).Raw("select v.*,s.stock,s.begin_time,s.end_time from tb_voucher v left join tb_seckill_voucher s on s.voucher_id = v.id where v.shop_id = ?", id).
		Find(&voucherList).Error
	if err != nil {
		return nil, err
	}

	return voucherList, nil
}

func QueryVoucherByID(ctx context.Context, id int64) (*voucher.SeckillVoucher, error) {
	var seckillVoucher voucher.SeckillVoucher
	err := DB.WithContext(ctx).Where("voucher_id = ?", id).Order("create_time desc").Limit(1).Find(&seckillVoucher).Error
	return &seckillVoucher, err
}

// CreateSeckillVoucherOrder deducts stock and inserts the order in one transaction.
// The caller must hold the lock for this user and voucher until the transaction ends.
func CreateSeckillVoucherOrder(ctx context.Context, order *voucher.VoucherOrder) error {
	return DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing voucher.VoucherOrder
		result := tx.Where("voucher_id = ? and user_id = ?", order.VoucherId, order.UserId).
			Limit(1).Find(&existing)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 0 {
			return errors.New("重复下单")
		}

		result = tx.Model(&voucher.SeckillVoucher{}).
			Where("voucher_id = ? and stock > 0", order.VoucherId).
			Update("stock", gorm.Expr("stock - ?", 1))
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return errors.New("库存不足，扣减失败")
		}
		return tx.Create(order).Error
	})
}
