/** 同源下载最新监控 App 安装包（服务端 302 到镜像 APK）。 */

export const APK_DOWNLOAD_PATH = '/download/android'
export const APK_DOWNLOAD_DIRECT_PATH = '/download/android?direct=1'
export const APK_META_PATH = '/api/v1/public/android/latest'

export type ApkMeta = {
  version_name?: string
  tag?: string
  apk?: { name?: string; size?: number; sha256?: string; url?: string }
  download_url?: string
  download_url_direct?: string
}

export type ApkDownloadLinks = {
  version: string | null
  name: string | null
  /** 同源安装包入口（镜像） */
  primary: string
  /** 同源安装包入口（GitHub 资源直连，仍是 apk） */
  direct: string
}

/** 页面主按钮永远指向同源安装包地址，不打开 GitHub 仓库页。 */
export function apkDownloadLinks(): ApkDownloadLinks {
  return {
    version: null,
    name: null,
    primary: APK_DOWNLOAD_PATH,
    direct: APK_DOWNLOAD_DIRECT_PATH,
  }
}

export async function fetchApkMeta(signal?: AbortSignal): Promise<ApkMeta | null> {
  try {
    const res = await fetch(APK_META_PATH, { cache: 'no-store', signal })
    if (!res.ok) return null
    return (await res.json()) as ApkMeta
  } catch {
    return null
  }
}

export async function resolveApkDownloads(signal?: AbortSignal): Promise<ApkDownloadLinks> {
  const base = apkDownloadLinks()
  const meta = await fetchApkMeta(signal)
  if (!meta) return base
  return {
    ...base,
    version: meta.version_name?.trim() || null,
    name: meta.apk?.name?.trim() || null,
  }
}
