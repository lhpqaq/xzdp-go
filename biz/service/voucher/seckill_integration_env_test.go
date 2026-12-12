package voucher

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"xzdp/biz/dal/mysql"
	"xzdp/biz/dal/redis"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/go-redis/redis/v8"
	"github.com/go-redsync/redsync/v4"
	redsyncgoredis "github.com/go-redsync/redsync/v4/redis/goredis/v8"
	mysqldriver "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

const seckillSQLFixture = "../../../resources/xzdp.sql"

func setupSeckillIntegration(t *testing.T) *gorm.DB {
	t.Helper()

	if testing.Short() {
		t.Skip("skipping the MySQL integration test in short mode")
	}
	dsn := setupSeckillMySQL(t)
	db, err := gorm.Open(mysqldriver.Open(dsn), &gorm.Config{
		SkipDefaultTransaction: true,
		NamingStrategy: schema.NamingStrategy{
			SingularTable: true,
			TablePrefix:   "tb_",
		},
	})
	if err != nil {
		t.Fatalf("connect to test MySQL: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })

	// Match the MySQL initialization used by the application for order timestamps.
	err = db.Callback().Create().Before("gorm:create").Register("test_order_timestamps", func(db *gorm.DB) {
		now := time.Now().Format("2006-01-02 15:04:05")
		db.Statement.SetColumn("CreateTime", now)
		db.Statement.SetColumn("UpdateTime", now)
	})
	if err != nil {
		t.Fatalf("register order timestamps: %v", err)
	}

	previousDB := mysql.DB
	mysql.DB = db
	t.Cleanup(func() { mysql.DB = previousDB })

	server := miniredis.RunT(t)
	client := goredis.NewClient(&goredis.Options{Addr: server.Addr()})
	previousRedis := redis.RedisClient
	previousRedsync := redis.RedsyncClient
	redis.RedisClient = client
	redis.RedsyncClient = redsync.New(redsyncgoredis.NewPool(client))
	t.Cleanup(func() {
		redis.RedisClient = previousRedis
		redis.RedsyncClient = previousRedsync
		client.Close()
	})

	return db
}

func setupSeckillMySQL(t *testing.T) string {
	t.Helper()

	if os.Getenv("GITHUB_ACTIONS") == "true" && os.Getenv("RUNNER_ENVIRONMENT") == "github-hosted" &&
		os.Getenv("MYSQL_HOST") == "127.0.0.1" {
		return createSeckillCITestDatabase(t)
	}
	return startSeckillTestMySQL(t)
}

func createSeckillCITestDatabase(t *testing.T) string {
	t.Helper()

	const host = "127.0.0.1"
	port, user, password := os.Getenv("MYSQL_PORT"), os.Getenv("MYSQL_USER"), os.Getenv("MYSQL_PASSWORD")
	if port == "" || user == "" || password == "" {
		t.Fatal("CI MySQL requires MYSQL_PORT, MYSQL_USER, and MYSQL_PASSWORD")
	}
	fixture, err := os.ReadFile(seckillSQLFixture)
	if err != nil {
		t.Fatalf("read MySQL fixture: %v", err)
	}
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		t.Fatalf("generate CI test database name: %v", err)
	}
	database := fmt.Sprintf("xzdp_seckill_test_%x", suffix)

	runMySQL := func(sql []byte) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "mysql", "-h", host, "-P", port, "-u", user)
		cmd.Env = append(os.Environ(), "MYSQL_PWD="+password)
		cmd.Stdin = bytes.NewReader(sql)
		return cmd.CombinedOutput()
	}

	// The CI MySQL service already contains xzdp. Give each test its own schema.
	if output, err := runMySQL([]byte("CREATE DATABASE " + database + " CHARACTER SET utf8mb4;")); err != nil {
		t.Fatalf("create CI test database: %v %s", err, strings.TrimSpace(string(output)))
	}
	t.Cleanup(func() {
		if output, err := runMySQL([]byte("DROP DATABASE " + database + ";")); err != nil {
			t.Errorf("drop CI test database: %v %s", err, strings.TrimSpace(string(output)))
		}
	})
	if output, err := runMySQL(append([]byte("USE "+database+";\n"), fixture...)); err != nil {
		t.Fatalf("import CI test database fixture: %v %s", err, strings.TrimSpace(string(output)))
	}
	return seckillMySQLDSN(host+":"+port, user, password, database)
}

func startSeckillTestMySQL(t *testing.T) string {
	t.Helper()

	probeCtx, cancelProbe := context.WithTimeout(context.Background(), 5*time.Second)
	output, err := exec.CommandContext(probeCtx, "docker", "version", "--format", "{{.Server.Version}}").CombinedOutput()
	cancelProbe()
	if err != nil {
		t.Skipf("MySQL integration test requires Docker: %v %s", err, strings.TrimSpace(string(output)))
	}

	schemaPath, err := filepath.Abs(seckillSQLFixture)
	if err != nil {
		t.Fatalf("resolve MySQL schema path: %v", err)
	}
	var randomBytes [24]byte
	if _, err := rand.Read(randomBytes[:]); err != nil {
		t.Fatalf("generate test MySQL credentials: %v", err)
	}
	name := fmt.Sprintf("xzdp-seckill-test-%x", randomBytes[:8])
	password := fmt.Sprintf("%x", randomBytes[8:])

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		output, err := exec.CommandContext(ctx, "docker", "stop", "--time", "2", name).CombinedOutput()
		if err != nil && !strings.Contains(string(output), "No such container") {
			t.Errorf("stop test MySQL: %v %s", err, strings.TrimSpace(string(output)))
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	output, err = exec.CommandContext(ctx, "docker", "run", "--detach", "--rm",
		"--name", name,
		"--publish", "127.0.0.1::3306",
		"--mount", "type=bind,source="+schemaPath+",target=/docker-entrypoint-initdb.d/01-xzdp.sql,readonly",
		"--env", "MYSQL_DATABASE=xzdp",
		"--env", "MYSQL_USER=xzdp",
		"--env", "MYSQL_PASSWORD="+password,
		"--env", "MYSQL_ROOT_PASSWORD=root-"+password,
		"mysql:8.4",
	).CombinedOutput()
	if err != nil {
		t.Fatalf("start test MySQL: %v %s", err, strings.TrimSpace(string(output)))
	}

	output, err = exec.CommandContext(ctx, "docker", "port", name, "3306/tcp").CombinedOutput()
	if err != nil {
		t.Fatalf("find test MySQL port: %v %s", err, strings.TrimSpace(string(output)))
	}
	address := strings.TrimSpace(string(output))
	waitForSeckillTestMySQL(t, name, password)
	return seckillMySQLDSN(address, "xzdp", password, "xzdp")
}

func seckillMySQLDSN(address, user, password, database string) string {
	// Run currently expects activity timestamps with a +08:00 suffix.
	return fmt.Sprintf("%s:%s@tcp(%s)/%s?parseTime=true&loc=Asia%%2FShanghai", user, password, address, database)
}

func waitForSeckillTestMySQL(t *testing.T, name, password string) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		output, err := exec.CommandContext(ctx, "docker", "exec", "--env", "MYSQL_PWD="+password, name,
			"mysql", "--protocol=TCP", "--host=127.0.0.1", "--user=xzdp", "--database=xzdp",
			"--execute=SELECT id FROM tb_voucher_order LIMIT 0",
		).CombinedOutput()
		if err == nil {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("test MySQL did not initialize within 45 seconds: %v %s", err, strings.TrimSpace(string(output)))
		case <-ticker.C:
		}
	}
}
