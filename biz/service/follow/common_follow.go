package follow

import (
	"context"
	"errors"
	"strconv"
	"xzdp/biz/dal/mysql"
	"xzdp/biz/dal/redis"
	model "xzdp/biz/model/user"
	"xzdp/biz/pkg/constants"
	"xzdp/biz/utils"

	"github.com/cloudwego/hertz/pkg/app"
	follow "xzdp/biz/model/follow"
)

type CommonFollowService struct {
	RequestContext *app.RequestContext
	Context        context.Context
}

func NewCommonFollowService(Context context.Context, RequestContext *app.RequestContext) *CommonFollowService {
	return &CommonFollowService{RequestContext: RequestContext, Context: Context}
}

func (h *CommonFollowService) Run(targetUserID string) (resp *follow.CommonFollowResp, err error) {
	//defer func() {
	// hlog.CtxInfof(h.Context, "req = %+v", req)
	// hlog.CtxInfof(h.Context, "resp = %+v", resp)
	//}()
	// todo edit your code
	//获取当前用户ID
	user := utils.GetUser(h.Context).GetID()
	key1 := constants.FOLLOW_USER_KEY + strconv.FormatInt(user, 10)
	key2 := constants.FOLLOW_USER_KEY + targetUserID
	ids, err := redis.RedisClient.SInter(h.Context, key1, key2).Result()
	if err != nil {
		return nil, err
	}
	resp = &follow.CommonFollowResp{CommonFollows: make([]*model.UserDTO, 0, len(ids))}
	if len(ids) == 0 {
		return resp, nil
	}

	var users []*model.User
	if err := mysql.DB.WithContext(h.Context).Where("id in ?", ids).Find(&users).Error; err != nil {
		return nil, errors.New("查询失败")
	}
	for _, u := range users {
		resp.CommonFollows = append(resp.CommonFollows, utils.UserToUserDTO(u))
	}
	return resp, nil
}
