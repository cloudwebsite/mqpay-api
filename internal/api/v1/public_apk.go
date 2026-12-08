package v1

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	androidRepo       = "cloudwebsite/mqpay-android"
	androidDefaultMir = "https://gh-proxy.com/"
)

type androidApkInfo struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type androidLatest struct {
	VersionName string         `json:"version_name"`
	Tag         string         `json:"tag"`
	Mirrors     []string       `json:"mirrors"`
	Apk         androidApkInfo `json:"apk"`
}

func androidProxied(mirror, rawURL string) string {
	return strings.TrimRight(strings.TrimSpace(mirror), "/") + "/" + rawURL
}

func androidManifestURLs() []string {
	raw := "https://raw.githubusercontent.com/" + androidRepo + "/main/latest.json"
	release := "https://github.com/" + androidRepo + "/releases/latest/download/latest.json"
	return []string{
		androidProxied(androidDefaultMir, raw),
		androidProxied(androidDefaultMir, release),
		"https://cdn.jsdelivr.net/gh/" + androidRepo + "@main/latest.json",
		raw,
	}
}

func fetchAndroidLatest(ctx context.Context) (*androidLatest, error) {
	client := &http.Client{Timeout: 12 * time.Second}
	var last error
	for _, u := range androidManifestURLs() {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			last = err
			continue
		}
		resp, err := client.Do(req)
		if err != nil {
			last = err
			continue
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		if err != nil {
			last = err
			continue
		}
		if resp.StatusCode != http.StatusOK {
			last = fmt.Errorf("http %d", resp.StatusCode)
			continue
		}
		var info androidLatest
		if err := json.Unmarshal(body, &info); err != nil {
			last = err
			continue
		}
		if strings.TrimSpace(info.Apk.URL) == "" {
			last = fmt.Errorf("missing apk.url")
			continue
		}
		return &info, nil
	}
	if last == nil {
		last = fmt.Errorf("no manifest source")
	}
	return nil, last
}

func androidDownloadURL(info *androidLatest, preferMirror bool) string {
	direct := strings.TrimSpace(info.Apk.URL)
	if !preferMirror {
		return direct
	}
	mirror := androidDefaultMir
	if len(info.Mirrors) > 0 {
		if m := strings.TrimSpace(info.Mirrors[0]); m != "" {
			mirror = m
		}
	}
	return androidProxied(mirror, direct)
}

// PublicAndroidLatest GET /api/v1/public/android/latest —— 最新包元数据（供页面展示版本）。
func PublicAndroidLatest(c *gin.Context) {
	info, err := fetchAndroidLatest(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "apk_manifest_unavailable"})
		return
	}
	mirrored := androidDownloadURL(info, true)
	direct := androidDownloadURL(info, false)
	c.JSON(http.StatusOK, gin.H{
		"version_name": info.VersionName,
		"tag":          info.Tag,
		"apk": gin.H{
			"name": info.Apk.Name,
			"size": info.Apk.Size,
			"sha256": info.Apk.SHA256,
			"url":  direct,
		},
		"download_url":        mirrored,
		"download_url_direct": direct,
		"mirrors":             info.Mirrors,
	})
}

// DownloadAndroidAPK GET /download/android —— 302 到最新 APK 文件（默认镜像加速）。
// ?direct=1 时跳过镜像，直连 GitHub Releases 资源地址（仍是安装包，不是仓库页面）。
func DownloadAndroidAPK(c *gin.Context) {
	info, err := fetchAndroidLatest(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "apk_manifest_unavailable"})
		return
	}
	preferMirror := strings.TrimSpace(c.Query("direct")) != "1"
	target := androidDownloadURL(info, preferMirror)
	c.Header("Cache-Control", "no-store")
	c.Redirect(http.StatusFound, target)
}
