package main

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"mqpay/api/internal/pkg/updater"
	"mqpay/api/internal/version"
)

func runSelfUpdate(args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "genkey":
			return runGenKey()
		case "sign":
			return runSign(args[1:])
		}
	}

	fs := flag.NewFlagSet("self-update", flag.ExitOnError)
	check := fs.Bool("check", false, "只检查更新不执行（输出 JSON）")
	rollback := fs.Bool("rollback", false, "回滚到上一版本（mqpay-api.prev）")
	source := fs.String("source", "auto", "更新源 auto|github|accel|static")
	repo := fs.String("repo", updater.DefaultRepo, "发行仓库 owner/repo")
	accel := fs.String("accel", "", "加速前缀（逗号分隔；缺省内置列表）")
	base := fs.String("base", "", "静态源基址（source=static 必填）")
	channel := fs.String("channel", "stable", "更新通道 stable|beta")
	pubkeyHex := fs.String("pubkey", "", "更新公钥 hex（空=编译默认）")
	yes := fs.Bool("y", false, "跳过确认（非 TTY 必须显式指定）")
	if err := fs.Parse(args); err != nil {
		return err
	}

	binPath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("self-update: 定位当前二进制失败: %w", err)
	}
	binPath, _ = filepath.EvalSymlinks(binPath)

	if *rollback {
		if err := updater.Rollback(binPath, "命令行 self-update -rollback"); err != nil {
			return fmt.Errorf("self-update: 回滚失败: %w", err)
		}
		fmt.Println("已回滚到上一版本；请重启进程守护中的 mqpay-api 服务")
		return nil
	}

	pubHex := strings.TrimSpace(*pubkeyHex)
	if pubHex == "" {
		pubHex = updater.DefaultPublicKeyHex
	}
	pub, err := updater.PublicKey(pubHex)
	if err != nil {
		return fmt.Errorf("self-update: %v（用 -pubkey 或 ldflags 注入）", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cfg := updater.SourceConfig{
		Mode: *source, Repo: *repo, StaticBase: *base, Channel: *channel,
	}
	if v := strings.TrimSpace(*accel); v != "" {
		cfg.Accels = strings.Split(v, ",")
	}
	cli, outcome, err := updater.ResolveSource(ctx, cfg, 5*time.Second)
	if err != nil {
		return fmt.Errorf("self-update: %w", err)
	}
	m, manifestURL, err := cli.FetchManifest(ctx, *channel, pub)
	if err != nil {
		return fmt.Errorf("self-update: %w（源 %s）", err, outcome.SourceDesc())
	}

	cur := orDev(version.Version)
	if *check {
		out, err := json.MarshalIndent(map[string]any{
			"current": cur, "latest": m.Version,
			"channel": m.Channel, "notes": m.Notes, "manifest": manifestURL,
			"source":           outcome.SourceDesc(),
			"update_available": updater.HasUpdate(m.Version, cur),
		}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(out))
		return nil
	}

	if m.Version == cur {
		fmt.Printf("已是最新版本 %s\n", cur)
		return nil
	}
	if !updater.IsSemver(m.Version) || updater.CompareSemver(m.Version, cur) <= 0 {
		return fmt.Errorf("self-update: %w（当前 %s ↔ 目标 %s）", updater.ErrRefuseUpdate, cur, m.Version)
	}

	assetName := "mqpay-api-" + runtime.GOOS + "-" + runtime.GOARCH
	var assetSize int64
	for _, f := range m.Files {
		if f.Name == assetName {
			assetSize = f.Size
		}
	}
	fmt.Printf("发现新版本 %s → %s（源 %s）\n\n变更记录:\n%s\n\n", cur, m.Version, outcome.SourceDesc(), m.Notes)
	if !*yes {
		if !isTTY() {
			return fmt.Errorf("self-update: 非 TTY 环境需 -y 显式确认")
		}
		fmt.Print("确认更新? [y/N] ")
		var answer string
		_, _ = fmt.Scanln(&answer)
		if !strings.EqualFold(answer, "y") && !strings.EqualFold(answer, "yes") {
			fmt.Println("已取消")
			return nil
		}
	}

	if err := updater.CheckDiskSpace(filepath.Dir(binPath), assetSize+64<<20); err != nil {
		return fmt.Errorf("self-update: %w", err)
	}

	newPath := filepath.Join(filepath.Dir(binPath), "mqpay-api.new")
	if err := downloadToFile(ctx, cli, m, assetName, newPath); err != nil {
		_ = os.Remove(newPath)
		return fmt.Errorf("self-update: %w", err)
	}
	if err := updater.ApplyFile(binPath, cur, m.Version, newPath); err != nil {
		_ = os.Remove(newPath)
		return fmt.Errorf("self-update: %w", err)
	}
	fmt.Printf("已更新到 %s\n", m.Version)
	if err := updater.RestartService("mqpay-api"); err != nil {
		fmt.Println("!! " + err.Error())
	}
	return nil
}

func runGenKey() error {
	pub, priv, err := updater.GenerateKeyPair()
	if err != nil {
		return err
	}
	fmt.Printf("公钥（编译注入 -X mqpay/api/internal/pkg/updater.DefaultPublicKeyHex）:\n  %s\n", hex.EncodeToString(pub))
	fmt.Printf("私钥（GitHub Secret MQPAY_SIGN_KEY；离线保管）:\n  %s\n", hex.EncodeToString(priv))
	return nil
}

func runSign(args []string) error {
	fs := flag.NewFlagSet("sign", flag.ExitOnError)
	keyFile := fs.String("key", "", "私钥文件（hex；或 MQPAY_SIGN_KEY 环境变量）")
	dir := fs.String("dir", "dist", "产物目录")
	versionFlag := fs.String("version", "", "版本 tag（vX.Y.Z 或 vX.Y.Z-beta.N，必填）")
	channel := fs.String("channel", "stable", "通道 stable|beta")
	notesFile := fs.String("notes-file", "", "changelog markdown 文件")
	historyFile := fs.String("history-file", "", "历史版本 changelog JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *versionFlag == "" || !updater.IsSemver(*versionFlag) {
		return fmt.Errorf("sign: --version 必须为 vX.Y.Z 或 vX.Y.Z-beta.N")
	}
	keyHex := *keyFile
	if keyHex == "" {
		keyHex = os.Getenv("MQPAY_SIGN_KEY")
	} else {
		raw, err := os.ReadFile(keyHex)
		if err != nil {
			return err
		}
		keyHex = strings.TrimSpace(string(raw))
	}
	if keyHex == "" {
		return fmt.Errorf("sign: 缺少私钥（--key 或 MQPAY_SIGN_KEY）")
	}
	rawKey, err := hex.DecodeString(keyHex)
	if err != nil || len(rawKey) != ed25519.PrivateKeySize {
		return fmt.Errorf("sign: 私钥格式非法")
	}

	entries, err := os.ReadDir(*dir)
	if err != nil {
		return err
	}
	var files []updater.FileEntry
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || name == "update.json" || !strings.HasPrefix(name, "mqpay-api-") {
			continue
		}
		p := filepath.Join(*dir, name)
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		sum, size, err := updater.HashFile(f)
		_ = f.Close()
		if err != nil {
			return err
		}
		files = append(files, updater.FileEntry{Name: name, SHA256: sum, Size: size})
	}
	if len(files) == 0 {
		return fmt.Errorf("sign: 目录 %s 无 mqpay-api-* 产物", *dir)
	}
	notes := ""
	if *notesFile != "" {
		b, err := os.ReadFile(*notesFile)
		if err != nil {
			return err
		}
		notes = string(b)
	}
	var history []updater.ReleaseNote
	if *historyFile != "" {
		b, err := os.ReadFile(*historyFile)
		if err != nil {
			return err
		}
		var raw []struct {
			Version  string `json:"version"`
			Notes    string `json:"notes"`
			Date     string `json:"date"`
			IssuedAt string `json:"issued_at"`
			Channel  string `json:"channel"`
		}
		if err := json.Unmarshal(b, &raw); err != nil {
			return fmt.Errorf("sign: history 文件须为 JSON 数组: %w", err)
		}
		for _, h := range raw {
			if !updater.IsSemver(h.Version) {
				return fmt.Errorf("sign: history 含非 semver 版本 %q", h.Version)
			}
			issued := h.IssuedAt
			if issued == "" {
				issued = h.Date
			}
			history = append(history, updater.ReleaseNote{
				Version: h.Version, Channel: h.Channel, Notes: h.Notes, IssuedAt: issued,
			})
		}
	}
	out, err := updater.SignManifest(ed25519.PrivateKey(rawKey), *versionFlag, *channel, notes, files, history)
	if err != nil {
		return err
	}
	dst := filepath.Join(*dir, "update.json")
	if err := os.WriteFile(dst, out, 0o644); err != nil {
		return err
	}
	fmt.Printf("已签名 %d 个产物 → %s\n", len(files), dst)
	return nil
}

func orDev(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return "dev"
	}
	return v
}

func isTTY() bool {
	fi, err := os.Stdin.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func downloadToFile(ctx context.Context, cli *updater.Client, m *updater.Manifest, name, path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := cli.DownloadAsset(ctx, m, name, f, func(received, total int64) {
		if total > 0 {
			fmt.Printf("\r下载中 %d/%d MB", received>>20, total>>20)
		}
	}); err != nil {
		_ = f.Close()
		return err
	}
	fmt.Println()
	return f.Close()
}
