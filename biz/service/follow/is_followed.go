package follow

import (
	"context"
	"strconv"
	"xzdp/biz/dal/redis"
	"xzdp/biz/pkg/constants"
	"xzdp/biz/utils"

	"github.com/cloudwego/hertz/pkg/app"
	follow "xzdp/biz/model/follow"
)

type IsFollowedService struct {
	RequestContext *app.RequestContext
	Context        context.Context
}

func NewIsFollowedService(Context context.Context, RequestContext *app.RequestContext) *IsFollowedService {
	return &IsFollowedService{RequestContext: RequestContext, Context: Context}
}

func (h *IsFollowedService) Run(targetUserID string) (*follow.IsFollowedResp, error) {
	userID := utils.GetUser(h.Context).GetID()
	key := constants.FOLLOW_USER_KEY + strconv.FormatInt(userID, 10)
	isFollowed, err := redis.RedisClient.SIsMember(h.Context, key, targetUserID).Result()
	if err != nil {
		return nil, err
	}
	return &follow.IsFollowedResp{IsFollowed: isFollowed}, nil
}
