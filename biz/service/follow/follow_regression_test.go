package follow

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/alicebob/miniredis/v2"
	"github.com/alicebob/miniredis/v2/server"
	goredis "github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"

	mysqlDal "xzdp/biz/dal/mysql"
	"xzdp/biz/dal/redis"
	"xzdp/biz/model/follow"
	"xzdp/biz/model/user"
	"xzdp/biz/pkg/constants"
	"xzdp/biz/utils"
)

func setupFollowRedis(t *testing.T) (context.Context, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	client := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	previous := redis.RedisClient
	redis.RedisClient = client
	t.Cleanup(func() {
		redis.RedisClient = previous
		client.Close()
	})
	return utils.SaveUser(context.Background(), &user.UserDTO{ID: 1}), mr
}

func setupFollowMySQL(t *testing.T) sqlmock.Sqlmock {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	gormDB, err := gorm.Open(mysql.New(mysql.Config{
		Conn: db, SkipInitializeWithVersion: true,
	}), &gorm.Config{
		SkipDefaultTransaction: true,
		NamingStrategy:         schema.NamingStrategy{SingularTable: true, TablePrefix: "tb_"},
	})
	require.NoError(t, err)
	previous := mysqlDal.DB
	mysqlDal.DB = gormDB
	t.Cleanup(func() { mysqlDal.DB = previous })
	return mock
}

func TestIsFollowedService_Membership(t *testing.T) {
	for _, tc := range []struct {
		name   string
		member string
		want   bool
	}{
		{name: "missing_key", member: "", want: false},
		{name: "following_someone_else", member: "3", want: false},
		{name: "following_target", member: "2", want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, mr := setupFollowRedis(t)
			if tc.member != "" {
				_, err := mr.SAdd(constants.FOLLOW_USER_KEY+"1", tc.member)
				require.NoError(t, err)
			}
			resp, err := NewIsFollowedService(ctx, nil).Run("2")
			require.NoError(t, err)
			require.NotNil(t, resp)
			require.Equal(t, tc.want, resp.IsFollowed)
		})
	}
}

func TestIsFollowedService_ReportsRedisError(t *testing.T) {
	ctx, mr := setupFollowRedis(t)
	mr.SetError("ERR membership lookup failed")
	_, err := NewIsFollowedService(ctx, nil).Run("2")
	require.Error(t, err, "a failed lookup must not be reported as not following")
}

func TestFollowService_RejectsDuplicateFollow(t *testing.T) {
	ctx, _ := setupFollowRedis(t)
	mock := setupFollowMySQL(t)
	service := NewFollowService(ctx, nil)
	req := &follow.FollowReq{TargetUser: 2, IsFollow: true}
	mock.ExpectExec("INSERT INTO `tb_follow`").WillReturnResult(sqlmock.NewResult(1, 1))
	_, err := service.Run(req)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	// The schema allows duplicate rows, so a second INSERT would also succeed.
	mock.ExpectExec("INSERT INTO `tb_follow`").WillReturnResult(sqlmock.NewResult(2, 1))
	_, err = service.Run(req)
	require.Error(t, err, "a second follow request should be rejected")
}

func TestFollowService_ReportsRedisWriteError(t *testing.T) {
	for _, command := range []string{"SADD", "SREM"} {
		t.Run(command, func(t *testing.T) {
			ctx, mr := setupFollowRedis(t)
			mock := setupFollowMySQL(t)
			if command == "SREM" {
				_, err := mr.SAdd(constants.FOLLOW_USER_KEY+"1", "2")
				require.NoError(t, err)
				mock.ExpectExec("DELETE FROM `tb_follow`").WillReturnResult(sqlmock.NewResult(0, 1))
			}
			var failed atomic.Bool
			mr.Server().SetPreHook(func(peer *server.Peer, cmd string, args ...string) bool {
				if !strings.EqualFold(cmd, command) {
					return false
				}
				failed.Store(true)
				peer.WriteError("ERR " + command + " failed")
				return true
			})

			req := &follow.FollowReq{TargetUser: 2, IsFollow: command == "SADD"}
			_, err := NewFollowService(ctx, nil).Run(req)
			require.True(t, failed.Load(), "expected the service to reach %s", command)
			require.NoError(t, mock.ExpectationsWereMet())
			require.Error(t, err, "%s failure must reach the caller", command)
		})
	}
}
