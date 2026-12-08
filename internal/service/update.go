package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"mqpay/api/internal/config"
	"mqpay/api/internal/db"
	"mqpay/api/internal/logger"
	"mqpay/api/internal/pkg/updater"
	"mqpay/api/internal/version"

	"go.uber.org/fx"
)

const (
	PhaseIdle        = "idle"
	PhaseChecking    = "checking"
	PhaseDownloading = "downloading"
	PhaseApplying    = "applying"
	PhaseRestarting  = "restarting"
	PhaseVerifying   = "verifying"
	PhaseRolledBack  = "rolled_back"
	PhaseFailed      = "failed"

	sourceConfigName = "update-source.json"
)

var ErrUpdateBusy = errors.New("update: 更新正在进行中")

type UpdateStatus struct {
	Phase          string                `json:"phase"`
	Current        string                `json:"current_version"`
	Target         string                `json:"target_version,omitempty"`
	Latest         string                `json:"latest_version,omitempty"`
	HasUpdate      bool                  `json:"has_update"`
	Notes          string                `json:"notes,omitempty"`
	Source         string                `json:"source,omitempty"`
	Mode           string                `json:"mode,omitempty"`
	Channel        string                `json:"channel,omitempty"`
	Err            string                `json:"error_message,omitempty"`
	Supervisor     string                `json:"supervisor"`
	Progress       int32                 `json:"progress_percent"`
	Busy           bool                  `json:"busy"`
	History        []updater.ReleaseNote `json:"history,omitempty"`
	CheckedAt      time.Time             `json:"checked_at,omitempty"`
	Prev           string                `json:"prev_version,omitempty"`
	RollbackReady  bool                  `json:"rollback_ready"`
}

type UpdateCheckResult struct {
	Current   string                `json:"current_version"`
	Latest    string                `json:"latest_version"`
	HasUpdate bool                  `json:"has_update"`
	Notes     string                `json:"notes"`
	Channel   string                `json:"channel"`
	Source    string                `json:"source"`
	History   []updater.ReleaseNote `json:"history,omitempty"`
}

type UpdateService struct {
	mu       sync.Mutex
	busy     bool
	checking bool
	st       UpdateStatus

	cfg       *config.Config
	db        *db.Client
	log       *logger.Logger
	binPath   string
	restartFn func()
}

func NewUpdateService(cfg *config.Config, db *db.Client, log *logger.Logger) *UpdateService {
	bin, _ := os.Executable()
	if bin != "" {
		bin, _ = filepath.EvalSymlinks(bin)
	}
	return &UpdateService{
		cfg: cfg, db: db, log: log, binPath: bin,
		st: UpdateStatus{Phase: PhaseIdle, Current: orDevVer(version.Version)},
	}
}

func orDevVer(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return "dev"
	}
	return v
}

// SetRestartFn serve 层注入重启回调（优雅停机 + 三分支；nil=禁用重启——测试态）。
func (s *UpdateService) SetRestartFn(f func()) { s.restartFn = f }

// BinaryPath 当前二进制绝对路径（供 serve 层重启分流）。
func (s *UpdateService) BinaryPath() string { return s.binPath }

// SupervisorKind 配置显式覆盖 > 自动探测（与 status 下发、重启分流共用口径）。
func (s *UpdateService) SupervisorKind() string {
	cfg := s.loadSourceConfig()
	switch cfg.Supervisor {
	case "systemd", "supervisord", "pm2", "none":
		return cfg.Supervisor
	}
	return updater.DetectSupervisor()
}

// OnRestartFailed 重启失败复位：新版本已落盘但进程未能重启——恢复 busy 允许重试，
// phase 转 failed 附手动指引。
func (s *UpdateService) OnRestartFailed(err error) {
	s.mu.Lock()
	s.busy = false
	s.st.Phase = PhaseFailed
	s.st.Err = fmt.Sprintf("重启失败（新版本已落盘，请手动重启服务生效）: %v", err)
	s.mu.Unlock()
}

func (s *UpdateService) sourceConfigPath() string {
	dir := "."
	if s.binPath != "" {
		dir = filepath.Dir(s.binPath)
	}
	return filepath.Join(dir, sourceConfigName)
}

func (s *UpdateService) defaultSourceConfig() updater.SourceConfig {
	return updater.SourceConfig{
		Mode: "auto", Repo: updater.DefaultRepo, Channel: "stable", Supervisor: "auto",
		Accels: append([]string(nil), updater.DefaultAccelerators...),
	}.Normalize()
}

func (s *UpdateService) loadSourceConfig() updater.SourceConfig {
	raw, err := os.ReadFile(s.sourceConfigPath())
	if err != nil {
		return s.defaultSourceConfig()
	}
	var cfg updater.SourceConfig
	if json.Unmarshal(raw, &cfg) != nil {
		return s.defaultSourceConfig()
	}
	if strings.TrimSpace(cfg.Supervisor) == "" {
		cfg.Supervisor = "auto"
	}
	return cfg.Normalize()
}

// GetSourceConfig 面板源配置（含默认值）。
func (s *UpdateService) GetSourceConfig() updater.SourceConfig {
	cfg := s.loadSourceConfig()
	if strings.TrimSpace(cfg.Supervisor) == "" {
		cfg.Supervisor = "auto"
	}
	return cfg
}

// SaveSourceConfig 持久化更新源配置到二进制同目录。
func (s *UpdateService) SaveSourceConfig(cfg updater.SourceConfig) (updater.SourceConfig, error) {
	cfg = cfg.Normalize()
	switch cfg.Supervisor {
	case "auto", "systemd", "supervisord", "pm2", "none", "":
	default:
		return cfg, fmt.Errorf("无效的 supervisor：%s", cfg.Supervisor)
	}
	if cfg.Supervisor == "" {
		cfg.Supervisor = "auto"
	}
	if cfg.Mode == "static" && strings.TrimSpace(cfg.StaticBase) == "" {
		return cfg, fmt.Errorf("静态源模式必须填写 static_base")
	}
	if cfg.Channel == "beta" && cfg.Mode == "accel" {
		return cfg, fmt.Errorf("加速镜像不支持 beta 通道")
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return cfg, err
	}
	if err := os.WriteFile(s.sourceConfigPath(), raw, 0o644); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func (s *UpdateService) rollbackReady() bool {
	if s.binPath == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(filepath.Dir(s.binPath), "mqpay-api.prev"))
	return err == nil
}

func (s *UpdateService) Snapshot(_ context.Context) UpdateStatus {
	s.mu.Lock()
	st := s.st
	busy := s.busy
	s.mu.Unlock()
	st.Current = orDevVer(version.Version)
	st.Busy = busy
	st.Supervisor = s.SupervisorKind()
	st.RollbackReady = s.rollbackReady()
	src := s.loadSourceConfig()
	if st.Mode == "" {
		st.Mode = src.Mode
	}
	if st.Channel == "" {
		st.Channel = src.Channel
	}
	if s.binPath != "" {
		if state, err := updater.LoadState(s.binPath); err == nil && state != nil {
			if !busy && st.Target == "" && state.ToVer != "" {
				st.Target = state.ToVer
			}
			if state.FromVer != "" {
				st.Prev = state.FromVer
			}
			if st.Phase == PhaseIdle {
				if state.Status == updater.StatePending {
					st.Phase = PhaseVerifying
				} else if state.RolledBack {
					st.Phase = PhaseRolledBack
					if st.Err == "" && state.Reason != "" {
						st.Err = state.Reason
					}
				}
			}
		}
	}
	return st
}

func (s *UpdateService) Check(ctx context.Context) (*UpdateCheckResult, error) {
	s.mu.Lock()
	if s.busy || s.checking || s.pendingTargetLocked() {
		s.mu.Unlock()
		return nil, ErrUpdateBusy
	}
	s.checking = true
	s.st.Phase = PhaseChecking
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.checking = false
		if s.st.Phase == PhaseChecking {
			s.st.Phase = PhaseIdle
		}
		s.mu.Unlock()
	}()

	pub, err := updater.PublicKey(updater.DefaultPublicKeyHex)
	if err != nil {
		return nil, err
	}
	cfg := s.loadSourceConfig()
	cli, outcome, err := updater.ResolveSource(ctx, cfg, 5*time.Second)
	if err != nil {
		s.fail(err)
		return nil, err
	}
	m, _, err := cli.FetchManifest(ctx, cfg.Channel, pub)
	if err != nil {
		s.fail(err)
		return nil, err
	}
	cur := orDevVer(version.Version)
	visible := updater.VisibleHistory(cur, m.Version, m.Channel, m.Notes, m.IssuedAt, m.History)
	visible = cli.FillRangeNotes(ctx, visible, pub)
	res := &UpdateCheckResult{
		Current: cur, Latest: m.Version,
		HasUpdate: updater.HasUpdate(m.Version, cur),
		Notes: m.Notes, Channel: m.Channel, Source: outcome.SourceDesc(),
		History: visible,
	}
	s.mu.Lock()
	s.st.HasUpdate, s.st.Notes, s.st.Latest = res.HasUpdate, res.Notes, res.Latest
	s.st.Source, s.st.Channel, s.st.Mode = res.Source, res.Channel, cfg.Mode
	s.st.CheckedAt = time.Now()
	s.st.History = res.History
	s.mu.Unlock()
	return res, nil
}

func (s *UpdateService) pendingTargetLocked() bool {
	if s.st.Phase == PhaseFailed || s.st.Phase == PhaseRolledBack {
		return false
	}
	if s.st.Target != "" && s.st.Target != orDevVer(version.Version) {
		return true
	}
	if s.binPath != "" {
		state, err := updater.LoadState(s.binPath)
		return err == nil && state.Status == updater.StatePending
	}
	return false
}

func (s *UpdateService) Apply(_ context.Context) error {
	s.mu.Lock()
	if s.busy || s.checking || s.st.Phase == PhaseChecking {
		s.mu.Unlock()
		return ErrUpdateBusy
	}
	s.busy = true
	s.st.Phase, s.st.Target, s.st.Err, s.st.Progress = PhaseChecking, "", "", 0
	s.mu.Unlock()
	go s.run()
	return nil
}

func (s *UpdateService) run() {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	fail := func(err error) {
		s.fail(err)
		s.mu.Lock()
		s.busy = false
		s.mu.Unlock()
	}

	pub, err := updater.PublicKey(updater.DefaultPublicKeyHex)
	if err != nil {
		fail(err)
		return
	}
	cfg := s.loadSourceConfig()
	cli, outcome, err := updater.ResolveSource(ctx, cfg, 5*time.Second)
	if err != nil {
		fail(err)
		return
	}
	m, _, err := cli.FetchManifest(ctx, cfg.Channel, pub)
	if err != nil {
		fail(err)
		return
	}
	cur := orDevVer(version.Version)
	if !updater.HasUpdate(m.Version, cur) {
		fail(fmt.Errorf("已是最新或目标版本不可用（%s → %s）", cur, m.Version))
		return
	}
	s.mu.Lock()
	s.st.Target = m.Version
	s.mu.Unlock()

	asset := "mqpay-api-" + runtime.GOOS + "-" + runtime.GOARCH
	var size int64
	for _, f := range m.Files {
		if f.Name == asset {
			size = f.Size
		}
	}
	if s.binPath == "" {
		fail(errors.New("无法定位当前二进制"))
		return
	}
	if err := updater.CheckDiskSpace(filepath.Dir(s.binPath), size+64<<20); err != nil {
		fail(err)
		return
	}

	s.mu.Lock()
	s.st.Phase, s.st.Progress, s.st.Source, s.st.Mode = PhaseDownloading, 0, outcome.SourceDesc(), cfg.Mode
	s.mu.Unlock()
	newPath := filepath.Join(filepath.Dir(s.binPath), "mqpay-api.new")
	f, err := os.Create(newPath)
	if err != nil {
		fail(err)
		return
	}
	err = cli.DownloadAsset(ctx, m, asset, f, func(received, total int64) {
		if total <= 0 {
			return
		}
		s.mu.Lock()
		s.st.Progress = int32(received * 100 / total)
		s.mu.Unlock()
	})
	_ = f.Close()
	if err != nil {
		_ = os.Remove(newPath)
		fail(err)
		return
	}

	s.mu.Lock()
	s.st.Phase, s.st.Progress = PhaseApplying, 100
	s.mu.Unlock()
	if err := updater.ApplyFile(s.binPath, cur, m.Version, newPath); err != nil {
		_ = os.Remove(newPath)
		fail(err)
		return
	}
	s.mu.Lock()
	s.st.Latest = m.Version
	s.st.Target = m.Version
	s.st.Source = outcome.SourceDesc()
	s.st.Phase = PhaseRestarting
	s.st.Progress = 100
	s.mu.Unlock()

	if s.restartFn != nil {
		s.restartFn()
		return
	}
	fail(errors.New("updater: 重启回调未注入——请手动重启服务进程"))
}

func (s *UpdateService) Rollback(_ context.Context) error {
	s.mu.Lock()
	if s.busy || s.checking || s.st.Phase == PhaseChecking {
		s.mu.Unlock()
		return ErrUpdateBusy
	}
	s.mu.Unlock()
	if s.binPath == "" {
		return errors.New("update: 无法定位当前二进制")
	}
	if err := updater.Rollback(s.binPath, "管理员在面板手动回滚"); err != nil {
		return err
	}
	s.setPhase(PhaseRestarting)
	if s.restartFn != nil {
		go s.restartFn()
	}
	return nil
}

func (s *UpdateService) setPhase(p string) {
	s.mu.Lock()
	s.st.Phase = p
	if p == PhaseIdle {
		s.st.Err = ""
	}
	s.mu.Unlock()
}

func (s *UpdateService) fail(err error) {
	s.mu.Lock()
	s.st.Phase, s.st.Err = PhaseFailed, err.Error()
	s.mu.Unlock()
}

// RegisterUpdateBootHooks 启动时：pending 健康门 / 待装补完。
func RegisterUpdateBootHooks(lc fx.Lifecycle, upd *UpdateService, inst *InstallService, log *logger.Logger) {
	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			if err := inst.CompletePendingInstall(ctx); err != nil && log != nil {
				log.Error(ctx, "pending install failed", "err", err)
			}
			if upd.binPath == "" {
				return nil
			}
			state, err := updater.LoadState(upd.binPath)
			if err != nil || state.Status != updater.StatePending {
				return nil
			}
			go func() {
				hctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
				defer cancel()
				url := "http://127.0.0.1" + normalizeAddr(upd.cfg.Server.Address) + "/healthz"
				if err := updater.HealthGate(hctx, url, upd.binPath, 90*time.Second); err != nil {
					_ = updater.Rollback(upd.binPath, "新版本健康检查失败，已回滚")
					if upd.restartFn != nil {
						upd.restartFn()
						return
					}
					if log != nil {
						log.Error(context.Background(), "update healthgate rollback needs manual restart", "err", err)
					}
				}
			}()
			return nil
		},
	})
}

func normalizeAddr(addr string) string {
	addr = strings.TrimSpace(addr)
	if strings.HasPrefix(addr, ":") {
		return addr
	}
	if i := strings.LastIndex(addr, ":"); i >= 0 {
		return addr[i:]
	}
	return ":8088"
}
