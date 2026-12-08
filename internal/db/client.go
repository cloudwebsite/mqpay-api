package db

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mqpay/api/ent"
	"mqpay/api/internal/config"
	"mqpay/api/internal/logger"
	"mqpay/api/internal/snowflake"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	_ "github.com/go-sql-driver/mysql"
	_ "modernc.org/sqlite"
	"go.uber.org/fx"
)

// Client 统一 Ent + *sql.DB；按 DB_DRIVER 打开 MySQL 或 SQLite。
type Client struct {
	ent    *ent.Client
	db     *sql.DB
	driver string
}

func NewEntClient(lc fx.Lifecycle, cfg *config.Config, log *logger.Logger) (*Client, error) {
	if err := snowflake.Configure(cfg.Snowflake.NodeID); err != nil {
		return nil, err
	}

	driver := cfg.DBDriver()
	sqlDB, dialectName, err := openSQL(cfg, driver)
	if err != nil {
		return nil, err
	}

	drv := entsql.OpenDB(dialectName, sqlDB)
	entClient := ent.NewClient(ent.Driver(drv))
	c := &Client{ent: entClient, db: sqlDB, driver: driver}

		lc.Append(fx.Hook{
			OnStart: func(ctx context.Context) error {
				if driver == config.DBDriverMySQL {
					var ver string
					if err := c.db.QueryRowContext(ctx, "SELECT VERSION()").Scan(&ver); err != nil {
						return fmt.Errorf("mysql version: %w", err)
					}
					warn, err := CheckMySQLCompat(ver)
					if err != nil {
						return fmt.Errorf("mysql compat: %w", err)
					}
					log.Info(ctx, "mysql server", "version", ver)
					if warn != "" {
						log.Warn(ctx, "mysql compat warning", "detail", warn)
					}
				}
				log.Info(ctx, "running ent schema migrate",
					"driver", driver,
					"dialect", dialectName,
				)
				if err := c.ent.Schema.Create(ctx); err != nil {
					return fmt.Errorf("ent migrate: %w", err)
				}
				if err := applyPatches(ctx, c.db, driver); err != nil {
					return fmt.Errorf("%s patches: %w", driver, err)
				}
				// 注释同步仅为元数据，失败不得阻断启动（多版本 MySQL/MariaDB 易踩 DEFAULT/COMMENT 坑）
				if driver == config.DBDriverMySQL {
					if err := syncComments(ctx, c.db, cfg.MySQL.DBName); err != nil {
						log.Warn(ctx, "sync mysql comments incomplete", "error", err.Error())
					}
				}
				log.Info(ctx, "database connected and migrated", "driver", driver)
				return nil
			},
		OnStop: func(ctx context.Context) error {
			log.Info(ctx, "closing database", "driver", driver)
			return c.Close()
		},
	})
	return c, nil
}

func openSQL(cfg *config.Config, driver string) (*sql.DB, string, error) {
	switch driver {
	case config.DBDriverSQLite:
		path := strings.TrimSpace(cfg.SQLite.Path)
		if path == "" {
			path = "./data/app.db"
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Clean(path)), 0o755); err != nil {
			return nil, "", fmt.Errorf("mkdir sqlite dir: %w", err)
		}
		dsn := sqliteDSN(path)
		sqlDB, err := sql.Open("sqlite", dsn)
		if err != nil {
			return nil, "", fmt.Errorf("open sqlite: %w", err)
		}
		// SQLite 写并发弱：单连接 + WAL（DSN 已开 journal_mode）
		sqlDB.SetMaxOpenConns(1)
		sqlDB.SetMaxIdleConns(1)
		sqlDB.SetConnMaxLifetime(0)

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := sqlDB.PingContext(ctx); err != nil {
			_ = sqlDB.Close()
			return nil, "", fmt.Errorf("ping sqlite: %w", err)
		}
		return sqlDB, dialect.SQLite, nil

	case config.DBDriverMySQL:
		sqlDB, err := sql.Open("mysql", cfg.MySQL.DSN())
		if err != nil {
			return nil, "", fmt.Errorf("open mysql: %w", err)
		}
		sqlDB.SetMaxOpenConns(20)
		sqlDB.SetMaxIdleConns(5)
		sqlDB.SetConnMaxLifetime(time.Hour)

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := sqlDB.PingContext(ctx); err != nil {
			_ = sqlDB.Close()
			return nil, "", fmt.Errorf("ping mysql: %w", err)
		}
		return sqlDB, dialect.MySQL, nil

	default:
		return nil, "", fmt.Errorf("unsupported db driver %q (use mysql|sqlite)", driver)
	}
}

// sqliteDSN：纯 Go modernc；外键、busy_timeout、WAL。
func sqliteDSN(path string) string {
	abs := path
	if !filepath.IsAbs(path) {
		if a, err := filepath.Abs(path); err == nil {
			abs = a
		}
	}
	// Windows 路径用正斜杠，避免 file: URL 歧义
	abs = filepath.ToSlash(abs)
	return fmt.Sprintf(
		"file:%s?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)",
		abs,
	)
}

func (c *Client) Driver() string {
	if c == nil {
		return ""
	}
	return c.driver
}

func (c *Client) Ent() *ent.Client {
	if c == nil {
		return nil
	}
	return c.ent
}

func (c *Client) DB() *sql.DB {
	if c == nil {
		return nil
	}
	return c.db
}

func (c *Client) Close() error {
	if c == nil {
		return nil
	}
	var err error
	if c.ent != nil {
		err = c.ent.Close()
	}
	if c.db != nil {
		if e := c.db.Close(); e != nil && err == nil {
			err = e
		}
	}
	return err
}

func (c *Client) WithTx(ctx context.Context, fn func(tx *ent.Tx) error) error {
	tx, err := c.ent.Tx(ctx)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		if rerr := tx.Rollback(); rerr != nil {
			return fmt.Errorf("%w: rollback: %v", err, rerr)
		}
		return err
	}
	return tx.Commit()
}

	// applyPatches：按方言分支；MySQL 补 MODIFY，SQLite 跳过（Create 已建兼容列）。
	// 缺表/缺列等可忽略；其它错误仍返回（避免静默丢掉必要结构修补）。
	func applyPatches(ctx context.Context, sqlDB *sql.DB, driver string) error {
		if driver != config.DBDriverMySQL {
			return nil
		}
		stmts := []string{
			`ALTER TABLE payment_accounts MODIFY COLUMN app_conn_type VARCHAR(16) NULL COMMENT '连接类型：http/ws'`,
			`ALTER TABLE platform_settings MODIFY COLUMN value LONGTEXT NOT NULL COMMENT '配置值（可存 JSON）'`,
		}
		for _, s := range stmts {
			if _, err := sqlDB.ExecContext(ctx, s); err != nil {
				if isIgnorableMySQLDDLErr(err) {
					continue
				}
				// 1067 等与 COMMENT/DEFAULT 相关：结构已可用则不阻断启动
				msg := strings.ToLower(err.Error())
				if strings.Contains(msg, "error 1067") || strings.Contains(msg, "invalid default value") {
					continue
				}
				return err
			}
		}
		return nil
	}
