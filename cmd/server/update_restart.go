package main

import (
	"context"
	"fmt"
	"sync/atomic"

	"mqpay/api/internal/logger"
	"mqpay/api/internal/pkg/updater"
	"mqpay/api/internal/service"

	"go.uber.org/fx"
)

// updateRestartGate 面板在线更新的重启闸门：Apply/Rollback 置位后触发 fx 优雅停机，
// Run 返回后再按 supervisor 三分支分流（对齐重构融合 serve 层实现）。
type updateRestartGate struct {
	restarting   atomic.Bool
	supAtRestart atomic.Value // string
	upd          *service.UpdateService
	log          *logger.Logger
}

func wireUpdateRestart(sh fx.Shutdowner, upd *service.UpdateService, log *logger.Logger) *updateRestartGate {
	g := &updateRestartGate{upd: upd, log: log}
	upd.SetRestartFn(func() {
		g.supAtRestart.Store(upd.SupervisorKind()) // 停机前预取
		g.restarting.Store(true)
		go func() {
			_ = sh.Shutdown()
		}()
	})
	return g
}

// AfterRun fx.App.Run 返回后调用：仅更新重启路径进入三分支。
func (g *updateRestartGate) AfterRun() {
	if g == nil || !g.restarting.Load() {
		return
	}
	sup := "none"
	if v := g.supAtRestart.Load(); v != nil {
		if s, ok := v.(string); ok && s != "" {
			sup = s
		}
	}
	bin := ""
	if g.upd != nil {
		bin = g.upd.BinaryPath()
	}
	if err := restartAfterUpdate(bin, g.log, sup); err != nil {
		if g.log != nil {
			g.log.Error(context.Background(), "update.restart.failed", "err", err)
		}
		if g.upd != nil {
			g.upd.OnRestartFailed(err)
		}
	}
}

// restartAfterUpdate 更新后重启分流：仅 systemd 走 exit 0 交拉起；
// supervisord/宝塔/pm2/裸跑一律 exec 同进程替换（PID 不变，管理器零感知）。
func restartAfterUpdate(binPath string, log *logger.Logger, sup string) error {
	if binPath == "" {
		return fmt.Errorf("无法定位二进制路径")
	}
	if sup == "systemd" {
		if log != nil {
			log.Info(context.Background(), "update.restart.exit_to_supervisor", "supervisor", sup)
		}
		return nil
	}
	if log != nil {
		log.Info(context.Background(), "update.restart.exec_self", "supervisor", sup, "bin", binPath)
	}
	return updater.RestartSelf(binPath)
}
