// Package updater 在线更新引擎（， ——「重写 1.x 最危险组件」；
// 2026-09 在线更新方案 定稿重构）：
//
//	ed25519 强制验签的 release manifest + 原子替换（rename 舞步）+ 状态机
//	（pending→ok）+ 自动回滚。重启策略三分支见方案 ——进程管理器
//	（systemd/supervisord）为主，裸跑由 serve 层 syscall.Exec 降级。
//
//	更新源三型（方案 ）：github 直连 / accel 加速镜像（ghproxy 系前缀拼接）/
//	static 自建静态源。manifest 统一走 github.com 官方 releases/latest/download
//	重定向端点（加速器不代理 REST API；直连亦免 60 次/h 匿名限流）；
//	beta 通道需列 prerelease，仅 github 直连支持。
//
// 密码学原语与 platform/license 同源（ed25519 单文件内嵌签名），但使用
// 独立密钥对（license 一把、更新一把，互不连坐）。
package updater

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

// 更新安全模型的 fail-closed 错误（任一命中：磁盘零变更）。
var (
	ErrBadManifest       = errors.New("updater: manifest 非法或验签失败")
	ErrFileMismatch      = errors.New("updater: 产物哈希/大小与清单不符")
	ErrNoAsset           = errors.New("updater: release 缺少所需产物")
	ErrRefuseUpdate      = errors.New("updater: 拒绝更新（版本非单调或非 semver）")
	ErrNoPubkey          = errors.New("updater: 未配置更新公钥（dev 构建）")
	ErrBetaSource        = errors.New("updater: beta 通道仅支持 github 直连/自建静态源（加速镜像不走 REST API）")
	ErrSourceUnreachable = errors.New("updater: 更新源均不可达")
)

	// DefaultPublicKeyHex 更新公钥（须与 Actions Secrets MQPAY_UPDATE_PUBKEY /
	// MQPAY_SIGN_KEY 成对；ldflags -X 可覆盖作轮换过渡）。私钥离线保管，泄露即换钥发版。
	// 与卡栈共用 F:\go_lang\kazhan-keys（pubkey.hex）；勿把私钥提交进 git。
	var DefaultPublicKeyHex = "4e38a89d4ee7a8f11e290fc56654ef8ac694bb0eebeb5564f8f0532ec130b0e4"

// DefaultRepo 发行仓库（github/accel 源；编译期 -X 可覆盖）。
var DefaultRepo = "cloudwebsite/mqpay-api"

// DefaultAccelerators 内置加速镜像前缀（方案 实测 2026-09-05 筛出；
// 加速器死亡是常态——列表在 settings 可配，此处仅为默认值）。
var DefaultAccelerators = []string{
	"https://gh-proxy.com", // 实测 206 直出 + Range 断点
	"https://ghfast.top",   // 302 规范化 latest→具体 tag 后代理
	"https://ghproxy.net",  // 同上
}

// 源类型。
const (
	SourceGitHub = "github" // github.com 直连（海外/网络通畅）
	SourceAccel  = "accel"  // ghproxy 系加速镜像（中国大陆）
	SourceStatic = "static" // 自建静态源（商业发行；<base>/update.json + 裸产物）
)

// FileEntry 单个发布产物（双架构二进制）。
type FileEntry struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"` // hex
	Size   int64  `json:"size"`
}

// ReleaseNote 单个历史版本的变更记录（历史 changelog 面板数据源）。
type ReleaseNote struct {
		Version  string `json:"version"`           // vX.Y.Z 或 vX.Y.Z-beta.N
		Channel  string `json:"channel,omitempty"` // stable | beta
	Notes    string `json:"notes,omitempty"`   // changelog markdown
	IssuedAt string `json:"issued_at,omitempty"`
}

// Manifest 发布清单（验签覆盖 content 段全部字段——含 History）。
// History 历史版本 changelog（最近 N 条，发行侧经 sign --history-file 注入）；
// omitempty 保证**存量已签发清单（无 history 字段）验签向后兼容**——nil 重编码
// 时省略该字段，content 原文一致。
type Manifest struct {
		Version   string        `json:"version"` // vMAJOR.MINOR.PATCH 或 …-beta.N
		Channel   string        `json:"channel"` // stable | beta
	Notes     string        `json:"notes"`   // changelog markdown
	IssuedAt  string        `json:"issued_at"`
	Files     []FileEntry   `json:"files"`
	// History：版本索引（B1）。本版带 Notes；更早条目通常只含 version（正文由 Check 按区间拉取各版 update.json）。
	History   []ReleaseNote `json:"history,omitempty"`
	Signature string        `json:"signature"` // base64(ed25519.Sign(priv, content))
}

// GitHub Releases API 载荷（beta 通道列 prerelease 用；仅 github 直连）。
type ghRelease struct {
	TagName    string    `json:"tag_name"`
	Prerelease bool      `json:"prerelease"`
	Assets     []ghAsset `json:"assets"`
}

type ghAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

	// 正式版 vMAJOR.MINOR.PATCH；尝鲜版可选 -beta.N（N≥0）。-rc / 其它后缀一律非法。
	var semverRe = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)(?:-beta\.(\d+))?$`)

	// Semver 解析结果。Pre < 0 表示正式版；Pre ≥ 0 表示 -beta.Pre。
	type Semver struct {
		Major, Minor, Patch, Pre int
	}

	// ParseSemver 解析版本（dev/脏构建 / -rc 等非约定格式一律非法）。
	func ParseSemver(v string) Semver {
		m := semverRe.FindStringSubmatch(strings.TrimSpace(v))
		if m == nil {
			return Semver{Major: -1, Minor: -1, Patch: -1, Pre: -1}
		}
		var out Semver
		_, _ = fmt.Sscanf(m[1], "%d", &out.Major)
		_, _ = fmt.Sscanf(m[2], "%d", &out.Minor)
		_, _ = fmt.Sscanf(m[3], "%d", &out.Patch)
		out.Pre = -1
		if m[4] != "" {
			_, _ = fmt.Sscanf(m[4], "%d", &out.Pre)
		}
		return out
	}

	// IsSemver 是否合法版本（含 vX.Y.Z-beta.N）。
	func IsSemver(v string) bool { return ParseSemver(v).Major >= 0 }

	// CompareSemver 比较 a、b：-1/0/1。任一非 semver 视为最小。
	// 同 X.Y.Z 时：正式版 > 任意 -beta；beta 之间比 N。
	func CompareSemver(a, b string) int {
		sa, sb := ParseSemver(a), ParseSemver(b)
		if sa.Major < 0 && sb.Major < 0 {
			return 0
		}
		if sa.Major < 0 {
			return -1
		}
		if sb.Major < 0 {
			return 1
		}
		for _, pair := range [][2]int{
			{sa.Major, sb.Major},
			{sa.Minor, sb.Minor},
			{sa.Patch, sb.Patch},
		} {
			if pair[0] != pair[1] {
				if pair[0] < pair[1] {
					return -1
				}
				return 1
			}
		}
		// Pre：正式版用极大值，保证 v1.0.0 > v1.0.0-beta.9
		pa, pb := sa.Pre, sb.Pre
		if pa < 0 {
			pa = int(^uint(0) >> 1)
		}
		if pb < 0 {
			pb = int(^uint(0) >> 1)
		}
		if pa < pb {
			return -1
		}
		if pa > pb {
			return 1
		}
		return 0
	}

// VisibleHistory 跨版本更新记录：当前版之后、最新版及中间版本（含最新 Notes）。
// history 为清单内更早版本；latestNotes 为最新版 Notes。按版本降序。
// 例：current=v1.0.0 latest=v1.0.3 → 返回 v1.0.3、v1.0.2、v1.0.1（若 history 有）。
func VisibleHistory(current, latest, latestChannel, latestNotes, latestIssued string, history []ReleaseNote) []ReleaseNote {
	if !IsSemver(latest) || CompareSemver(latest, current) <= 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []ReleaseNote
	add := func(n ReleaseNote) {
		if !IsSemver(n.Version) || seen[n.Version] {
			return
		}
		if CompareSemver(n.Version, current) <= 0 || CompareSemver(n.Version, latest) > 0 {
			return
		}
		seen[n.Version] = true
		out = append(out, n)
	}
	add(ReleaseNote{Version: latest, Channel: latestChannel, Notes: latestNotes, IssuedAt: latestIssued})
	for _, h := range history {
		add(h)
	}
	// 降序：新 → 旧（跨版本扫一眼先看目标版）
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if CompareSemver(out[i].Version, out[j].Version) < 0 {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

// HistoryWithCurrent 签发前归一：history 首条为本版（与 Notes 同文），其后为更早版本。
// 旧客户端（无 VisibleHistory）只读 history 字段时也能看到最新版说明。
func HistoryWithCurrent(version, channel, notes, issuedAt string, older []ReleaseNote) []ReleaseNote {
	if !IsSemver(version) {
		return older
	}
	out := make([]ReleaseNote, 0, 1+len(older))
	out = append(out, ReleaseNote{
		Version: version, Channel: channel, Notes: notes, IssuedAt: issuedAt,
	})
	seen := map[string]bool{version: true}
	for _, h := range older {
		if !IsSemver(h.Version) || seen[h.Version] {
			continue
		}
		seen[h.Version] = true
		out = append(out, h)
	}
	return out
}

// AppendHistoryFromPrevious 发版侧：滚入「更早」版本号索引（B1：不滚正文，避免 update.json 膨胀）。
// 上限 maxN（≤0 默认 30）。本版由 SignManifest → HistoryWithCurrent 写入。
func AppendHistoryFromPrevious(prev *Manifest, maxN int) []ReleaseNote {
	if prev == nil || !IsSemver(prev.Version) {
		return nil
	}
	if maxN <= 0 {
		maxN = 30
	}
	indexOnly := func(h ReleaseNote) ReleaseNote {
		return ReleaseNote{Version: h.Version, Channel: h.Channel, IssuedAt: h.IssuedAt}
	}
	out := make([]ReleaseNote, 0, 1+len(prev.History))
	out = append(out, indexOnly(ReleaseNote{
		Version: prev.Version, Channel: prev.Channel, IssuedAt: prev.IssuedAt,
	}))
	for _, h := range prev.History {
		out = append(out, indexOnly(h))
	}
	seen := map[string]bool{}
	dedup := make([]ReleaseNote, 0, len(out))
	for _, h := range out {
		if !IsSemver(h.Version) || seen[h.Version] {
			continue
		}
		seen[h.Version] = true
		dedup = append(dedup, h)
		if len(dedup) >= maxN {
			break
		}
	}
	return dedup
}

// VerifyManifest 验签并解析 manifest（与 license.Verify 同构：重编码 content 段
// 作为签名原文，防字段注入）。
func VerifyManifest(raw []byte, pub ed25519.PublicKey) (*Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, ErrBadManifest
	}
	sig, err := base64.StdEncoding.DecodeString(m.Signature)
	if err != nil {
		return nil, ErrBadManifest
	}
	content, err := json.Marshal(Manifest{
		Version: m.Version, Channel: m.Channel, Notes: m.Notes,
		IssuedAt: m.IssuedAt, Files: m.Files, History: m.History,
	})
	if err != nil {
		return nil, ErrBadManifest
	}
	if len(pub) != ed25519.PublicKeySize || !ed25519.Verify(pub, content, sig) {
		return nil, ErrBadManifest
	}
	if !IsSemver(m.Version) || len(m.Files) == 0 {
		return nil, ErrBadManifest
	}
	return &m, nil
}

// SignManifest 发行侧签发（私钥离线保管，见 self-update sign 子命令）。
// olderHistory 为更早版本；签发时会经 HistoryWithCurrent 把本版 Notes 写入 history 首条，
// 保证 v1.0.0 等旧客户端只读 history 时也能列出最新版（不仅 Notes 正文）。
func SignManifest(priv ed25519.PrivateKey, version, channel, notes string, files []FileEntry, olderHistory []ReleaseNote) ([]byte, error) {
	issuedAt := time.Now().UTC().Format(time.RFC3339)
	m := Manifest{
		Version: version, Channel: channel, Notes: notes,
		IssuedAt: issuedAt, Files: files,
		History: HistoryWithCurrent(version, channel, notes, issuedAt, olderHistory),
	}
	content, err := json.Marshal(Manifest{
		Version: m.Version, Channel: m.Channel, Notes: m.Notes,
		IssuedAt: m.IssuedAt, Files: m.Files, History: m.History,
	})
	if err != nil {
		return nil, err
	}
	m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, content))
	return json.MarshalIndent(m, "", "  ")
}

// HashFile 计算流式 sha256（下载即校验，不落盘两遍）。
func HashFile(r io.Reader) (hexSum string, size int64, err error) {
	h := sha256.New()
	n, err := io.Copy(h, r)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// Client 更新客户端（三源统一；源字段见 Source* 常量，测试经 GHBase/APIBase 注入）。
type Client struct {
	Source     string // github | accel | static
	Repo       string // "owner/repo"（github/accel）
	Accel      string // 加速前缀如 https://gh-proxy.com（accel）
	StaticBase string // 静态源基址（static；update.json 与产物平铺其下）
	GHBase     string // github 页面基址（默认 https://github.com；测试注入）
	APIBase    string // github REST 基址（默认 https://api.github.com；仅 beta 通道）
	HTTP       *http.Client
	Token      string // 可选 GitHub Token（beta 通道限流缓解）
}

// NewClient 构造指定源的客户端（生产默认基址；测试可再覆写 GHBase/APIBase）。
func NewClient(source, repo, accel, staticBase string) *Client {
	return &Client{
		Source: source, Repo: repo, Accel: accel, StaticBase: staticBase,
		GHBase: "https://github.com", APIBase: "https://api.github.com",
	}
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

// dlHTTP 产物下载客户端：124MB 级大文件经免费加速镜像（限速 1-10MB/s 常见）
// 30s 整体超时必断（context deadline exceeded while reading body）——默认 10 分钟，
// 与更新链 ctx（15min）匹配；显式注入的 HTTP（测试/定制）尊重调用方。
func (c *Client) dlHTTP() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 10 * time.Minute}
}

// githubPath github 页面路径（release 下载端点共用拼接）。
func (c *Client) githubPath(p string) string {
	return strings.TrimRight(c.GHBase, "/") + "/" + strings.Trim(c.Repo, "/") + "/" + p
}

// accelPrefix 加速前缀（ghproxy 系：<prefix>/https://github.com/...）。
func (c *Client) accelPrefix() string {
	return strings.TrimRight(c.Accel, "/") + "/"
}

// Desc 源展示串（status/UI/下载换源重试日志用）。
func (c *Client) Desc() string {
	switch c.Source {
	case SourceStatic:
		return "static:" + c.StaticBase
	case SourceAccel:
		return c.Accel
	default:
		return "github"
	}
}

// manifestURL 按 source/channel 拼manifest 地址。
func (c *Client) manifestURL(channel string) (string, error) {
	const name = "update.json"
	switch c.Source {
	case SourceStatic:
		base := strings.TrimRight(c.StaticBase, "/")
		if base == "" {
			return "", fmt.Errorf("updater: static 源缺 StaticBase")
		}
		if channel == "beta" {
			return base + "/beta/" + name, nil
		}
		return base + "/" + name, nil
	case SourceAccel:
		if channel == "beta" {
			return "", ErrBetaSource
		}
		if c.Accel == "" {
			return "", fmt.Errorf("updater: accel 源缺 Accel 前缀")
		}
		return c.accelPrefix() + c.githubPath("releases/latest/download/"+name), nil
	default: // github 直连
		return c.githubPath("releases/latest/download/" + name), nil
	}
}

// assetURL 产物地址（version 来自已验签 manifest——tag 即版本，无注入面）。
func (c *Client) assetURL(version, name string) string {
	switch c.Source {
	case SourceStatic:
		return strings.TrimRight(c.StaticBase, "/") + "/" + name
	case SourceAccel:
		return c.accelPrefix() + c.githubPath("releases/download/"+version+"/"+name)
	default:
		return c.githubPath("releases/download/" + version + "/" + name)
	}
}

// versionManifestURL 指定 tag 的 update.json（B1 区间拉 notes）。
// github/accel：releases/download/<ver>/update.json；static：<base>/<ver>/update.json。
func (c *Client) versionManifestURL(version string) (string, error) {
	if !IsSemver(version) {
		return "", fmt.Errorf("updater: 非法版本 %q", version)
	}
	const name = "update.json"
	switch c.Source {
	case SourceStatic:
		base := strings.TrimRight(c.StaticBase, "/")
		if base == "" {
			return "", fmt.Errorf("updater: static 源缺 StaticBase")
		}
		return base + "/" + version + "/" + name, nil
	case SourceAccel:
		if c.Accel == "" {
			return "", fmt.Errorf("updater: accel 源缺 Accel 前缀")
		}
		return c.accelPrefix() + c.githubPath("releases/download/"+version+"/"+name), nil
	default:
		return c.githubPath("releases/download/" + version + "/" + name), nil
	}
}

// FillRangeNotes 对区间记录中 notes 为空的版本，并行拉取该版 update.json 并验签取 Notes。
// 失败不阻断检查更新（该段保留空说明）；最新版应已带 Notes，不会重复拉取。
func (c *Client) FillRangeNotes(ctx context.Context, entries []ReleaseNote, pub ed25519.PublicKey) []ReleaseNote {
	if len(entries) == 0 {
		return entries
	}
	out := append([]ReleaseNote(nil), entries...)
	type job struct {
		i   int
		ver string
	}
	jobs := make([]job, 0, len(out))
	for i, e := range out {
		if strings.TrimSpace(e.Notes) != "" || !IsSemver(e.Version) {
			continue
		}
		jobs = append(jobs, job{i: i, ver: e.Version})
	}
	if len(jobs) == 0 {
		return out
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 5)
	for _, j := range jobs {
		j := j
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case <-ctx.Done():
				return
			case sem <- struct{}{}:
				defer func() { <-sem }()
			}
			notes, issued, channel, err := c.fetchVersionNotes(ctx, j.ver, pub)
			if err != nil || notes == "" {
				return
			}
			mu.Lock()
			out[j.i].Notes = notes
			if out[j.i].IssuedAt == "" {
				out[j.i].IssuedAt = issued
			}
			if out[j.i].Channel == "" {
				out[j.i].Channel = channel
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}

func (c *Client) fetchVersionNotes(ctx context.Context, version string, pub ed25519.PublicKey) (notes, issued, channel string, err error) {
	url, err := c.versionManifestURL(version)
	if err != nil {
		return "", "", "", err
	}
	raw, err := c.download(ctx, url)
	if err != nil {
		return "", "", "", err
	}
	m, err := VerifyManifest(raw, pub)
	if err != nil {
		return "", "", "", err
	}
	if CompareSemver(m.Version, version) != 0 {
		return "", "", "", fmt.Errorf("updater: 版本清单不一致 want=%s got=%s", version, m.Version)
	}
	return m.Notes, m.IssuedAt, m.Channel, nil
}

// FetchManifest 拉取并验签最新 release 的 update.json。
// stable：github 官方 releases/latest/download 重定向端点（三源同构；
// 加速镜像实测正确代理该语义，自身完成 latest→具体 tag 的规范化）。
// beta：需列 prerelease——仅 github 直连走 REST API（静态源按 <base>/beta/ 约定）。
func (c *Client) FetchManifest(ctx context.Context, channel string, pub ed25519.PublicKey) (*Manifest, string, error) {
	if channel == "beta" && c.Source == SourceGitHub {
		return c.fetchBetaViaAPI(ctx, pub)
	}
	url, err := c.manifestURL(channel)
	if err != nil {
		return nil, "", err
	}
	raw, err := c.download(ctx, url)
	if err != nil {
		return nil, "", err
	}
	m, err := VerifyManifest(raw, pub)
	if err != nil {
		return nil, "", err
	}
	return m, url, nil
}

// fetchBetaViaAPI beta 通道（github 直连）：/releases 列表取首个 prerelease
// 的 update.json 资产直链（加速镜像不代理 REST API，已在 manifestURL 拒绝）。
func (c *Client) fetchBetaViaAPI(ctx context.Context, pub ed25519.PublicKey) (*Manifest, string, error) {
	url := strings.TrimRight(c.APIBase, "/") + "/repos/" + strings.Trim(c.Repo, "/") + "/releases?per_page=20"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.http().Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("updater: 检查更新失败（%s HTTP %d）", url, resp.StatusCode)
	}
	var rels []ghRelease
	if err := json.NewDecoder(resp.Body).Decode(&rels); err != nil {
		return nil, "", err
	}
	for _, rel := range rels {
		if !rel.Prerelease {
			continue
		}
		for _, a := range rel.Assets {
			if a.Name != "update.json" {
				continue
			}
			raw, err := c.download(ctx, a.BrowserDownloadURL)
			if err != nil {
				return nil, "", err
			}
			m, err := VerifyManifest(raw, pub)
			if err != nil {
				return nil, "", err
			}
			return m, a.BrowserDownloadURL, nil
		}
	}
	return nil, "", ErrNoAsset
}

// ProgressFunc 下载进度回调（received 已收字节；total 为 manifest 声明大小，未知为 0）。
type ProgressFunc func(received, total int64)

// DownloadAsset 下载指定产物到 w（流式哈希校验，不符即 ErrFileMismatch；
// 大产物经 onProgress 报进度——124MB 二进制必须落盘不能进内存，方案 ）。
func (c *Client) DownloadAsset(ctx context.Context, m *Manifest, name string, w io.Writer, onProgress ProgressFunc) error {
	entry := -1
	for i, f := range m.Files {
		if f.Name == name {
			entry = i
			break
		}
	}
	if entry < 0 {
		return ErrNoAsset
	}
	url := c.assetURL(m.Version, name)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := c.dlHTTP().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("updater: 下载失败（%s HTTP %d）", url, resp.StatusCode)
	}
	f := m.Files[entry]
	var src io.Reader = resp.Body
	if onProgress != nil {
		src = &progressReader{r: resp.Body, total: f.Size, fn: onProgress}
	}
	sum, size, err := HashFile(io.TeeReader(src, w))
	if err != nil {
		return err
	}
	if sum != strings.ToLower(f.SHA256) || size != f.Size {
		return ErrFileMismatch
	}
	return nil
}

// progressReader 读取计数包装（周期性回调，避免高频锁竞争）。
type progressReader struct {
	r     io.Reader
	total int64
	n     int64
	last  time.Time
	fn    ProgressFunc
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.n += int64(n)
	now := time.Now()
	// 末包/EOF 必须再报一次，否则进度常停在 97%～99%，前端会误以为还在下、随后又「重跑」
	if err == io.EOF || p.last.IsZero() || now.Sub(p.last) >= 300*time.Millisecond {
		p.last = now
		p.fn(p.n, p.total)
	}
	return n, err
}

func (c *Client) download(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("updater: 下载 update.json 失败（HTTP %d）", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 1<<20))
}

// PublicKey 解析 hex 公钥（CLI -pubkey / 编译默认值共用）。
func PublicKey(hexKey string) (ed25519.PublicKey, error) {
	b, err := hex.DecodeString(strings.TrimSpace(hexKey))
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, ErrNoPubkey
	}
	return ed25519.PublicKey(b), nil
}

// GenerateKeyPair 生成更新密钥对（genkey 子命令；私钥离线保管）。
func GenerateKeyPair() (ed25519.PublicKey, ed25519.PrivateKey, error) {
	return ed25519.GenerateKey(nil)
}
