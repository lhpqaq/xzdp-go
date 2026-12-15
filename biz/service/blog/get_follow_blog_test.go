package blog

import (
	"context"
	"strconv"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/alicebob/miniredis/v2"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/test/assert"
	goredis "github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"

	mysqlDal "xzdp/biz/dal/mysql"

	"xzdp/biz/dal/redis"
	"xzdp/biz/model/blog"
	"xzdp/biz/model/user"
	"xzdp/biz/pkg/constants"
	"xzdp/biz/utils"
)

func TestGetFollowBlogService_Run(t *testing.T) {
	ctx := context.Background()
	c := app.NewContext(1)

	// Inject User
	u := &user.UserDTO{ID: 1}
	ctx = utils.SaveUser(ctx, u)

	s := NewGetFollowBlogService(ctx, c)
	// init req and assert value
	req := &blog.FollowBlogReq{}
	resp, err := s.Run(req)

	// Ensure no panic
	if err != nil {
		t.Log(err)
	} else {
		assert.NotEqual(t, nil, resp)
	}
}

func setupFollowFeed(t *testing.T, posts ...*goredis.Z) (*GetFollowBlogService, sqlmock.Sqlmock) {
	t.Helper()
	mr := miniredis.RunT(t)
	client := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { client.Close() })

	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	gormDB, err := gorm.Open(mysql.New(mysql.Config{
		Conn:                      db,
		SkipInitializeWithVersion: true,
	}), &gorm.Config{})
	require.NoError(t, err)

	previousDB, previousRedis := mysqlDal.DB, redis.RedisClient
	mysqlDal.DB, redis.RedisClient = gormDB, client
	t.Cleanup(func() {
		mysqlDal.DB, redis.RedisClient = previousDB, previousRedis
	})

	ctx := utils.SaveUser(context.Background(), &user.UserDTO{ID: 1})
	require.NoError(t, redis.RedisClient.ZAdd(ctx, constants.FEED_KEY+"1", posts...).Err())
	return NewGetFollowBlogService(ctx, nil), mock
}

func TestGetFollowBlogService_PreservesFeedOrder(t *testing.T) {
	service, mock := setupFollowFeed(t,
		&goredis.Z{Member: "1", Score: 200},
		&goredis.Z{Member: "3", Score: 100},
		&goredis.Z{Member: "5", Score: 300},
	)
	// An unordered IN query may return rows in primary key order.
	mock.ExpectQuery("SELECT").WillReturnRows(
		sqlmock.NewRows([]string{"id"}).AddRow(1).AddRow(3).AddRow(5),
	)

	page, err := service.Run(&blog.FollowBlogReq{LastId: "400", Offset: 0})
	require.NoError(t, err)
	require.NotNil(t, page)
	var ids []int64
	for _, post := range page.List {
		ids = append(ids, post.ID)
	}
	require.Equal(t, []int64{5, 1, 3}, ids)
}

func TestGetFollowBlogService_AdvancesOffsetAcrossSameTimestampPages(t *testing.T) {
	const size = constants.MAX_PAGE_SIZE
	// Two full pages and one more post, all published in the same second.
	var posts []*goredis.Z
	for id := 100 + 2*size; id >= 100; id-- {
		posts = append(posts, &goredis.Z{Member: strconv.Itoa(id), Score: 100})
	}
	posts = append(posts, &goredis.Z{Member: "99", Score: 99})
	service, mock := setupFollowFeed(t, posts...)
	for page := 0; page < 2; page++ {
		rows := sqlmock.NewRows([]string{"id"})
		for i := 0; i < size; i++ {
			rows.AddRow(posts[page*size+i].Member)
		}
		mock.ExpectQuery("SELECT").WillReturnRows(rows)
	}

	first, err := service.Run(&blog.FollowBlogReq{LastId: "200", Offset: 0})
	require.NoError(t, err)
	require.NotNil(t, first)
	require.Equal(t, "100", first.MinTime)
	require.Equal(t, int64(size), first.Offset)

	second, err := service.Run(&blog.FollowBlogReq{LastId: first.MinTime, Offset: first.Offset})
	require.NoError(t, err)
	require.NotNil(t, second)
	require.Equal(t, "100", second.MinTime)
	require.Equal(t, int64(2*size), second.Offset, "the next cursor must skip both pages at this timestamp")

	// The third page crosses into an older timestamp, so its offset starts over.
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(99).AddRow(100))
	third, err := service.Run(&blog.FollowBlogReq{LastId: second.MinTime, Offset: second.Offset})
	require.NoError(t, err)
	require.NotNil(t, third)
	require.Len(t, third.List, 2)
	require.Equal(t, int64(100), third.List[0].ID)
	require.Equal(t, int64(99), third.List[1].ID)
	require.Equal(t, "99", third.MinTime)
	require.Equal(t, int64(1), third.Offset)
}
