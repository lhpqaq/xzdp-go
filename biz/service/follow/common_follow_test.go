package follow

import (
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"

	"xzdp/biz/model/user"
	"xzdp/biz/pkg/constants"
)

func TestCommonFollowService_Run(t *testing.T) {
	const query = "SELECT .* FROM `tb_user` WHERE id in"

	t.Run("shared_user", func(t *testing.T) {
		ctx, mr := setupFollowRedis(t)
		mock := setupFollowMySQL(t)
		_, err := mr.SAdd(constants.FOLLOW_USER_KEY+"1", "2", "3")
		require.NoError(t, err)
		_, err = mr.SAdd(constants.FOLLOW_USER_KEY+"2", "1", "3")
		require.NoError(t, err)
		mock.ExpectQuery(query).WithArgs("3").WillReturnRows(
			sqlmock.NewRows([]string{"id", "nick_name", "icon"}).AddRow(3, "Alice", "alice.jpg"),
		)

		resp, err := NewCommonFollowService(ctx, nil).Run("2")
		require.NoError(t, err)
		require.NoError(t, mock.ExpectationsWereMet())
		require.NotNil(t, resp)
		require.Equal(t, []*user.UserDTO{
			{ID: 3, NickName: "Alice", Icon: "alice.jpg"},
		}, resp.CommonFollows)
	})

	t.Run("no_common_follows", func(t *testing.T) {
		ctx, mr := setupFollowRedis(t)
		setupFollowMySQL(t) // Any query would return an unexpected SQL error.
		_, err := mr.SAdd(constants.FOLLOW_USER_KEY+"1", "3")
		require.NoError(t, err)
		_, err = mr.SAdd(constants.FOLLOW_USER_KEY+"2", "4")
		require.NoError(t, err)

		resp, err := NewCommonFollowService(ctx, nil).Run("2")
		require.NoError(t, err)
		require.NotNil(t, resp)
		require.Equal(t, []*user.UserDTO{}, resp.CommonFollows)
	})

	t.Run("redis_error", func(t *testing.T) {
		ctx, mr := setupFollowRedis(t)
		mr.SetError("ERR intersection failed")

		_, err := NewCommonFollowService(ctx, nil).Run("2")
		require.ErrorContains(t, err, "intersection failed")
	})

	t.Run("mysql_error", func(t *testing.T) {
		ctx, mr := setupFollowRedis(t)
		mock := setupFollowMySQL(t)
		_, err := mr.SAdd(constants.FOLLOW_USER_KEY+"1", "3")
		require.NoError(t, err)
		_, err = mr.SAdd(constants.FOLLOW_USER_KEY+"2", "3")
		require.NoError(t, err)
		mock.ExpectQuery(query).WithArgs("3").WillReturnError(errors.New("user query failed"))

		_, err = NewCommonFollowService(ctx, nil).Run("2")
		require.NoError(t, mock.ExpectationsWereMet())
		require.Error(t, err)
	})
}
