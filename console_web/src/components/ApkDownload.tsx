import { Download } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Button } from '@/components/ui/button'
import {
  APK_DOWNLOAD_DIRECT_PATH,
  APK_DOWNLOAD_PATH,
  resolveApkDownloads,
  type ApkDownloadLinks,
} from '@/lib/apkDownload'
import { cn } from '@/lib/utils'

type Props = {
  className?: string
  variant?: React.ComponentProps<typeof Button>['variant']
  size?: React.ComponentProps<typeof Button>['size']
  showDirect?: boolean
}

export function ApkDownload({
  className,
  variant = 'outline',
  size = 'default',
  showDirect = true,
}: Props) {
  const [links, setLinks] = useState<ApkDownloadLinks>({
    version: null,
    name: null,
    primary: APK_DOWNLOAD_PATH,
    direct: APK_DOWNLOAD_DIRECT_PATH,
  })

  useEffect(() => {
    const ac = new AbortController()
    void resolveApkDownloads(ac.signal).then(setLinks)
    return () => ac.abort()
  }, [])

  const label = links.version ? `下载监控 App v${links.version}` : '下载监控 App'

  return (
    <div className={cn('flex flex-wrap items-center gap-2', className)}>
      <Button asChild variant={variant} size={size}>
        <a href={links.primary} download>
          <Download className="size-4" />
          {label}
        </a>
      </Button>
      {showDirect ? (
        <a
          className="text-xs text-muted-foreground underline-offset-4 hover:text-foreground hover:underline"
          href={links.direct}
          download
        >
          直连下载
        </a>
      ) : null}
      <span className="text-xs text-muted-foreground">安装包 · 默认镜像加速</span>
    </div>
  )
}
