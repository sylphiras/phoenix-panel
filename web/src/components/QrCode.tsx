import { useEffect, useState } from 'react'
import QRCode from 'qrcode'

/** Renders a QR code in the browser, so the encoded secret never leaves the page. */
export function QrCode({ value, size = 192 }: { value: string; size?: number }) {
  const [src, setSrc] = useState<string>()
  useEffect(() => {
    let alive = true
    void QRCode.toDataURL(value, { width: size, margin: 1 }).then((url) => alive && setSrc(url))
    return () => {
      alive = false
    }
  }, [value, size])
  return src ? <img src={src} width={size} height={size} alt="" className="rounded-xl bg-white p-2" /> : <div style={{ width: size, height: size }} />
}
