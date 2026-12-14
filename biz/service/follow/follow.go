package follow

import (
	"context"
	"errors"
	"strconv"

	"github.com/cloudwego/hertz/pkg/app"

	"xzdp/biz/dal/mysql"
	"xzdp/biz/dal/redis"
	follow "xzdp/biz/model/follow"
	"xzdp/biz/pkg/constants"
	"xzdp/biz/utils"
)

type FollowService struct {
	RequestContext *app.RequestContext
	Context        context.Context
}

func NewFollowService(Context context.Context, RequestContext *app.RequestContext) *FollowService {
	return &FollowService{RequestContext: RequestContext, Context: Context}
}

func (h *FollowService) Run(req *follow.FollowReq) (*follow.FollowResp, error) {
	myID := utils.GetUser(h.Context).GetID()
	targetUserID := req.GetTargetUser()
	key := constants.FOLLOW_USER_KEY + strconv.FormatInt(myID, 10)
	f := follow.Follow{
		UserId:       myID,
		FollowUserId: targetUserID,
	}

	if req.GetIsFollow() {
		added, err := redis.RedisClient.SAdd(h.Context, key, targetUserID).Result()
		if err != nil {
			return nil, err
		}
		if added == 0 {
			return nil, errors.New("已经关注")
		}
		if err := mysql.DB.WithContext(h.Context).Create(&f).Error; err != nil {
			return nil, errors.New("关注失败")
		}
	} else {
		err := mysql.DB.WithContext(h.Context).
			Where("user_id = ? and follow_user_id = ?", myID, targetUserID).
			Delete(&f).Error
		if err != nil {
			return nil, errors.New("取消关注失败")
		}
		if err := redis.RedisClient.SRem(h.Context, key, targetUserID).Err(); err != nil {
			return nil, err
		}
	}
	return &follow.FollowResp{RespBody: &f}, nil
}
