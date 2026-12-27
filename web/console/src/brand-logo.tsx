/**
 * Go Auto Uploader 永久品牌标识（帧流印记 FrameStream）：
 * 钴蓝圆角方底 (#126FF1) + 白色 U 型录制帧框与中心向上归档箭头 + 右上薄荷绿 (#3DF5C7) 实时录制信标点。
 */
export function BrandLogo({ size = 34, className }: { size?: number; className?: string }) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 40 40"
      fill="none"
      aria-hidden="true"
      className={className}
    >
      <rect width="40" height="40" rx="10.5" fill="#126FF1" />
      <rect x="0.5" y="0.5" width="39" height="39" rx="10" stroke="#FFFFFF" strokeOpacity="0.18" />
      <path
        d="M11 13.5V22.5C11 26.642 14.358 30 18.5 30H21.5C25.642 30 29 26.642 29 22.5V19"
        stroke="#FFFFFF"
        strokeWidth="3.2"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <path
        d="M20 23.5V10.5M14.75 15.5L20 10.25L25.25 15.5"
        stroke="#FFFFFF"
        strokeWidth="3.2"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <circle cx="28.8" cy="11.2" r="2.75" fill="#3DF5C7" />
    </svg>
  )
}
