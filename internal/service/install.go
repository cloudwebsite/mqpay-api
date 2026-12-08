package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mqpay/api/ent"
	"mqpay/api/ent/platformsetting"
	"mqpay/api/internal/config"
	"mqpay/api/internal/db"
	"mqpay/api/internal/runtimeconfig"
	"mqpay/api/internal/snowflake"
	"mqpay/api/internal/version"

	_ "github.com/go-sql-driver/mysql"
)

const (
	SettingOpsInstalledAt = "ops.installed_at"
	pendingInstallFile    = ".mqpay-pending-install.json"
)

// InstallService Web /install 向导。
type InstallService struct {
	db  *db.Client
	cfg *config.Config
	rt  *runtimeconfig.RuntimeConfig
	auth *AdminAuthService
}

func NewInstallService(db *db.Client, cfg *config.Config, rt *runtimeconfig.RuntimeConfig, auth *AdminAuthService) *InstallService {
	return &InstallService{db: db, cfg: cfg, rt: rt, auth: auth}
}

type InstallStatus struct {
	Installed       bool   `json:"installed"`
	Dialect         string `json:"dialect"`
	Version         string `json:"version"`
	DatabaseOK      bool   `json:"database_ok"`
	MigrationsOK    bool   `json:"migrations_ok"`
	InstalledAt     string `json:"installed_at,omitempty"`
	RestartRequired bool   `json:"restart_required"`
	AdminBasePath   string `json:"admin_base_path"`
}

func (s *InstallService) Status(ctx context.Context) (*InstallStatus, error) {
		adminBase := s.cfg.Web.AdminBasePath
		if s.rt != nil {
			adminBase = s.rt.AdminBasePath()
		}
		st := &InstallStatus{
			Dialect:       s.cfg.DBDriver(),
			Version:       version.Version,
			MigrationsOK:  true,
			AdminBasePath: adminBase,
		}
	if s.db != nil && s.db.DB() != nil {
		st.DatabaseOK = s.db.DB().Ping() == nil
	}
	at, err := s.installedAt(ctx)
	if err != nil {
		return nil, err
	}
	if at != "" {
		st.Installed = true
		st.InstalledAt = at
		return st, nil
	}
	// 兼容：仅有管理员、尚未写 installed_at 也视为已装
	needed, err := s.auth.NeedsSetup(ctx)
	if err != nil {
		return nil, err
	}
	st.Installed = !needed
	return st, nil
}

func (s *InstallService) installedAt(ctx context.Context) (string, error) {
	row, err := s.db.Ent().PlatformSetting.Query().
		Where(platformsetting.KeyEQ(SettingOpsInstalledAt)).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return "", nil
		}
		return "", err
	}
	return strings.TrimSpace(row.Value), nil
}

func (s *InstallService) markInstalled(ctx context.Context) error {
	val := time.Now().UTC().Format(time.RFC3339)
	row, err := s.db.Ent().PlatformSetting.Query().
		Where(platformsetting.KeyEQ(SettingOpsInstalledAt)).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			id, err := snowflake.NextID()
			if err != nil {
				return err
			}
			_, err = s.db.Ent().PlatformSetting.Create().
				SetID(id).
				SetKey(SettingOpsInstalledAt).
				SetValue(val).
				Save(ctx)
			return err
		}
		return err
	}
	_, err = s.db.Ent().PlatformSetting.UpdateOneID(row.ID).SetValue(val).Save(ctx)
	return err
}

type InstallInput struct {
	AdminUsername string `json:"admin_username"`
	AdminPassword string `json:"admin_password"`
	AdminName     string `json:"admin_name"`
	SiteURL       string `json:"site_url"`
	Dialect       string `json:"dialect"` // sqlite | mysql
	DBHost        string `json:"db_host"`
	DBPort        int    `json:"db_port"`
	DBUser        string `json:"db_user"`
	DBPassword    string `json:"db_password"`
	DBName        string `json:"db_name"`
	SQLitePath    string `json:"sqlite_path"`
}

type TestConnResult struct {
	OK            bool   `json:"ok"`
	Message       string `json:"message"`
	ServerVersion string `json:"server_version,omitempty"`
}

func (s *InstallService) TestConnection(ctx context.Context, in InstallInput) (*TestConnResult, error) {
	st, err := s.Status(ctx)
	if err != nil {
		return nil, err
	}
	if st.Installed {
		return nil, ErrConflict
	}
	d := strings.ToLower(strings.TrimSpace(in.Dialect))
	if d == "" {
		d = config.DBDriverSQLite
	}
	switch d {
	case config.DBDriverSQLite, "sqlite3":
		path := strings.TrimSpace(in.SQLitePath)
		if path == "" {
			path = "./data/app.db"
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Clean(path)), 0o755); err != nil {
			return &TestConnResult{OK: false, Message: err.Error()}, nil
		}
		return &TestConnResult{OK: true, Message: "SQLite 路径可用"}, nil
	case config.DBDriverMySQL:
		info, err := pingMySQL(ctx, in)
		if err != nil {
			return &TestConnResult{OK: false, Message: err.Error(), ServerVersion: info.Version}, nil
		}
		msg := "连接成功"
		if info.Version != "" {
			msg += "，服务器版本：" + info.Version
		}
		if info.Warning != "" {
			msg += "\n" + info.Warning
		}
		return &TestConnResult{OK: true, Message: msg, ServerVersion: info.Version}, nil
	default:
		return &TestConnResult{OK: false, Message: "dialect 仅支持 sqlite|mysql"}, nil
	}
}

type mysqlPingInfo struct {
	Version string
	Warning string
}

func pingMySQL(ctx context.Context, in InstallInput) (mysqlPingInfo, error) {
	var info mysqlPingInfo
	host := strings.TrimSpace(in.DBHost)
	if host == "" {
		host = "127.0.0.1"
	}
	port := in.DBPort
	if port <= 0 {
		port = 3306
	}
	user := strings.TrimSpace(in.DBUser)
	if user == "" {
		return info, fmt.Errorf("缺少 db_user")
	}
	name := strings.TrimSpace(in.DBName)
	if name == "" {
		return info, fmt.Errorf("缺少 db_name")
	}
	// 先连无库，尝试建库
	rootDSN := fmt.Sprintf("%s:%s@tcp(%s:%d)/?parseTime=true&charset=utf8mb4",
		user, in.DBPassword, host, port)
	sqlDB, err := sql.Open("mysql", rootDSN)
	if err != nil {
		return info, err
	}
	defer sqlDB.Close()
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := sqlDB.PingContext(cctx); err != nil {
		return info, err
	}
	if err := sqlDB.QueryRowContext(cctx, "SELECT VERSION()").Scan(&info.Version); err != nil {
		return info, fmt.Errorf("读取 VERSION(): %w", err)
	}
	warn, err := db.CheckMySQLCompat(info.Version)
	if err != nil {
		return info, err
	}
	info.Warning = warn
	_, err = sqlDB.ExecContext(cctx, "CREATE DATABASE IF NOT EXISTS `"+strings.ReplaceAll(name, "`", "")+"` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci")
	if err != nil {
		return info, err
	}
	dbDSN := fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?parseTime=true&charset=utf8mb4",
		user, in.DBPassword, host, port, name)
	db2, err := sql.Open("mysql", dbDSN)
	if err != nil {
		return info, err
	}
	defer db2.Close()
	if err := db2.PingContext(cctx); err != nil {
		return info, err
	}
	return info, nil
}

type InstallResult struct {
	*InstallStatus
}

func (s *InstallService) Perform(ctx context.Context, in InstallInput) (*InstallResult, error) {
	st, err := s.Status(ctx)
	if err != nil {
		return nil, err
	}
	if st.Installed {
		return nil, ErrConflict
	}
	if len(in.AdminPassword) < 8 || strings.TrimSpace(in.AdminUsername) == "" {
		return nil, ErrInvalid
	}

	d := strings.ToLower(strings.TrimSpace(in.Dialect))
	if d == "" {
		d = s.cfg.DBDriver()
	}
	cur := s.cfg.DBDriver()
	needSwitch := false
	switch d {
	case config.DBDriverSQLite, "sqlite3":
		d = config.DBDriverSQLite
		if cur != config.DBDriverSQLite {
			needSwitch = true
		}
	case config.DBDriverMySQL:
		if cur != config.DBDriverMySQL {
			needSwitch = true
		} else {
			// 同为 mysql 但库名/主机不同也切
			if hostDiff(in, s.cfg) {
				needSwitch = true
			}
		}
	default:
		return nil, fmt.Errorf("%w: dialect", ErrInvalid)
	}

		if needSwitch {
			if d == config.DBDriverMySQL {
				if _, err := pingMySQL(ctx, in); err != nil {
					return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
				}
			}
		if err := writeEnvSwitch(in, d); err != nil {
			return nil, err
		}
		if err := writePendingInstall(in); err != nil {
			return nil, err
		}
		scheduleSelfRestart(800 * time.Millisecond)
		out, _ := s.Status(ctx)
		out.RestartRequired = true
		out.Dialect = d
		return &InstallResult{InstallStatus: out}, nil
	}

	if err := s.finishInstall(ctx, in); err != nil {
		return nil, err
	}
	out, err := s.Status(ctx)
	if err != nil {
		return nil, err
	}
	return &InstallResult{InstallStatus: out}, nil
}

func hostDiff(in InstallInput, cfg *config.Config) bool {
	host := strings.TrimSpace(in.DBHost)
	if host == "" {
		host = "127.0.0.1"
	}
	port := in.DBPort
	if port <= 0 {
		port = 3306
	}
	name := strings.TrimSpace(in.DBName)
	return host != cfg.MySQL.Host || port != cfg.MySQL.Port || name != cfg.MySQL.DBName ||
		strings.TrimSpace(in.DBUser) != cfg.MySQL.User
}

func (s *InstallService) finishInstall(ctx context.Context, in InstallInput) error {
	if _, err := s.auth.Setup(ctx, SetupAdminInput{
		Username: in.AdminUsername,
		Password: in.AdminPassword,
		Name:     in.AdminName,
	}); err != nil && err != ErrConflict {
		return err
	}
	if err := s.markInstalled(ctx); err != nil {
		return err
	}
	site := strings.TrimSpace(in.SiteURL)
	if site != "" && s.rt != nil {
		patch := runtimeconfig.RuntimeConfigPatch{}
		patch.Pay = &struct {
			PublicBaseURL  *string `json:"public_base_url"`
			LockTTLSeconds *int64  `json:"lock_ttl_seconds"`
		}{PublicBaseURL: &site}
		_, _ = s.rt.Update(ctx, patch)
	}
	return nil
}

// CompletePendingInstall 启动时：若存在待装凭据且尚未安装，补完管理员。
func (s *InstallService) CompletePendingInstall(ctx context.Context) error {
	st, err := s.Status(ctx)
	if err != nil || st.Installed {
		return err
	}
	raw, err := os.ReadFile(pendingInstallFile)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var in InstallInput
	if err := json.Unmarshal(raw, &in); err != nil {
		return err
	}
	if err := s.finishInstall(ctx, in); err != nil {
		return err
	}
	_ = os.Remove(pendingInstallFile)
	return nil
}

func writePendingInstall(in InstallInput) error {
	b, err := json.MarshalIndent(in, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(pendingInstallFile, b, 0o600)
}

func writeEnvSwitch(in InstallInput, dialect string) error {
	path := ".env"
	m := map[string]string{}
	if b, err := os.ReadFile(path); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") || !strings.Contains(line, "=") {
				continue
			}
			k, v, _ := strings.Cut(line, "=")
			m[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	m["DB_DRIVER"] = dialect
	if dialect == config.DBDriverSQLite {
		pathSQL := strings.TrimSpace(in.SQLitePath)
		if pathSQL == "" {
			pathSQL = "./data/app.db"
		}
		m["DB_SQLITE_PATH"] = pathSQL
	} else {
		host := strings.TrimSpace(in.DBHost)
		if host == "" {
			host = "127.0.0.1"
		}
		port := in.DBPort
		if port <= 0 {
			port = 3306
		}
		m["MYSQL_HOST"] = host
		m["MYSQL_PORT"] = fmt.Sprintf("%d", port)
		m["MYSQL_USER"] = strings.TrimSpace(in.DBUser)
		m["MYSQL_PASSWORD"] = in.DBPassword
		m["MYSQL_DBNAME"] = strings.TrimSpace(in.DBName)
	}
	if u := strings.TrimSpace(in.SiteURL); u != "" {
		m["PAY_PUBLIC_BASE_URL"] = u
	}
	var b strings.Builder
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	// 稳定顺序：简单字母序
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	for _, k := range keys {
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(m[k])
		b.WriteByte('\n')
	}
	return os.WriteFile(path, []byte(b.String()), 0o600)
}

func scheduleSelfRestart(delay time.Duration) {
	go func() {
		time.Sleep(delay)
		exe, err := os.Executable()
		if err != nil {
			os.Exit(0)
			return
		}
		proc, err := os.StartProcess(exe, os.Args, &os.ProcAttr{
			Files: []*os.File{os.Stdin, os.Stdout, os.Stderr},
		})
		if err == nil && proc != nil {
			_ = proc.Release()
		}
		os.Exit(0)
	}()
}
