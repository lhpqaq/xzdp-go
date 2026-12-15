package blog

import (
	"context"
	"errors"
	"gorm.io/gorm"
	"strconv"
	"xzdp/biz/dal/mysql"
	"xzdp/biz/dal/redis"
	"xzdp/biz/pkg/constants"
	"xzdp/biz/utils"

	"github.com/cloudwego/hertz/pkg/app"
	blog "xzdp/biz/model/blog"
)

type GetFollowBlogService struct {
	RequestContext *app.RequestContext
	Context        context.Context
}

func NewGetFollowBlogService(Context context.Context, RequestContext *app.RequestContext) *GetFollowBlogService {
	return &GetFollowBlogService{RequestContext: RequestContext, Context: Context}
}

func (h *GetFollowBlogService) Run(req *blog.FollowBlogReq) (resp *blog.FollowBlogRresp, err error) {
	//defer func() {
	// hlog.CtxInfof(h.Context, "req = %+v", req)
	// hlog.CtxInfof(h.Context, "resp = %+v", resp)
	//}()
	// todo edit your code
	u := utils.GetUser(h.Context).GetID()
	key := constants.FEED_KEY + strconv.FormatInt(u, 10)
	zSet, err := redis.GetBlogsByKey(h.Context, key, req.LastId, req.Offset)
	var bids []string
	for _, z := range zSet {
		bids = append(bids, z.Member.(string))
	}
	var blogs []*blog.Blog
	err = mysql.DB.Where("id in ?", bids).Find(&blogs).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errors.New("没有更多数据")
	}
	if err != nil {
		return nil, err
	}
	// MySQL 的 IN 查询不保证返回顺序，按收件箱中的 ID 顺序组装结果。
	blogsByID := make(map[string]*blog.Blog, len(blogs))
	for _, post := range blogs {
		blogsByID[strconv.FormatInt(post.ID, 10)] = post
	}
	res := &blog.FollowBlogRresp{
		List:    make([]*blog.Blog, 0, len(blogs)),
		MinTime: "0",
	}
	for _, id := range bids {
		if post, ok := blogsByID[id]; ok {
			res.List = append(res.List, post)
		}
	}
	if len(zSet) == 0 {
		return res, nil
	}

	// 游标按已读取的收件箱记录推进，即使部分笔记已被删除。
	minScore := zSet[len(zSet)-1].Score
	res.MinTime = strconv.FormatInt(int64(minScore), 10)
	if res.MinTime == req.LastId {
		res.Offset = req.Offset
	}
	for _, element := range zSet {
		if element.Score == minScore {
			res.Offset++
		}
	}
	return res, nil
}
