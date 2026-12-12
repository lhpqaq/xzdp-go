package voucher

import (
	"context"
	"errors"
	"fmt"
	"time"
	"xzdp/biz/dal/mysql"
	"xzdp/biz/dal/redis"
	voucherModel "xzdp/biz/model/voucher"
	"xzdp/biz/pkg/constants"
	"xzdp/biz/utils"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

type SeckillVoucherService struct {
	RequestContext *app.RequestContext
	Context        context.Context
}

func NewSeckillVoucherService(Context context.Context, RequestContext *app.RequestContext) *SeckillVoucherService {
	return &SeckillVoucherService{RequestContext: RequestContext, Context: Context}
}

func (h *SeckillVoucherService) Run(req *int64) (resp *int64, err error) {
	//defer func() {
	// hlog.CtxInfof(h.Context, "req = %+v", req)
	// hlog.CtxInfof(h.Context, "resp = %+v", resp)
	//}()
	// todo edit your code
	//0.查询秒杀券
	voucher, err := mysql.QueryVoucherByID(h.Context, *req)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	//1.判断是否开始&&结束
	layout := "2006-01-02T15:04:05+08:00"
	beginTime, _ := time.Parse(layout, voucher.GetBeginTime())
	endTime, _ := time.Parse(layout, voucher.GetEndTime())
	if beginTime.After(now) {
		return nil, errors.New("秒杀还未开始")
	}
	if endTime.Before(now) {
		return nil, errors.New("秒杀已经结束")
	}
	//2.判断库存是否充足
	if voucher.GetStock() <= 0 {
		return nil, errors.New("已抢空")
	}
	userID := utils.GetUser(h.Context).GetID()
	voucherID := *req
	lockKey := fmt.Sprintf("%s%d:%d", constants.VOUCHER_LOCK_KEY, userID, voucherID)
	mutex := redis.RedsyncClient.NewMutex(lockKey)
	if err := mutex.LockContext(h.Context); err != nil {
		return nil, errors.New("获取分布式锁失败")
	}
	defer func() {
		if ok, err := mutex.Unlock(); !ok || err != nil {
			hlog.CtxWarnf(h.Context, "release seckill lock for user %d and voucher %d: %v", userID, voucherID, err)
		}
	}()

	// Bound order creation by both the request deadline and the lock's validity.
	orderCtx, cancel := context.WithDeadline(h.Context, mutex.Until())
	defer cancel()
	orderID, err := createOrder(orderCtx, userID, voucherID)
	if err != nil && orderCtx.Err() != nil {
		return nil, errors.New("请求超时")
	}
	return orderID, err
}

func createOrder(ctx context.Context, userID, voucherID int64) (*int64, error) {
	orderID, err := redis.NextId(ctx, "order")
	if err != nil {
		return nil, err
	}
	now := time.Now().Format("2006-01-02T15:04:05+08:00")
	order := &voucherModel.VoucherOrder{
		ID:         orderID,
		UserId:     userID,
		VoucherId:  voucherID,
		PayTime:    now,
		UseTime:    now,
		RefundTime: now,
	}
	if err := mysql.CreateSeckillVoucherOrder(ctx, order); err != nil {
		return nil, err
	}
	return &orderID, nil
}
