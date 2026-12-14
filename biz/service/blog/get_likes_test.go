package blog

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/alicebob/miniredis/v2"
	goredis "github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"

	mysqlDal "xzdp/biz/dal/mysql"
	"xzdp/biz/dal/redis"
	"xzdp/biz/pkg/constants"
)

func setupGetLikes(t *testing.T) sqlmock.Sqlmock {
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
	return mock
}

func TestGetLikesService_Run(t *testing.T) {
	mock := setupGetLikes(t)
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"id"}))

	blogID := "1"
	resp, err := NewGetLikesService(context.Background(), nil).Run(&blogID)
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.Equal(t, 0, len(*resp))
}

func TestGetLikesService_PreservesLikeOrder(t *testing.T) {
	mock := setupGetLikes(t)
	ctx := context.Background()
	blogID := "1"
	err := redis.RedisClient.ZAdd(ctx, constants.BLOG_LIKED_KEY+blogID,
		&goredis.Z{Score: 100, Member: "5"},
		&goredis.Z{Score: 200, Member: "3"},
		&goredis.Z{Score: 300, Member: "1"},
	).Err()
	require.NoError(t, err)

	// MySQL may return users in primary key order instead of like order.
	mock.ExpectQuery("SELECT").WillReturnRows(
		sqlmock.NewRows([]string{"id"}).AddRow(1).AddRow(3).AddRow(5),
	)

	resp, err := NewGetLikesService(ctx, nil).Run(&blogID)
	require.NoError(t, err)
	require.NotNil(t, resp)
	var ids []int64
	for _, u := range *resp {
		ids = append(ids, u.ID)
	}
	require.Equal(t, []int64{5, 3, 1}, ids)
}
