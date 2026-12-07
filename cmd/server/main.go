package main

import (
	"fmt"
	"os"

	"mqpay/api/internal/admin"
	"mqpay/api/internal/api"
	v1 "mqpay/api/internal/api/v1"
	"mqpay/api/internal/config"
	"mqpay/api/internal/console"
	"mqpay/api/internal/db"
	"mqpay/api/internal/logger"
	"mqpay/api/internal/mailer"
	"mqpay/api/internal/pkg/secretbox"
	"mqpay/api/internal/runtimeconfig"
	"mqpay/api/internal/service"
	"mqpay/api/internal/timezone"
	"mqpay/api/internal/webembed"

	"go.uber.org/fx"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "self-update":
			if err := runSelfUpdate(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		}
	}

	timezone.Init()
	var restartGate *updateRestartGate
	app := fx.New(
		fx.Provide(
			config.NewConfig,
			logger.NewLogger,
			db.NewEntClient,
			webembed.NewBundles,
			admin.NewTokenManager,
			console.NewTokenManager,
			runtimeconfig.NewRuntimeConfig,
			mailer.NewMailer,
			newSecretVault,

			service.NewAdminAuthService,
			service.NewUserAdminService,
			service.NewAccountService,
			service.NewBotNotifyService,
			service.NewHeartbeatWatchService,
			service.NewPlatformService,
			service.NewComplianceService,
			service.NewRechargeService,
			service.NewOrderService,
			service.NewNotifyService,
			service.NewAppPushService,
			service.NewManualService,
			service.NewConsoleAuthService,
			service.NewConsoleMerchantService,
			service.NewInstallService,
			service.NewUpdateService,

			v1.NewHealthHandler,
			v1.NewAdminAuthHandler,
			v1.NewAdminUserHandler,
			v1.NewAdminPlatformHandler,
			v1.NewAdminComplianceHandler,
			v1.NewAppMatchRulesHandler,
			v1.NewOpenOrderHandler,
			v1.NewEpayCompatHandler,
			v1.NewPublicCheckoutHandler,
			v1.NewPublicDemoHandler,
			v1.NewPublicCaptchaHandler,
			v1.NewPublicAlipayNotifyHandler,
			v1.NewAppPushHandler,
			v1.NewManualHandler,
			v1.NewConsoleAuthHandler,
			v1.NewConsoleMerchantHandler,
			v1.NewConsoleRechargeHandler,
			v1.NewNotifyJobHandler,
			v1.NewExportHandler,
			v1.NewOpsHandler,
			v1.NewInstallHandler,
			v1.NewUpdateHandler,
			api.NewRouter,
		),
		fx.Invoke(runtimeconfig.Bootstrap),
		fx.Invoke(service.RegisterHeartbeatWatch),
		fx.Invoke(service.RegisterNotifyWorker),
		fx.Invoke(service.RegisterAmountLockCleanup),
		fx.Invoke(service.RegisterUpdateBootHooks),
		fx.Invoke(api.StartServer),
		// 在线更新重启：注入 Shutdowner，Run 返回后走三分支（systemd exit / 其余 exec）
		fx.Invoke(func(sh fx.Shutdowner, upd *service.UpdateService, log *logger.Logger) {
			restartGate = wireUpdateRestart(sh, upd, log)
		}),
	)
	app.Run()
	restartGate.AfterRun()
}

func newSecretVault(cfg *config.Config) (*secretbox.Vault, error) {
	return secretbox.New(cfg.Security.MasterKey)
}
